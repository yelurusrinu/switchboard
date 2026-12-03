package api

// Claude Code sessions.
//
// A second runtime beside jcode. jcode is a long-lived bridge the Manager
// attaches to; Claude Code is a process per turn with its own conversation on
// disk. The two are not interchangeable, so they are separate endpoints under
// /claude rather than a flag on the jcode ones: folding them together would
// mean every jcode handler growing a branch for a runtime that cannot do half
// of what it offers.
//
// What this deliberately does not do is pretend. Steering, queueing, compacting
// and the insights panel are jcode features with no Claude Code equivalent, and
// the capabilities in the create and list replies say so, so the UI can hide
// them instead of showing a control that fails.

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/claudecode"
	"github.com/bhargava/equal-work-manager/backend/internal/dispatchhome"
	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/sandbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// handleClaudeStatus reports whether this runtime can be offered at all.
//
// The new-session dialog asks before showing the choice: offering a runtime
// whose CLI is not installed would produce a session that fails on its first
// turn, which is worse than not offering it.
func (s *Server) handleClaudeStatus(w http.ResponseWriter, r *http.Request) {
	available := claudecode.Available()
	out := map[string]any{
		"available":    available,
		"capabilities": claudecode.ClaudeCodeCapabilities(),
	}
	if available {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if version, err := claudecode.Version(ctx); err == nil {
			out["version"] = version
		}
	}
	s.writeJSON(w, http.StatusOK, out)
}

// handleListClaudeSessions lists this runtime's sessions.
func (s *Server) handleListClaudeSessions(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"items":        s.claude().List(),
		"capabilities": claudecode.ClaudeCodeCapabilities(),
	})
}

// handleCreateClaudeSession makes a session and optionally runs its first turn.
func (s *Server) handleCreateClaudeSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WorkingDir string `json:"workingDir"`
		Prompt     string `json:"prompt"`
	}
	// Room for an imported conversation leading the first prompt.
	if !s.decodeLimited(w, r, &body, 8<<20) {
		return
	}
	if !claudecode.Available() {
		s.fail(w, r, http.StatusPreconditionFailed, sessions.CodeOperationRejected,
			"Claude Code is not installed on this machine.", nil)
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
	// clear message instead of inside a subprocess whose stderr the user never
	// sees.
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

	created := s.claude().Create(abs)

	/**
	 * Recorded before the first turn runs.
	 *
	 * Without this a restart loses the session: the conversation is still in
	 * the CLI's transcript on disk, but nothing knows the id belongs to us, so
	 * the UI reports it as unknown and the user cannot continue it. Found by
	 * restarting the server mid-conversation and getting SESSION_NOT_FOUND for
	 * a session whose transcript was sitting on disk.
	 */
	if err := s.Store.RecordClaudeSession(created.SessionID, abs, created.CreatedAt); err != nil {
		s.Log.Warn("could not record claude session", "session", created.SessionID, "error", err)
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
		if err := s.sendClaude(created.SessionID, prompt); err != nil {
			// The session exists, so this is reported without failing the
			// creation: the user can retry the message.
			s.Log.Warn("first claude-code turn failed to start", "session", created.SessionID, "error", err)
		}
	}

	s.writeJSON(w, http.StatusCreated, map[string]any{
		"session":      created,
		"capabilities": claudecode.ClaudeCodeCapabilities(),
	})
}

// handleClaudeMessage runs a turn.
func (s *Server) handleClaudeMessage(w http.ResponseWriter, r *http.Request) {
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
	if err := s.sendClaude(id, content); err != nil {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	// Acceptance only. The turn's output arrives as events, exactly as a jcode
	// turn's does, so the browser renders both the same way.
	s.writeJSON(w, http.StatusAccepted, map[string]any{"accepted": true})
}

/**
 * handleClaudeModels lists the models this runtime accepts, and the current one.
 *
 * Answers the same shape as the jcode route, because the picker is one
 * component. The list is fixed rather than fetched: the CLI validates `--model`
 * on use and offers no way to enumerate, so this is a checked list of aliases
 * rather than a live catalogue.
 */
func (s *Server) handleClaudeModels(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	session, ok := s.claude().Get(id)
	if !ok {
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "That Claude Code session is not known.", nil)
		return
	}
	// A list of names, the same shape the jcode route returns, because one
	// picker renders both. The labels and descriptions in claudecode.Models
	// exist for a richer picker; sending a different shape here would mean a
	// second picker, and the alias is already the word people recognise.
	choices := claudecode.Models()
	models := make([]string, 0, len(choices))
	for _, choice := range choices {
		models = append(models, choice.ID)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"models": models,
		// Empty means the CLI's own default, which is an honest answer: this
		// runtime does not report which model it fell back to.
		"current": session.Model(),
	})
}

// handleClaudeSetModel chooses the model for this session's later turns.
func (s *Server) handleClaudeSetModel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	session, ok := s.claude().Get(id)
	if !ok {
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "That Claude Code session is not known.", nil)
		return
	}
	var body struct {
		Model string `json:"model"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if err := session.SetModel(body.Model); err != nil {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	// The snapshot, like the jcode route, so the caller can update its cache
	// from one reply rather than refetching.
	s.writeJSON(w, http.StatusOK, s.claudeSnapshot(id))
}

// handleClaudeInterrupt stops the running turn.
func (s *Server) handleClaudeInterrupt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.claude().Interrupt(id); err != nil {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"interrupted": true})
}

// handleClaudeHistory returns the stored conversation.
func (s *Server) handleClaudeHistory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	session, ok := s.claude().Get(id)
	if !ok {
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "That Claude Code session is not known.", nil)
		return
	}

	messages, err := claudecode.Transcript(session.WorkingDir, id)
	if err != nil {
		// A session that has not run yet has no file. Reporting that as an error
		// would make a new session look broken.
		s.Log.Debug("could not read claude transcript", "session", id, "error", err)
		messages = nil
	}

	out := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		out = append(out, map[string]any{
			"role":    message.Role,
			"content": message.Text,
		})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"sessionId": id,
		"messages":  out,
		"running":   session.Running(),
		// The instruction in flight, so the composer can offer to correct it.
		"inFlightPrompt": s.claude().InFlightPrompt(id),
	})
}

/**
 * sendClaude starts a turn and forwards its output to the browser.
 *
 * The event names match jcode's, so the transcript, the running indicator, and
 * the notification path all work without learning a second vocabulary. That is
 * the point of normalising in the runtime package rather than here.
 */
func (s *Server) sendClaude(id, prompt string) error {
	// Tasks the user closed since the last turn, so the agent stops re-listing them.
	prompt, undoNote := s.closedTaskNote(context.Background(), id, prompt)
	manager := s.claude()

	emit := func(kind string, payload map[string]any) {
		if s.Bus != nil {
			s.Bus.Emit(kind, id, payload)
		}
	}

	emit(events.TypeTurnStarted, map[string]any{"prompt": prompt})

	/**
	 * A failed turn arrives twice.
	 *
	 * The CLI streams its explanation as an ordinary `assistant` frame and then
	 * repeats it in the final `result` frame with `is_error: true`. Forwarding
	 * both put the same sentence in the transcript as plain prose *and* as an
	 * error card, and the prose came first, so a wrong model read as a normal
	 * reply while the styled card sat underneath saying it again.
	 *
	 * The last assistant text is remembered so the error can recognise its own
	 * echo. Compared rather than assumed: an error whose text genuinely differs
	 * from the reply is still shown in full.
	 */
	var (
		lastAssistant string
		reportedError bool
	)
	err := manager.Send(id, prompt,
		func(event claudecode.Event) {
			switch event.Kind {
			case "assistant":
				lastAssistant = event.Text
				emit(events.TypeTextDelta, map[string]any{"text": event.Text})
			case "tool":
				emit(events.TypeToolStarted, map[string]any{"name": event.Text})
			case "error":
				reportedError = true
				emit(events.TypeSessionError, map[string]any{
					"message": event.Text,
					// The model's own explanation, already streamed as prose.
					// The browser drops that copy so the styled card is the
					// only rendering; see the note in transcript.ts.
					"duplicate": strings.TrimSpace(event.Text) == strings.TrimSpace(lastAssistant),
				})
			}
		},
		func(turn *claudecode.Turn, err error) {
			/**
			 * One error per failure, not two.
			 *
			 * A turn can fail in two places: the CLI explains it in the result
			 * frame, and the process also exits non-zero, which surfaces here
			 * as its stderr. Both were forwarded, so a wrong model produced two
			 * error cards, the sentence a user can act on followed by the raw
			 * `[claude-code:unrecognized_model] {"model":...}` line.
			 *
			 * The explanation wins when there is one. The exit status is only
			 * reported when nothing else was, which is the case that matters:
			 * a crash with no explanation at all.
			 */
			if err != nil && !reportedError {
				emit(events.TypeSessionError, map[string]any{"message": err.Error()})
			}
			payload := map[string]any{}
			if turn != nil {
				payload["cost"] = turn.Cost
				payload["turns"] = turn.Turns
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

func (s *Server) claude() *claudecode.Manager {
	s.claudeOnce.Do(func() {
		s.claudeManager = claudecode.NewManager(s.Log)

		/**
		 * Sessions from earlier runs are re-adopted here.
		 *
		 * Only the ones this app recorded. The user has hundreds of Claude Code
		 * sessions from their own terminal use, and listing those would be
		 * claiming conversations the Manager never started.
		 *
		 * A working directory that has since been deleted is skipped rather
		 * than adopted: resuming there would fail inside the subprocess, and a
		 * session that cannot run is worse than one that is absent.
		 *
		 * Whether the CLI can actually resume it is a separate question from
		 * whether the Manager recorded it. The row is written when the id is
		 * minted, before the first turn runs, so a session whose first turn
		 * failed is recorded with no conversation behind it. The transcript on
		 * disk is the only honest evidence, so that is what decides.
		 */
		recorded, err := s.Store.ListClaudeSessions()
		if err != nil {
			s.Log.Warn("could not load recorded claude sessions", "error", err)
			return
		}
		for _, session := range recorded {
			if info, err := os.Stat(session.WorkingDir); err != nil || !info.IsDir() {
				s.Log.Debug("skipping claude session with missing directory",
					"session", session.SessionID, "dir", session.WorkingDir)
				continue
			}
			s.claudeManager.Adopt(session.SessionID, session.WorkingDir, session.CreatedAt,
				claudecode.HasTranscript(session.WorkingDir, session.SessionID))
		}
	})
	return s.claudeManager
}

/**
 * One URL space for two runtimes.
 *
 * The session page, the sidebar, deep links, groups, favourites and archiving
 * all address a session as /sessions/{id}. Giving Claude Code its own front end
 * would mean a second copy of every one of those, so instead the shared
 * handlers ask here first: if the id belongs to a Claude Code session, these
 * answer it, and jcode never sees it.
 *
 * The /claude endpoints remain, because creating a session and asking what this
 * runtime can do are genuinely runtime-specific. What is shared is everything
 * that treats a session as a conversation.
 */

// isClaudeSession says whether an id belongs to this runtime.
func (s *Server) isClaudeSession(id string) bool {
	_, ok := s.claude().Get(id)
	return ok
}

/**
 * claudeSnapshot renders a Claude Code session in jcode's Snapshot shape.
 *
 * Deliberately the same shape, because the session page reads these fields and
 * a second shape would mean a second page. The fields Claude Code has no answer
 * for are left empty rather than invented: an empty model is honestly unknown,
 * while a made-up one would be a lie the UI would display as fact.
 */
func (s *Server) claudeSnapshot(id string) map[string]any {
	session, ok := s.claude().Get(id)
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
		"runtime":         "claude-code",
		"provider":        "Claude Code",
		// Empty until one is chosen, which the UI renders as no model rather
		// than inventing a name for whatever the CLI defaulted to.
		"model":      session.Model(),
		"workingDir": session.WorkingDir,
		"title":      filepath.Base(session.WorkingDir),
		"usage":      map[string]any{"input": 0, "output": 0, "cacheReadInput": 0},
		"attention":  []any{},
		"lastSeenAt": time.Now().UTC(),
		"freshness":  "LIVE",
		// The capabilities travel with the snapshot so the session page can hide
		// the controls this runtime cannot honour, rather than showing a button
		// whose only outcome is an error.
		"capabilities": claudecode.ClaudeCodeCapabilities(),
	}
}

/**
 * The reply style, as a setting.
 *
 * Asked for as "respond with emojis and colour". Colour is not something a
 * model can emit; the transcript renders that itself, and errors are already
 * red and bold there. What a model can contribute is the emoji and the
 * emphasis, which is what this asks of it.
 *
 * Claude Code only. jcode's protocol has no field for a system prompt: its
 * create_session takes a working directory and nothing else, so there is
 * nowhere to put an instruction without editing the user's own AGENTS.md,
 * which would change every session on the machine including ones this app
 * never opened. Saying so plainly beats a toggle that silently works for half
 * the sessions.
 */
const houseStylePreference = "reply-style.expressive"

// terseStylePreference is the "Save tokens" switch: short replies, on for every session started afterwards.
const terseStylePreference = "reply-style.terse"

func (s *Server) handleGetReplyStyle(w http.ResponseWriter, r *http.Request) {
	value, _, err := s.Store.Preference(r.Context(), houseStylePreference)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeUnknown, "Could not read the reply style.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"expressive": value == "true",
		"terse":      s.prefTrue(r.Context(), terseStylePreference),
		// Named so the UI can say which sessions this affects rather than
		// implying it applies everywhere.
		"appliesTo": []string{"claude-code"},
	})
}

func (s *Server) handleSetReplyStyle(w http.ResponseWriter, r *http.Request) {
	// Pointers: a request that sets one switch must leave the other alone.
	var body struct {
		Expressive *bool `json:"expressive"`
		Terse      *bool `json:"terse"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	for key, v := range map[string]*bool{houseStylePreference: body.Expressive, terseStylePreference: body.Terse} {
		if v == nil {
			continue
		}
		value := "false"
		if *v {
			value = "true"
		}
		if err := s.Store.SetPreference(r.Context(), key, value); err != nil {
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeUnknown, "Could not save the reply style.", err)
			return
		}
	}
	s.LoadReplyStyle(r.Context())
	s.writeJSON(w, http.StatusOK, map[string]any{
		"expressive": s.prefTrue(r.Context(), houseStylePreference),
		"terse":      s.prefTrue(r.Context(), terseStylePreference),
	})
}

func (s *Server) prefTrue(ctx context.Context, key string) bool {
	value, _, err := s.Store.Preference(ctx, key)
	return err == nil && value == "true"
}

// applyReplyStyle puts the settings into effect for later turns: the chosen instructions, joined.
func applyReplyStyle(expressive, terse bool) {
	var parts []string
	if expressive {
		parts = append(parts, claudecode.ExpressiveStyle)
	}
	if terse {
		parts = append(parts, claudecode.TerseStyle)
	}
	claudecode.SetHouseStyle(strings.Join(parts, "\n\n"))
	sandbox.SetTerse(terse)
}

/**
 * LoadReplyStyle applies the stored setting at startup.
 *
 * Without this the preference would survive a restart in the database while
 * quietly not applying, which is worse than not persisting it at all: the UI
 * would show the toggle on and the agent would ignore it.
 */
func (s *Server) LoadReplyStyle(ctx context.Context) {
	exp, _, err := s.Store.Preference(ctx, houseStylePreference)
	if err != nil {
		s.Log.Warn("could not read the stored reply style", "error", err)
		return
	}
	applyReplyStyle(exp == "true", s.prefTrue(ctx, terseStylePreference))
}

/**
 * Archiving a Claude Code session.
 *
 * jcode owns the archived flag for its own sessions, through archive_session on
 * the bridge. There is no bridge behind a Claude Code session, so the Manager's
 * own `hidden` metadata carries it: the same flag the session list already
 * filters on, which is what makes this one line rather than a parallel notion of
 * archived.
 *
 * Not a delete. The conversation stays on disk exactly as jcode's does, and
 * restoring is the same call with the flag cleared.
 */
func (s *Server) setClaudeArchived(w http.ResponseWriter, r *http.Request, archived bool) {
	id := r.PathValue("id")
	if _, err := s.Store.UpdateSessionMetadata(r.Context(), "local", id, store.MetadataPatch{
		Hidden: &archived,
	}); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeUnknown,
			"Could not update the session.", err)
		return
	}
	// A running turn is stopped first: leaving a subprocess working on a session
	// the user has just filed away would keep spending tokens on it.
	if archived {
		if err := s.claude().Interrupt(id); err != nil {
			s.Log.Debug("nothing to interrupt while archiving", "session", id, "error", err)
		}
	}
	s.Bus.Emit(events.TypeSessionUpdated, id, map[string]any{"archived": archived})
	if archived {
		s.writeJSON(w, http.StatusOK, map[string]any{"archived": true})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"restored": true})
}
