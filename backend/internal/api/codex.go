package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/codex"
	"github.com/bhargava/equal-work-manager/backend/internal/dispatchhome"
	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * handleCodexStatus reports whether this runtime can be offered at all.
 *
 * Two questions, not one, because they fail differently and the fix differs:
 * a missing binary needs an install, missing credentials need `codex login`.
 * Both produce a session that dies on its first turn, which is the worst way
 * to learn either, so the dialog asks before showing the choice.
 */
func (s *Server) handleCodexStatus(w http.ResponseWriter, r *http.Request) {
	available := codex.Available()
	out := map[string]any{"available": available}

	if available {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if version, err := codex.Version(ctx); err == nil {
			out["version"] = version
		}
		loggedIn, detail := codex.LoggedIn(ctx)
		out["loggedIn"] = loggedIn
		// The CLI's own words, so the UI can show what it said rather than a
		// message this package invented about a state it cannot see.
		out["authDetail"] = detail
	}

	s.writeJSON(w, http.StatusOK, out)
}

/**
 * codexManager is the lazily built owner of this process's Codex sessions.
 *
 * Sessions recorded by earlier runs are re-adopted on first use, with the
 * thread id that makes each resumable. A working directory that has since been
 * deleted is skipped rather than adopted: resuming there fails inside the
 * subprocess, and a session that cannot run is worse than one that is absent.
 */
func (s *Server) codex() *codex.Manager {
	s.codexOnce.Do(func() {
		s.codexManager = codex.NewManager(s.Log)

		recorded, err := s.Store.ListCodexSessions()
		if err != nil {
			s.Log.Warn("could not load recorded codex sessions", "error", err)
			return
		}
		for _, session := range recorded {
			if info, err := os.Stat(session.WorkingDir); err != nil || !info.IsDir() {
				s.Log.Debug("skipping codex session with missing directory",
					"session", session.SessionID, "dir", session.WorkingDir)
				continue
			}
			s.codexManager.Adopt(session.SessionID, session.WorkingDir, session.ThreadID, session.CreatedAt)
		}
	})
	return s.codexManager
}

// isCodexSession says whether an id belongs to this runtime.
func (s *Server) isCodexSession(id string) bool {
	_, ok := s.codex().Get(id)
	return ok
}

// handleCreateCodexSession makes a session and optionally runs its first turn.
func (s *Server) handleCreateCodexSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WorkingDir string `json:"workingDir"`
		Prompt     string `json:"prompt"`
	}
	// Room for an imported conversation leading the first prompt.
	if !s.decodeLimited(w, r, &body, 8<<20) {
		return
	}
	if !codex.Available() {
		s.fail(w, r, http.StatusPreconditionFailed, sessions.CodeOperationRejected,
			"The Codex CLI is not installed on this machine.", nil)
		return
	}
	/**
	 * Credentials are checked here, not left to the first turn.
	 *
	 * A session created without them exists, appears in the sidebar, and dies
	 * on its first message with whatever the CLI writes to stderr. Refusing up
	 * front costs one round trip and names the fix.
	 */
	authCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if ok, detail := codex.LoggedIn(authCtx); !ok {
		message := "Codex is not signed in. Run `codex login` in a terminal, then try again."
		if detail != "" {
			message = message + " (" + detail + ")"
		}
		s.fail(w, r, http.StatusPreconditionFailed, sessions.CodeOperationRejected, message, nil)
		return
	}

	dir := strings.TrimSpace(body.WorkingDir)
	// No folder named (or one an agent must never start in): the server chooses, as for a jcode session. The person at
	// this Mac gets the default-agent folder (agent_folder.go); anyone else is told a folder is required.
	if user := userFrom(r.Context()); isThisMachine(user) && (dir == "" || dispatchhome.RefusedForAgent(dir) != "") {
		chosen, err := s.agentFolder(r.Context(), user, "", firstLine(body.Prompt))
		if err != nil {
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeFilesystemError, "Could not make a folder for this agent.", err)
			return
		}
		dir = chosen
	}
	if dir == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "A working directory is required.", nil)
		return
	}
	// Validated here rather than left to the CLI: a bad path should fail with a
	// clear message instead of inside a subprocess whose stderr nobody sees.
	abs, err := filepath.Abs(dir)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "The working directory is not a valid path.", err)
		return
	}
	info, err := os.Stat(abs)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeFilesystemError, "That directory does not exist.", err)
		return
	}
	if !info.IsDir() {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That path is not a directory.", nil)
		return
	}

	created := s.codex().Create(abs)

	// Recorded before the first turn runs, so a restart mid-conversation can
	// still find the session. The thread id is not known yet and is filled in
	// once the first turn reports it.
	if err := s.Store.RecordCodexSession(created.SessionID, abs, "", created.CreatedAt); err != nil {
		s.Log.Warn("could not record codex session", "session", created.SessionID, "error", err)
	}

	// Remembered like a jcode project, so the picker offers it next time.
	if _, err := s.Store.UpsertProject(r.Context(), store.Project{
		ServerID: "local",
		Name:     filepath.Base(abs),
		Path:     abs,
	}); err != nil {
		s.Log.Warn("could not record project", "error", err)
	}

	if prompt := strings.TrimSpace(body.Prompt); prompt != "" {
		if err := s.sendCodex(created.SessionID, prompt); err != nil {
			// The session exists, so this is reported without failing the
			// creation: the user can retry the message.
			s.Log.Warn("first codex turn failed to start", "session", created.SessionID, "error", err)
		}
	}

	s.writeJSON(w, http.StatusCreated, map[string]any{
		"session":      created,
		"capabilities": codex.CodexCapabilities(),
	})
}

// handleCodexMessage runs a turn.
func (s *Server) handleCodexMessage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Content string `json:"content"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	content := strings.TrimSpace(body.Content)
	if content == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "A message is required.", nil)
		return
	}
	if err := s.sendCodex(id, content); err != nil {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	// Acceptance only. The turn's output arrives as events, exactly as a jcode
	// turn's does, so the browser renders both the same way.
	s.writeJSON(w, http.StatusAccepted, map[string]any{"accepted": true})
}

// handleCodexInterrupt stops the running turn.
func (s *Server) handleCodexInterrupt(w http.ResponseWriter, r *http.Request) {
	if err := s.codex().Interrupt(r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"interrupted": true})
}

/**
 * sendCodex runs a turn and publishes its events on the Manager's bus.
 *
 * The event shapes are jcode's, not the CLI's, so the browser renders a Codex
 * turn with the same code that renders every other kind.
 */
func (s *Server) sendCodex(id, prompt string) error {
	// Tasks the user closed since the last turn, so the agent stops re-listing them.
	prompt, undoNote := s.closedTaskNote(context.Background(), id, prompt)
	manager := s.codex()

	emit := func(kind string, payload map[string]any) {
		if s.Bus != nil {
			s.Bus.Emit(kind, id, payload)
		}
	}

	emit(events.TypeTurnStarted, map[string]any{"prompt": prompt})

	var reportedError bool
	err := manager.Send(id, prompt,
		func(event codex.Event) {
			switch event.Kind {
			case "assistant":
				emit(events.TypeTextDelta, map[string]any{"text": event.Text})
			case "reasoning":
				/*
				 * The same event jcode emits, so the transcript renders it with
				 * the same collapsed block rather than learning a second
				 * vocabulary. Codex sends a whole summary at once where jcode
				 * streams deltas; one delta carrying the lot is the same thing
				 * to a reader.
				 */
				emit(events.TypeReasoningDelta, map[string]any{"text": event.Text})
				emit(events.TypeReasoningDone, map[string]any{})
			case "tool":
				emit(events.TypeToolStarted, map[string]any{"name": event.Text})
			case "error":
				reportedError = true
				emit(events.TypeSessionError, map[string]any{"message": event.Text})
			}
		},
		func(turn *codex.Turn, err error) {
			// One error per failure: the exit status is only reported when the
			// stream said nothing, which is the case that matters, a crash with
			// no explanation at all.
			if err != nil && !reportedError {
				emit(events.TypeSessionError, map[string]any{"message": err.Error()})
			}

			/**
			 * The thread id is persisted here, not when it arrives.
			 *
			 * It is learned mid-turn from the opening frame, and writing it
			 * then would record a conversation that might still fail. By this
			 * point the turn is over and the CLI has a real thread on disk.
			 */
			if session, ok := manager.Get(id); ok {
				if thread := session.ThreadID(); thread != "" {
					if err := s.Store.RecordCodexSession(id, session.WorkingDir, thread, time.Now().UTC()); err != nil {
						s.Log.Warn("could not record codex thread", "session", id, "error", err)
					}
				}
			}

			payload := map[string]any{}
			if turn != nil {
				// Tokens, not currency: the CLI reports usage rather than a
				// price, and inventing one would be a number the UI displays
				// as fact.
				payload["inputTokens"] = turn.InputTokens
				payload["outputTokens"] = turn.OutputTokens
			}
			emit(events.TypeTurnCompleted, payload)
		},
	)
	if err != nil {
		// The turn never started, so the agent never saw the note.
		undoNote()
	}
	return err
}

/**
 * handleCodexSetModel remembers the model for later turns.
 *
 * The CLI takes `--model` per invocation and there is no long-lived process to
 * tell, so choosing one means remembering it and passing it next time. The
 * name is not validated here: the CLI checks it on use, and a list invented in
 * this package would go stale against the one that actually decides.
 */
func (s *Server) handleCodexSetModel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Model string `json:"model"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	session, ok := s.codex().Get(id)
	if !ok {
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "That Codex session is not known.", nil)
		return
	}
	session.SetModel(strings.TrimSpace(body.Model))
	s.writeJSON(w, http.StatusOK, map[string]any{"model": strings.TrimSpace(body.Model)})
}

/**
 * codexSnapshot renders a Codex session in jcode's Snapshot shape.
 *
 * The same shape on purpose, because the session page reads these fields and a
 * second shape would mean a second page. Fields this runtime has no answer for
 * are left empty rather than invented: an empty model is honestly unknown,
 * while a made-up one would be a lie the UI displays as fact.
 */
func (s *Server) codexSnapshot(id string) map[string]any {
	session, ok := s.codex().Get(id)
	if !ok {
		return nil
	}
	state := "IDLE"
	if session.Running() {
		state = "RUNNING"
	}
	return map[string]any{
		"sessionId": id,
		"state":     state,
		// Observed, not deduced: the Manager owns the subprocess, so it knows
		// rather than infers whether a turn is running.
		"stateSource":     "OBSERVED",
		"connectionState": "CONNECTED",
		"runtime":         "codex",
		"workingDir":      session.WorkingDir,
		"capabilities":    codex.CodexCapabilities(),
		"pendingPrompt":   s.codex().InFlightPrompt(id),
		/*
		 * The model, which the header names the picker button after.
		 *
		 * Absent before, so the button read "Choose model" for every Codex
		 * session however many times a model had been set. The session's own
		 * choice first, then the CLI's configured default, because that is
		 * what the next turn will actually use.
		 */
		"model":    codexModelFor(session),
		"provider": "Codex",
	}
}

// codexModelFor is what this session's next turn will run on.
func codexModelFor(session *codex.Session) string {
	if model := session.Model(); model != "" {
		return model
	}
	return codex.ConfiguredModel()
}

/*
 * handleCodexHistory returns the recorded conversation.
 *
 * This used to answer with an empty list, on the belief that the CLI offers no
 * way to read a thread back. It does: every thread is a JSONL rollout under
 * ~/.codex/sessions, and not reading it meant a Codex session showed a blank
 * transcript however much had been said in it. Only the live events of the
 * current process ever appeared, so quitting the app lost the conversation.
 *
 * The shape matches jcode's and Claude Code's — `messages`, with a role and
 * content — because the browser renders all three with the same component. An
 * earlier version of the empty answer used `items`, which the client does not
 * read at all, so even the emptiness was the wrong shape.
 */
func (s *Server) handleCodexHistory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	session, ok := s.codex().Get(id)
	if !ok {
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound,
			"That Codex session is not known.", nil)
		return
	}

	out := []map[string]any{}
	if thread := session.ThreadID(); thread != "" {
		entries, err := codex.History(thread, 500)
		if err != nil {
			// A thread whose file cannot be read is not a reason to refuse the
			// session: the transcript shows what the live events carry.
			s.Log.Debug("could not read codex history", "session", id, "error", err)
		}
		for _, entry := range entries {
			out = append(out, map[string]any{"role": entry.Role, "content": entry.Text})
		}
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"sessionId": id,
		"messages":  out,
		"freshness": "LIVE",
		"running":   session.Running(),
	})
}

/*
 * handleCodexModels lists what this machine's CLI will accept.
 *
 * This used to answer with an empty list, on the reasoning that the CLI offers
 * no way to enumerate its models. There is indeed no `codex models`
 * subcommand, but the CLI keeps its own catalogue in
 * ~/.codex/models_cache.json and picks from it, so an empty answer meant a
 * model picker with nothing in it: a Codex session could not have its model
 * changed from the UI at all.
 *
 * Reading the CLI's own file rather than hard-coding names is what stops this
 * offering something the CLI would reject. A list written here would be
 * correct until the day it was not, and the failure would land on the user as
 * a turn that dies on an unknown model.
 *
 * The same shape as the other two runtimes -- names and a current -- because
 * one picker renders all three.
 */
func (s *Server) handleCodexModels(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	session, ok := s.codex().Get(id)
	if !ok {
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound,
			"That Codex session is not known.", nil)
		return
	}

	choices := codex.Models()
	models := make([]string, 0, len(choices))
	for _, choice := range choices {
		models = append(models, choice.Slug)
	}

	/*
	 * The session's own choice wins over the CLI's default.
	 *
	 * A model set on this session is what its next turn will use; the config
	 * file only says what happens when nothing was set.
	 */
	current := codexModelFor(session)

	s.writeJSON(w, http.StatusOK, map[string]any{"models": models, "current": current})
}
