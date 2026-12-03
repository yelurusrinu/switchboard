package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/appversion"
	"github.com/bhargava/equal-work-manager/backend/internal/dispatchhome"
	"github.com/bhargava/equal-work-manager/backend/internal/harness"
	"github.com/bhargava/equal-work-manager/backend/internal/sandbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func (s *Server) handleInboxOAuthCallback(w http.ResponseWriter, r *http.Request) {
	if s.Inbox == nil || s.Inbox.OAuth == nil {
		http.NotFound(w, r)
		return
	}
	s.Inbox.OAuth.HandleCallback(w, r)
}

// handleHealthz is the plain liveness probe Caddy and uptime checks hit; it touches nothing.
func handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("ok"))
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": s.Version,
	})
}

// handleBootstrap reports whether the Manager already has an account. It is
// deliberately unauthenticated so the UI can tell "needs setup" from
// "needs login" before it holds any token.
func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	count, err := s.Store.UserCount(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the Manager database.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"initialized": count > 0,
		/**
		 * How to sign in, which is now the only thing this screen decides.
		 *
		 * There is no local account creation and no password form, so the
		 * old "is sign-up open" question has no meaning: who may enter is
		 * decided by the email domain on a verified Google identity. The UI
		 * needs to know whether a provider is configured at all, because a
		 * Manager without one (the desktop app, a dev server) shows no
		 * sign-in screen rather than a button that cannot work.
		 */
		"sso": s.SSO.Enabled(),
		// "google" | "cognito" | "": picks the sign-in button's label in web/src/components/SignIn.tsx.
		"ssoProvider": s.SSO.ProviderName(),
		"version":     s.Version,
		/**
		 * Whether this Manager wants a password at all.
		 *
		 * The desktop app runs on loopback for the person at the machine, where
		 * a password guards nothing, so the sign-in screen is skipped entirely.
		 * Reported here because this endpoint already answers "what should the
		 * first screen show", and the alternative is the UI probing an
		 * authenticated route and reading a 200 as permission, which is a
		 * guess rather than an answer.
		 */
		"localTrust": s.LocalTrust,
	})
}

// handleBootstrapClaim creates the first administrator. It works only while no
// user exists, so it cannot be used to add accounts later.
func (s *Server) handleBootstrapClaim(w http.ResponseWriter, r *http.Request) {
	count, err := s.Store.UserCount(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the Manager database.", err)
		return
	}
	if count > 0 {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected,
			"The Manager is already set up. Ask an administrator for a token.", nil)
		return
	}

	var body struct {
		Name string `json:"name"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		body.Name = "admin"
	}

	user, token, err := s.Store.CreateUser(r.Context(), body.Name, store.RoleAdmin)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Could not create the account.", err)
		return
	}
	s.Log.Info("bootstrapped first administrator", "user", user.Name)
	s.writeJSON(w, http.StatusCreated, map[string]any{"user": user, "token": token})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, userFrom(r.Context()))
}

func (s *Server) handleServers(w http.ResponseWriter, r *http.Request) {
	info := s.Sessions.ServerInfo()
	s.writeJSON(w, http.StatusOK, map[string]any{"items": []any{info}})
}

func (s *Server) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	info := s.Sessions.ServerInfo()
	// Sanitized by construction: no tokens, no prompts, no tool output, and the
	// socket path is a local path the user already knows.
	s.writeJSON(w, http.StatusOK, map[string]any{
		"manager": map[string]any{
			"version":         s.Version,
			"goVersion":       runtime.Version(),
			"os":              runtime.GOOS,
			"arch":            runtime.GOARCH,
			"requestCount":    s.requestCount.Load(),
			"errorCount":      s.errorCount.Load(),
			"wsClients":       s.wsClients.Load(),
			"busSubscribers":  s.Bus.SubscriberCount(),
			"watchedSessions": s.Sessions.WatchedCount(),
		},
		"server": info,
		"harness": map[string]any{
			"protocolVersion": harness.APIVersionMajor,
			"capabilities":    s.Sessions.Capabilities(),
			"socketPath":      info.SocketPath,
			"bridgeOwned":     info.BridgeOwned,
		},
	})
}

// atoiOr parses a query parameter, falling back to a default. A malformed value is
// treated as absent rather than as an error, matching how limit and cursor behave.
func atoiOr(value string, fallback int) int {
	if value == "" {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opts := sessions.ListOptions{
		IncludeArchived: q.Get("includeArchived") == "true",
		// Default on: jcode keeps every session it ever created, and most are
		// empty shells from tooling. Pass onlyActive=false to see all of them.
		OnlyActive: q.Get("onlyActive") != "false",
		SinceHours: atoiOr(q.Get("sinceHours"), 0),
		Status:     q.Get("status"),
		Project:    q.Get("project"),
		Query:      q.Get("q"),
		Sort:       q.Get("sort"),
	}
	if v := q.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			opts.Limit = n
		}
	}
	if v := q.Get("cursor"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			opts.Cursor = n
		}
	}

	/**
	 * jcode's sessions, when there is a jcode to ask.
	 *
	 * Absent is a real state, not a broken one: the bridge may not be installed,
	 * and Claude Code sessions below do not depend on it. Listing used to
	 * dereference this unconditionally and panic, which turned "jcode is not
	 * installed" into a 500 on the one screen that had something to show.
	 */
	// Open tasks per session (ROADMAP X1): a session with any is "Needs you".
	openTasks, err := s.Store.NeedsYouCounts(r.Context())
	if err != nil {
		s.Log.Warn("could not count open tasks", "error", err)
		openTasks = map[string]int{}
	}
	opts.OpenTasks = openTasks

	var result sessions.ListResult
	if s.Sessions != nil {
		unpaged := opts
		unpaged.Unpaged = true
		listed, err := s.Sessions.List(r.Context(), unpaged)
		if err != nil {
			s.failFromHarness(w, r, err)
			return
		}
		result = *listed
	}

	/**
	 * Claude Code sessions join the same list.
	 *
	 * Merged here, before enrichment and filtering, so they pick up group
	 * assignment, display names, favourites, tags and hiding for free. A second
	 * list would mean a second sidebar and a second set of filters that would
	 * drift out of step with this one.
	 *
	 * Added even when the CLI has since been uninstalled: the conversation is
	 * still on disk and still worth reading, and silently dropping sessions the
	 * user created would look like data loss.
	 */
	for _, info := range s.claude().List() {
		createdAt := info.CreatedAt
		state := sessions.State("IDLE")
		if info.Running {
			state = "RUNNING"
		}
		result.Items = append(result.Items, sessions.Summary{
			SessionID:  info.SessionID,
			ServerID:   "local",
			Runtime:    info.Runtime,
			Title:      filepath.Base(info.WorkingDir),
			WorkingDir: info.WorkingDir,
			State:      state,
			RawStatus:  string(state),
			// Observed rather than deduced: the Manager owns the subprocess.
			StateSource: sessions.StateSourceObserved,
			Provider:    "Claude Code",
			CreatedAt:   &createdAt,
			UpdatedAt:   &createdAt,
			Freshness:   sessions.FreshnessLive,
			// The conversation on disk, so the size column means the same thing
			// for both runtimes. Left unset, every Claude Code row read "0 B"
			// however long the conversation had grown.
			TranscriptBytes: info.TranscriptBytes,
			Model:           info.Model,
		})
		result.Total += 1
	}

	// The third runtime, listed the same way and for the same reason.
	for _, info := range s.codex().List() {
		createdAt := info.CreatedAt
		state := sessions.State("IDLE")
		if info.Running {
			state = "RUNNING"
		}
		result.Items = append(result.Items, sessions.Summary{
			SessionID:  info.SessionID,
			ServerID:   "local",
			Runtime:    info.Runtime,
			Title:      filepath.Base(info.WorkingDir),
			WorkingDir: info.WorkingDir,
			State:      state,
			RawStatus:  string(state),
			// Observed rather than deduced: the Manager owns the subprocess.
			StateSource: sessions.StateSourceObserved,
			Provider:    "Codex",
			CreatedAt:   &createdAt,
			UpdatedAt:   &createdAt,
			Freshness:   sessions.FreshnessLive,
			// The size of the CLI's own rollout on disk. The comment that
			// stood here claimed the thread was somewhere this package does
			// not read, and that was simply wrong: ~/.codex/sessions holds a
			// JSONL per thread, which is the same evidence the transcript
			// itself is read from. Every Codex row showed 0 B because of it.
			TranscriptBytes: info.TranscriptBytes,
			Model:           info.Model,
		})
		result.Total += 1
	}

	// Open terminals, which live only in this process.
	for _, item := range s.terminalSummaries() {
		result.Items = append(result.Items, item)
		result.Total += 1
	}

	// Enrichment and Manager-side filtering.
	//
	// Both metadata and group assignments are read once for the whole page rather
	// than per session. A failure in either is logged and treated as "no data"
	// rather than skipping enrichment altogether: an earlier version nested this
	// in an else branch, so a metadata error silently dropped group ids and every
	// group filter with them.
	metadata, err := s.Store.AllSessionMetadata(r.Context(), "local")
	if err != nil {
		s.Log.Warn("could not load session metadata", "error", err)
		metadata = map[string]*store.SessionMetadata{}
	}
	// The other runtimes are merged after the service's pass, so their open
	// tasks are folded in here, before the handler's status filter runs.
	// Their project too: without it Claude Code, Codex and Terminal sessions
	// fell out of project grouping entirely (ROADMAP T5).
	for i := range result.Items {
		if result.Items[i].Project == "" {
			result.Items[i].Project = sessions.ProjectName(result.Items[i].WorkingDir)
		}
		if result.Items[i].OpenTasks > 0 {
			continue // already counted by the service (jcode)
		}
		if n := openTasks[result.Items[i].SessionID]; n > 0 {
			result.Items[i].OpenTasks = n
			result.Items[i].Attention = append(result.Items[i].Attention, sessions.AttentionTasks)
		}
	}
	groups, err := s.Store.SessionGroups(r.Context(), "local")
	if err != nil {
		s.Log.Warn("could not load group assignments", "error", err)
		groups = map[string]string{}
	}

	favoriteOnly := q.Get("favorite") == "true"
	tag := strings.ToLower(strings.TrimSpace(q.Get("tag")))
	includeHidden := q.Get("includeHidden") == "true"
	groupFilter := strings.TrimSpace(q.Get("groupId"))
	ungroupedOnly := q.Get("ungrouped") == "true"
	projectFilter := strings.TrimSpace(q.Get("project"))
	// Same normalisation the service applies, so the two cannot disagree about
	// what "running" means.
	statusFilter := strings.ToUpper(strings.TrimSpace(q.Get("status")))

	/**
	 * Whose sessions to show: yours, and anything shared with you.
	 *
	 * Not a filter any more. Sessions are private to whoever created them, and
	 * the same rule is enforced on every route that takes a session id, so a
	 * row missing from this list is genuinely unreachable rather than merely
	 * hidden. See store.CanSeeSession.
	 *
	 * The set is fetched once for the page rather than asked per row: this is
	 * the busiest query in the app, and a lookup per session is how a sidebar
	 * becomes slow at a few hundred of them.
	 *
	 * `unrestricted` is the super administrator, for whom there is nothing to
	 * filter. It is a separate value rather than an empty set because "sees
	 * everything" and "sees nothing" are opposite answers.
	 */
	caller := userFrom(r.Context())
	visibleIDs, unrestricted, err := s.Store.VisibleSessionIDs(r.Context(), caller, "local")
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Could not read session ownership.", err)
		return
	}

	filtered := make([]sessions.Summary, 0, len(result.Items))
	for _, item := range result.Items {
		item.GroupID = groups[item.SessionID]
		// The in-app assistant's own session is the Manager's machinery, not
		// the user's work: it never appears in the list.
		// Not counted down here: the "dropped" pass below already does, and
		// doing both took the total below zero ("-65 more").
		if IsAssistantSession(item.WorkingDir) {
			continue
		}

		/**
		 * The project filter, applied to the runtimes that arrive after it ran.
		 *
		 * The session service filters what it lists, but Claude Code and Codex
		 * sessions are appended above — after that pass — so `?project=` had no
		 * effect on them at all. Harmless while the only caller was the sidebar,
		 * which offers the filter as one of several; not harmless for "resume a
		 * session in this project", where the whole promise is that the list
		 * holds that project and nothing else. It listed every /tmp session on
		 * the machine instead.
		 *
		 * Matched on the derived project name, which for these two runtimes is
		 * the last segment of the working directory, because that is what the
		 * merge above sets and what the service compares for jcode.
		 */
		if projectFilter != "" && item.Runtime != "" && item.Runtime != "jcode" {
			if projectNameOf(item.WorkingDir) != projectFilter {
				continue
			}
		}

		/*
		 * The status filter, for the sessions that did not go through it.
		 *
		 * jcode's sessions are filtered inside Sessions.List. Claude Code's are
		 * merged into the result AFTER that call, so every status filter let
		 * them straight through: "Running" listed 25 sessions of which 22 were
		 * idle Claude Code shells from three weeks ago, and "Needs attention"
		 * listed the same 22 with no attention on them at all. A filter that
		 * returns rows it excludes is worse than no filter, because the count
		 * beside it is then wrong too.
		 *
		 * Applied only to the merged runtimes, so jcode keeps the service's
		 * own comparison and this cannot disagree with it: both now call the
		 * same MatchesStatus, which is the point of it being a function.
		 */
		if item.Runtime != "" && item.Runtime != "jcode" &&
			!sessions.MatchesStatus(statusFilter, item.State, item.Attention) {
			continue
		}

		md, hasMetadata := metadata[item.SessionID]
		if hasMetadata {
			item.DisplayName = md.DisplayName
			item.CreatedBy = md.CreatedBy
			// jcode keeps `archived` on its own side and reports it in the
			// listing. A Claude Code session has no bridge to hold that flag, so
			// the Manager's own `hidden` metadata carries it, and the row has to
			// say so or an archived session would still read as active.
			if item.Runtime == "claude-code" && md.Hidden {
				item.Archived = true
			}
		}
		// Private by default. A row nobody can see is not listed, and every
		// session route applies the same rule, so this is a boundary rather
		// than a presentation choice.
		if !unrestricted && !visibleIDs[item.SessionID] {
			continue
		}
		if favoriteOnly && (!hasMetadata || !md.Favorite) {
			continue
		}
		if tag != "" && (!hasMetadata || !containsString(md.Tags, tag)) {
			continue
		}
		if !includeHidden && hasMetadata && md.Hidden {
			continue
		}
		// Filtering by group is what makes a large list navigable once the user
		// has arranged one.
		if groupFilter != "" && item.GroupID != groupFilter {
			continue
		}
		if ungroupedOnly && item.GroupID != "" {
			continue
		}
		filtered = append(filtered, item)
	}

	/**
	 * The total counts what survived, not what was counted before filtering.
	 *
	 * `Total` is set by the session service before this pass runs, and this
	 * pass drops hidden, archived, unfavourited and out-of-group rows without
	 * telling it. The sidebar therefore read "46 / 65" with no way to reach the
	 * other nineteen: they were not on a later page, they were filtered out.
	 * A count that disagrees with the list is worse than no count, because it
	 * invites hunting for rows that were never coming.
	 *
	 * So the service returns everything unpaged and the page is cut here,
	 * after the merge and every filter.
	 */
	// Paged here, after every filter, so Total and HasMore describe the rows
	// the caller can actually reach.
	sessions.SortSessions(filtered, opts.Sort)
	result.Total = len(filtered)
	limit := opts.Limit
	switch {
	case limit <= 0:
		limit = 50
	case limit > sessions.MaxPageSize:
		limit = sessions.MaxPageSize
	}
	start := opts.Cursor
	if start < 0 || start > len(filtered) {
		start = 0
	}
	end := min(start+limit, len(filtered))
	result.Items = filtered[start:end]
	result.HasMore = end < len(filtered)
	result.NextCursor = nil
	if result.HasMore {
		next := end
		result.NextCursor = &next
	}

	s.writeJSON(w, http.StatusOK, result)
}

func containsString(haystack []string, needle string) bool {
	for _, v := range haystack {
		if v == needle {
			return true
		}
	}
	return false
}

// createGuardKey is what a "create a session" request is told apart by: the folder AND the task. Every default agent
// shares one folder, so the folder alone would refuse a second, different task started within seconds.
func createGuardKey(dir, prompt, context string) string {
	sum := sha256.Sum256([]byte(prompt + "\x00" + context))
	return "create:" + dir + ":" + hex.EncodeToString(sum[:8])
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WorkingDir string `json:"workingDir"`
		Prompt     string `json:"prompt"`
		// Context is an imported conversation (see internal/importer): saved
		// into the new session as context, with no turn, before any prompt.
		Context string `json:"context"`
	}
	if !s.decodeLimited(w, r, &body, 8<<20) {
		return
	}

	// No folder, or one an agent must never start in ("/", a system folder, your whole home): the server chooses
	// (Preferences → Agents, else the Dispatch home) rather than the page guessing. See agent_folder.go.
	dir := strings.TrimSpace(body.WorkingDir)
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
	/**
	 * Inside the caller's workspace, and nowhere else.
	 *
	 * This used to be `filepath.Abs` and a stat, which accepted any path on
	 * the machine: a workingDir of "/etc" created a session in /etc, confirmed
	 * on the deployed server. The picker refused that path while this endpoint
	 * granted it, so the boundary people could see was not the one being
	 * enforced.
	 *
	 * The same resolver the picker uses, so there is one answer to "is this
	 * path allowed" rather than two that can drift apart.
	 */
	abs, err := resolveWithinWorkspace(userFrom(r.Context()), dir)
	if err != nil {
		// One message for "outside your workspace" and "does not exist", so
		// the endpoint cannot be used to discover what is on the disk.
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"That folder is not available.", err)
		return
	}
	st, err := os.Stat(abs)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeFilesystemError, "That directory does not exist.", err)
		return
	}
	if !st.IsDir() {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That path is not a directory.", nil)
		return
	}

	// Duplicate-submission guard: protocol v1 has no idempotency keys, so a
	// double-clicked Create must not produce two sessions.
	// Keyed on the folder AND what was asked, not the folder alone: every default agent shares one folder
	// (workspaces/default-agent), so two different tasks started together must both go through. The same task
	// sent twice in a moment (a double click) is still refused.
	if err := s.Sessions.GuardCommand(createGuardKey(abs, body.Prompt, body.Context), 3*time.Second); err != nil {
		s.fail(w, r, http.StatusTooManyRequests, sessions.CodeOperationRejected,
			"A session for this directory was just created. Try again in a moment.", err)
		return
	}

	s.Log.Info("new session folder", "asked", body.WorkingDir, "using", abs)
	summary, err := s.Sessions.Create(r.Context(), abs)
	if err != nil {
		s.failFromHarness(w, r, err)
		return
	}

	/**
	 * Record who made it, before anything else can fail.
	 *
	 * There is no way to work this out later: the runtimes do not record it,
	 * and until now neither did the Manager. A session whose owner was missed
	 * is permanently unattributed, so this happens immediately after creation
	 * rather than at the end of the handler with the project and metadata
	 * writes that may return early.
	 *
	 * A failure here is logged and not fatal. The session exists and works;
	 * refusing to return it because a metadata row did not write would be a
	 * worse outcome than one session that shows up under All rather than Mine.
	 */
	if user := userFrom(r.Context()); user != nil {
		if err := s.Store.SetSessionOwner(r.Context(), "local", summary.SessionID, user.ID, ""); err != nil {
			s.Log.Warn("could not record session ownership",
				"session", summary.SessionID, "user", user.ID, "error", err)
		} else {
			summary.CreatedBy = user.ID
		}
	}

	// Record the project so the New Session picker remembers it.
	if _, err := s.Store.UpsertProject(r.Context(), store.Project{
		ServerID: "local",
		Name:     filepath.Base(abs),
		Path:     abs,
	}); err != nil {
		s.Log.Warn("could not record project", "error", err)
	}

	/**
	 * An imported conversation goes in first, as context only: jcode saves it
	 * without running a turn, so the session opens with the history in place
	 * and costs nothing until the user writes. Waited for, so a first prompt
	 * sent below cannot arrive before the history it follows.
	 */
	if history := strings.TrimSpace(body.Context); history != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		err := s.Sessions.AppendContextViaCreator(ctx, summary.SessionID, history)
		cancel()
		if err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected,
				"The session was created, but jcode did not accept the imported conversation: "+err.Error(), err)
			return
		}
	}

	if prompt := strings.TrimSpace(body.Prompt); prompt != "" {
		/**
		 * A note about the sandbox, on the first turn only.
		 *
		 * Documentation, not a control: the restriction is the mount
		 * namespace. This exists so that an agent meeting the edge reads
		 * "No such file or directory" as "unreachable" rather than "this
		 * repository is broken", and stops re-checking paths or re-cloning.
		 * Empty when there is no sandbox, so it never claims a boundary that
		 * is not there. See internal/sandbox/orientation.go.
		 */
		prompt = sandbox.WithOrientation(prompt, abs)
		prompt = sandbox.WithTerse(prompt)
		prompt = sandbox.WithMailHint(prompt)
		// The watcher is the normal route, but a brand-new session usually has
		// none: jcode refuses to attach a session with no content, so Open fails
		// until the first turn has run. Falling back to the creator connection,
		// which create_session already attached to this exact session, is what
		// lets that first turn happen at all.
		//
		// Without this the session was created and then stranded: no content, so
		// no attach; no attach, so no prompt; no prompt, so no content. It never
		// reached disk and every later open answered 404.
		var err error
		if watcher, ok := s.watcher(summary.SessionID); ok {
			err = watcher.Send(prompt)
		} else {
			err = s.Sessions.SendViaCreator(summary.SessionID, prompt)
		}
		if err != nil {
			s.Log.Warn("created session but initial prompt failed", "error", err)
		}
	}
	s.writeJSON(w, http.StatusCreated, summary)
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	/**
	 * Subprocess runtimes answer here too, not only on open.
	 *
	 * This route asked jcode alone, so a deep link to a Claude Code or Codex
	 * session answered SESSION_NOT_FOUND for a session the sidebar was
	 * listing two panes away. The open route already knew better; this one had
	 * simply never been taught, which is what happens when a second runtime is
	 * threaded through by following the first one's call sites.
	 *
	 * Found by creating a Codex session over the API and asking for it back.
	 * The same request confirmed the bug on Claude Code, which had it all
	 * along.
	 */
	if snapshot := s.claudeSnapshot(id); snapshot != nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"snapshot": snapshot, "watched": true})
		return
	}
	if snapshot := s.codexSnapshot(id); snapshot != nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"snapshot": snapshot, "watched": true})
		return
	}
	if snapshot := s.terminalSnapshot(id); snapshot != nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"snapshot": snapshot, "watched": true})
		return
	}

	watcher, ok := s.watcher(id)
	if !ok {
		// Not open: report what the list knows rather than forcing an attach,
		// which would consume a connection for a read.
		//
		// Looked up by id, not searched within a page. This asked List for
		// 1,000, which MaxPageSize clamps to 500, so on a machine with 1,500
		// sessions a deep link to anything outside the first page answered 404
		// for a session the harness knew about.
		summary, found, err := s.Sessions.SummaryFor(r.Context(), id)
		if err != nil {
			s.failFromHarness(w, r, err)
			return
		}
		if !found {
			s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "That session was not found.", nil)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"summary": summary, "watched": false})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"snapshot": watcher.Snapshot(), "watched": true})
}

func (s *Server) handleOpenSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	/**
	 * Claude Code sessions answer here, not through jcode.
	 *
	 * There is nothing to attach to: the conversation is on disk and a turn is
	 * a subprocess. Passing the id to jcode would fail with "unknown session",
	 * which is true of jcode and false of the session.
	 *
	 * See claudeSnapshot in claude.go for why the shape is shared.
	 */
	if snapshot := s.claudeSnapshot(id); snapshot != nil {
		s.writeJSON(w, http.StatusOK, snapshot)
		return
	}
	if snapshot := s.codexSnapshot(id); snapshot != nil {
		s.writeJSON(w, http.StatusOK, snapshot)
		return
	}
	if snapshot := s.terminalSnapshot(id); snapshot != nil {
		s.writeJSON(w, http.StatusOK, snapshot)
		return
	}
	watcher, err := s.Sessions.Open(r.Context(), id)
	if err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	viewed := true
	if _, err := s.Store.UpdateSessionMetadata(r.Context(), "local", id, store.MetadataPatch{Viewed: &viewed}); err != nil {
		s.Log.Warn("could not record view", "error", err)
	}
	s.writeJSON(w, http.StatusOK, watcher.Snapshot())
}

/**
 * watcher returns the open watcher for a session, or reports that there is
 * none.
 *
 * Exists because `s.Sessions.Watcher(id)` is a nil dereference when the
 * harness never connected, and that has now been the same bug four times:
 * three handlers fixed individually, and six more found by a test that was
 * only meant to check who could reach a route. Each fix was correct and none
 * of them stopped the next one, because the next one was a different handler
 * written the same way.
 *
 * A nil Sessions and a session that is not open are the same answer to the
 * caller — there is nothing attached to act on — so they are the same branch
 * here, and the caller keeps its own wording for why that matters.
 */
func (s *Server) watcher(id string) (*sessions.Watcher, bool) {
	if s.Sessions == nil {
		return nil, false
	}
	return s.Sessions.Watcher(id)
}

func (s *Server) handleForceOpenSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.Sessions == nil {
		s.fail(w, r, http.StatusServiceUnavailable, sessions.CodeServerConnectionFailed,
			"Not connected to a runtime.", nil)
		return
	}
	watcher, err := s.Sessions.ForceOpen(r.Context(), id)
	if err != nil {
		if sessions.MapHarnessError(err) == sessions.CodeSessionInUse {
			s.fail(
				w,
				r,
				http.StatusConflict,
				sessions.CodeUnsupportedCapability,
				"jcode refused the force takeover. Close the other jcode window manually, then retry here.",
				err,
			)
			return
		}
		s.failFromHarness(w, r, err)
		return
	}
	viewed := true
	if _, err := s.Store.UpdateSessionMetadata(r.Context(), "local", id, store.MetadataPatch{Viewed: &viewed}); err != nil {
		s.Log.Warn("could not record view", "error", err)
	}
	s.writeJSON(w, http.StatusOK, watcher.Snapshot())
}

func (s *Server) handleCloseSession(w http.ResponseWriter, r *http.Request) {
	// Closing a view never stops the jcode session: the server owns lifetime.
	// Nothing attached means nothing to close, which is the state asked for.
	if s.Sessions != nil {
		s.Sessions.Close(r.PathValue("id"))
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"closed": true})
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	// Claude Code keeps its own transcript on disk; see handleClaudeHistory.
	if s.isClaudeSession(id) {
		s.handleClaudeHistory(w, r)
		return
	}
	// Codex keeps its thread on disk too; see handleCodexHistory.
	if s.isCodexSession(id) {
		s.handleCodexHistory(w, r)
		return
	}
	// A terminal has a screen, not a transcript; the socket replays it.
	if s.isTerminalSession(id) {
		s.writeJSON(w, http.StatusOK, map[string]any{"messages": []any{}})
		return
	}

	// History requires attachment, so opening is implied by asking for it.
	watcher, err := s.Sessions.Open(r.Context(), id)
	if err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	messages, err := watcher.History(r.Context())
	if err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"sessionId": id,
		"messages":  messages,
		"freshness": "LIVE",
	})
}

func (s *Server) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	/**
	 * Runtime first, before the body is touched.
	 *
	 * A request body is a stream that can only be read once. Delegating *after*
	 * decoding here left handleClaudeMessage decoding an already-drained reader,
	 * which failed as "EOF" and surfaced in the UI as "The request body is not
	 * valid." for every message typed into a Claude Code session: the session
	 * opened, showed its history, and then refused to talk.
	 *
	 * Both handlers validate the same field in the same way, so nothing is lost
	 * by letting the delegate do it.
	 */
	if s.isClaudeSession(id) {
		// Claude Code runs the turn as a subprocess; see handleClaudeMessage.
		s.handleClaudeMessage(w, r)
		return
	}
	if s.isCodexSession(id) {
		// Same reason, different CLI; see handleCodexMessage.
		s.handleCodexMessage(w, r)
		return
	}

	var body struct {
		Content string `json:"content"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	content := strings.TrimSpace(body.Content)
	if content == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "The message is empty.", nil)
		return
	}
	if len(content) > 512*1024 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "The message is too long.", nil)
		return
	}

	watcher, err := s.Sessions.Open(r.Context(), id)
	if err != nil {
		// A session created without a first prompt holds no content, and jcode
		// will not attach one, so Open fails and the message that would give it
		// content could never be delivered: the session stayed stranded for good.
		// If this Manager created it, the creator connection is still attached to
		// exactly that session and can carry the first message.
		if creatorErr := s.Sessions.SendViaCreator(id, content); creatorErr == nil {
			s.writeJSON(w, http.StatusAccepted, map[string]any{"accepted": true, "sessionId": id})
			return
		}
		s.failFromHarness(w, r, err)
		return
	}
	// Tasks the user closed since the last turn, so the agent stops re-listing them.
	content, undoNote := s.closedTaskNote(r.Context(), id, content)
	if err := watcher.Send(content); err != nil {
		undoNote()
		s.failFromHarness(w, r, err)
		return
	}
	// The harness acknowledges by event, not by reply, so this is Accepted
	// rather than OK and the UI waits for session.turn_started.
	s.writeJSON(w, http.StatusAccepted, map[string]any{"accepted": true, "sessionId": id})
}

func (s *Server) handleSteer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Content string `json:"content"`
		Urgent  bool   `json:"urgent"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	content := strings.TrimSpace(body.Content)
	if content == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "The message is empty.", nil)
		return
	}
	watcher, ok := s.watcher(id)
	if !ok {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "Open the session before steering it.", nil)
		return
	}
	if err := watcher.Steer(r.Context(), content, body.Urgent); err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]any{"accepted": true})
}

func (s *Server) handleInterrupt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// Claude Code interrupts by signalling its subprocess, not through jcode.
	if s.isClaudeSession(id) {
		s.handleClaudeInterrupt(w, r)
		return
	}
	if s.isCodexSession(id) {
		s.handleCodexInterrupt(w, r)
		return
	}
	/**
	 * No jcode is a real state, not a broken one.
	 *
	 * The bridge may not be installed, and Claude Code and Codex sessions do
	 * not need it. Every other session route already checks this; interrupt
	 * dereferenced it and panicked, turning "jcode is not installed" into a
	 * 500 and a stack trace. Found by a test that only meant to check an
	 * operator was not refused here.
	 */
	if s.Sessions == nil {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "Open the session before interrupting it.", nil)
		return
	}
	watcher, ok := s.watcher(id)
	if !ok {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "Open the session before interrupting it.", nil)
		return
	}
	if err := watcher.Interrupt(r.Context()); err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"interrupted": true})
}

// handleDeleteQueuedMessage removes one held prompt without ever sending it.
//
// The queue is Manager-side state, not a harness request, so a not-found
// answers 404 directly rather than going through failFromHarness, which
// exists to translate errors that came back from jcode.
func (s *Server) handleDeleteQueuedMessage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	messageID := r.PathValue("messageId")
	if s.Sessions == nil {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "Open the session before managing its queue.", nil)
		return
	}
	watcher, ok := s.watcher(id)
	if !ok {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "Open the session before managing its queue.", nil)
		return
	}
	if err := watcher.RemoveQueued(messageID); err != nil {
		if errors.Is(err, sessions.ErrQueuedMessageNotFound) {
			s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound,
				"That message is no longer queued. It may already have been sent or removed.", err)
			return
		}
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeUnknown, "Could not remove the queued message.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"removed": true})
}

// handleEditQueuedMessage rewrites one held prompt in place.
//
// PATCH rather than DELETE-then-POST, because those two are not the same
// operation: a resend goes to the back of the queue, so correcting a typo in
// the first of three held prompts would silently reorder them.
func (s *Server) handleEditQueuedMessage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	messageID := r.PathValue("messageId")
	if s.Sessions == nil {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "Open the session before managing its queue.", nil)
		return
	}
	watcher, ok := s.watcher(id)
	if !ok {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "Open the session before managing its queue.", nil)
		return
	}
	// The shared decoder, so this gets the same size bound and unknown-field
	// strictness as every other body.
	var body struct {
		Content string `json:"content"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if err := watcher.EditQueued(messageID, body.Content); err != nil {
		switch {
		case errors.Is(err, sessions.ErrQueuedMessageNotFound):
			s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound,
				"That message is no longer queued. It may already have been sent or removed.", err)
		case errors.Is(err, sessions.ErrEmptyPrompt):
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
				"A queued prompt cannot be empty. Delete it instead.", err)
		default:
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeUnknown, "Could not edit the queued message.", err)
		}
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"edited": true})
}

// handleForcePushQueuedMessage interrupts the running turn, sends a held
// prompt immediately, and removes it from the queue.
func (s *Server) handleForcePushQueuedMessage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	messageID := r.PathValue("messageId")
	if s.Sessions == nil {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "Open the session before managing its queue.", nil)
		return
	}
	watcher, ok := s.watcher(id)
	if !ok {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "Open the session before managing its queue.", nil)
		return
	}
	if err := watcher.ForcePushQueued(r.Context(), messageID); err != nil {
		if errors.Is(err, sessions.ErrQueuedMessageNotFound) {
			s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound,
				"That message is no longer queued. It may already have been sent or removed.", err)
			return
		}
		s.failFromHarness(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sent": true})
}

// handleCompact asks jcode to summarise the transcript so far.
//
// The harness refuses a session with too little to compact, and it gives a real
// reason when it does ("need more than 10 messages, have 7"). That reason is
// forwarded rather than replaced with the Manager's generic wording: "jcode
// rejected the request as invalid" tells the user nothing they can act on,
// whereas the true sentence tells them to come back later.
func (s *Server) handleCompact(w http.ResponseWriter, r *http.Request) {
	watcher, ok := s.watcher(r.PathValue("id"))
	if !ok {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "Open the session before compacting it.", nil)
		return
	}
	if err := watcher.Compact(r.Context()); err != nil {
		if reason := compactRefusal(err); reason != "" {
			s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, reason, err)
			return
		}
		s.failFromHarness(w, r, err)
		return
	}
	// Accepted, not done: the summary arrives later as a session.compacted event.
	s.writeJSON(w, http.StatusOK, map[string]any{"accepted": true})
}

/**
 * Pull the human-readable reason out of a refused compaction.
 *
 * jcode answers with a markdown context report whose last line is the actual
 * finding, marked with a warning sign:
 *
 *	⚠ **Cannot compact:** Not enough messages to compact (need more than 10, have 7)
 *
 * Only that sentence is wanted. The rest is a status block written for a
 * terminal, and showing it in a toast would bury the one line that matters.
 * Returns empty when the error is not of this shape, so an unrecognised failure
 * falls through to the ordinary mapping rather than being mangled into one.
 */
func compactRefusal(err error) string {
	text := err.Error()
	marker := "Cannot compact:"
	at := strings.Index(text, marker)
	if at < 0 {
		return ""
	}
	reason := text[at+len(marker):]
	// Strip the markdown emphasis jcode uses for the terminal, then trim: the
	// closing `**` sits before the space, so trimming first leaves one behind.
	reason = strings.TrimSpace(strings.ReplaceAll(reason, "**", ""))
	if line, _, found := strings.Cut(reason, "\n"); found {
		reason = strings.TrimSpace(line)
	}
	if reason == "" {
		return ""
	}
	if !strings.HasSuffix(reason, ".") {
		reason += "."
	}
	return "jcode cannot compact this session yet: " + reason
}

// handleClear discards a session's transcript. Destructive and not undoable;
// the confirmation lives in the UI, because only it can ask.
func (s *Server) handleClear(w http.ResponseWriter, r *http.Request) {
	watcher, ok := s.watcher(r.PathValue("id"))
	if !ok {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "Open the session before clearing it.", nil)
		return
	}
	if err := watcher.Clear(r.Context()); err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"cleared": true})
}

func (s *Server) handleAcknowledge(w http.ResponseWriter, r *http.Request) {
	watcher, ok := s.watcher(r.PathValue("id"))
	if !ok {
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "That session is not open.", nil)
		return
	}
	watcher.Acknowledge()
	s.writeJSON(w, http.StatusOK, watcher.Snapshot())
}

func (s *Server) handleArchive(w http.ResponseWriter, r *http.Request) {
	// A Claude Code session has no bridge to archive it on; see
	// setClaudeArchived. Without this, archiving one answered 404 forever and
	// the row could not be filed away at all.
	if s.isClaudeSession(r.PathValue("id")) {
		s.setClaudeArchived(w, r, true)
		return
	}
	// Same story for Codex: no bridge, so archiving is the Manager's own
	// metadata rather than something the runtime knows about.
	if s.isCodexSession(r.PathValue("id")) {
		s.setClaudeArchived(w, r, true)
		return
	}
	// A terminal has no transcript to keep, so archiving it ends the shell.
	if s.isTerminalSession(r.PathValue("id")) {
		s.handleCloseTerminal(w, r)
		return
	}
	if err := s.Sessions.Archive(r.Context(), r.PathValue("id")); err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	// Archive hides; it never deletes a transcript, and protocol v1 has no
	// session deletion at all.
	s.writeJSON(w, http.StatusOK, map[string]any{"archived": true})
}

func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request) {
	if s.isClaudeSession(r.PathValue("id")) {
		s.setClaudeArchived(w, r, false)
		return
	}
	if s.isCodexSession(r.PathValue("id")) {
		s.setClaudeArchived(w, r, false)
		return
	}
	if err := s.Sessions.Restore(r.Context(), r.PathValue("id")); err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"archived": false})
}

func (s *Server) handleRename(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title string `json:"title"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	title := strings.TrimSpace(body.Title)
	// Terminals, Claude Code and Codex have no rename in their own tools, so
	// the name is the Manager's to keep (ROADMAP T5): the list already shows
	// displayName before a runtime's title.
	if s.isTerminalSession(id) || s.isClaudeSession(id) || s.isCodexSession(id) {
		if title == "" {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "A name is required.", nil)
			return
		}
		if _, err := s.Store.UpdateSessionMetadata(r.Context(), "local", id, store.MetadataPatch{DisplayName: &title}); err != nil {
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save the name.", err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"renamed": true})
		return
	}
	if s.Sessions == nil {
		s.fail(w, r, http.StatusServiceUnavailable, sessions.CodeServerConnectionFailed,
			"Not connected to a runtime.", nil)
		return
	}
	if err := s.Sessions.Rename(r.Context(), id, title); err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"renamed": true})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	// Claude Code takes --model per turn; see handleClaudeModels.
	if s.isClaudeSession(r.PathValue("id")) {
		s.handleClaudeModels(w, r)
		return
	}
	// Codex keeps its own catalogue on disk; see handleCodexModels.
	if s.isCodexSession(r.PathValue("id")) {
		s.handleCodexModels(w, r)
		return
	}
	watcher, err := s.Sessions.Open(r.Context(), r.PathValue("id"))
	if err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	models, current, err := watcher.Models(r.Context())
	if err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	// Never a hardcoded catalog: this is whatever jcode reports right now.
	s.writeJSON(w, http.StatusOK, map[string]any{"models": models, "current": current})
}

func (s *Server) handleSetModel(w http.ResponseWriter, r *http.Request) {
	// Before the body is read: delegating afterwards would hand the other
	// handler a drained stream. See the note on handleSendMessage.
	if s.isClaudeSession(r.PathValue("id")) {
		s.handleClaudeSetModel(w, r)
		return
	}
	if s.isCodexSession(r.PathValue("id")) {
		s.handleCodexSetModel(w, r)
		return
	}
	var body struct {
		Model string `json:"model"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	watcher, ok := s.watcher(r.PathValue("id"))
	if !ok {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "Open the session first.", nil)
		return
	}
	if err := watcher.SetModel(r.Context(), strings.TrimSpace(body.Model)); err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, watcher.Snapshot())
}

func (s *Server) handleGetMetadata(w http.ResponseWriter, r *http.Request) {
	md, err := s.Store.SessionMetadata(r.Context(), "local", r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read metadata.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, md)
}

func (s *Server) handlePatchMetadata(w http.ResponseWriter, r *http.Request) {
	var patch store.MetadataPatch
	if !s.decode(w, r, &patch) {
		return
	}
	md, err := s.Store.UpdateSessionMetadata(r.Context(), "local", r.PathValue("id"), patch)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save metadata.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, md)
}

/**
 * handleListProjects lists the directories the caller has worked in.
 *
 * Filtered to the caller's own workspace. The table is global — a project is a
 * directory the Manager has seen a session run in, recorded once per path —
 * and returning it whole meant a brand-new developer's folder suggestions
 * included `/home/ubuntu/workspaces/bhargava-<id>/idg-integration-hub`.
 * Confirmed on the deployed server before fixing: a fresh account with no
 * sessions was offered someone else's checkout by its full path.
 *
 * That is a smaller leak than the session privacy boundary — a path, not a
 * transcript — and it is the same kind of mistake: a global table read without
 * asking whose row it is. Filtered by prefix here rather than by adding an
 * owner column, because the workspace already answers the question and a
 * second source of truth for "whose is this" could disagree with the first.
 *
 * A super administrator sees everything, as they do for sessions, so an
 * operator can still find a stranded directory.
 */
func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := s.Store.Projects(r.Context(), "local")
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read projects.", err)
		return
	}

	user := userFrom(r.Context())
	if !store.Can(userRole(user), store.PermViewAllSessions) {
		root, rootErr := workspaceFor(user)
		if rootErr != nil {
			// No workspace, no suggestions. Failing closed: the alternative is
			// to fall back to the whole list, which is the bug.
			s.writeJSON(w, http.StatusOK, map[string]any{"items": []store.Project{}})
			return
		}
		kept := make([]store.Project, 0, len(projects))
		for _, project := range projects {
			if withinRoot(root, project.Path) {
				kept = append(kept, project)
			}
		}
		projects = kept
	}

	s.writeJSON(w, http.StatusOK, map[string]any{"items": projects})
}

// userRole is the caller's role, or empty when unauthenticated.
func userRole(user *store.User) string {
	if user == nil {
		return ""
	}
	return user.Role
}

/**
 * withinRoot reports whether a recorded path lies inside a workspace.
 *
 * Both sides are resolved before comparing, because a plain string prefix is
 * wrong whenever a symlink is involved and that is not a rare case: on macOS
 * /tmp is a link to /private/tmp, so a workspace reported as
 * /tmp/ws/alice held a project recorded as /private/tmp/ws/alice/x and the
 * owner's own directory vanished from her suggestions. Caught by running it,
 * not by reading it.
 *
 * A path that no longer exists still falls back to a cleaned string compare:
 * this filters remembered paths for display, and a directory deleted since it
 * was recorded should be excluded quietly rather than crash the listing.
 *
 * The separator check is what stops `/w/alice-2` matching `/w/alice`.
 */
func withinRoot(root, path string) bool {
	if root == "" || path == "" {
		return false
	}
	root = resolveForCompare(root)
	path = resolveForCompare(path)
	return pathWithin(root, path)
}

// resolveForCompare resolves symlinks where it can and cleans the path where
// it cannot, so a deleted directory still compares sensibly.
func resolveForCompare(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path     string `json:"path"`
		Name     string `json:"name"`
		Favorite bool   `json:"favorite"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	abs, err := filepath.Abs(strings.TrimSpace(body.Path))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That path is not valid.", err)
		return
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeFilesystemError, "That directory does not exist.", err)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = filepath.Base(abs)
	}

	project, err := s.Store.UpsertProject(r.Context(), store.Project{
		ServerID: "local", Name: name, Path: abs, Favorite: body.Favorite,
	})
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save the project.", err)
		return
	}
	s.writeJSON(w, http.StatusCreated, project)
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	// Removes the Manager grouping only. No directory and no jcode session is
	// touched.
	if err := s.Store.DeleteProject(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not remove the project.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"removed": true})
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.Store.Users(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read users.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": users})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if body.Role == "" {
		body.Role = store.RoleOperator
	}
	user, token, err := s.Store.CreateUser(r.Context(), body.Name, body.Role)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Could not create the user.", err)
		return
	}
	// The token is returned once and only its hash is stored.
	s.writeJSON(w, http.StatusCreated, map[string]any{"user": user, "token": token})
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	current := userFrom(r.Context())
	id := r.PathValue("id")
	if current != nil && current.ID == id {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeOperationRejected, "You cannot remove your own account.", nil)
		return
	}
	if err := s.Store.DeleteUser(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrUserNotFound) {
			s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That user does not exist.", nil)
			return
		}
		/*
		 * Refused, and told what to do about it.
		 *
		 * An install with no administrators cannot be repaired from inside the
		 * product, so this is a rejection rather than a warning, and the
		 * message names the fix instead of only the rule.
		 */
		if errors.Is(err, store.ErrLastAdmin) {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeOperationRejected,
				"That is the only administrator. Make another one first, or nobody will be able to manage this Manager.", nil)
			return
		}
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not remove the user.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"removed": true})
}

/*
 * handleSetUserRole changes one account's role.
 *
 * Roles were only settable when an account was created, so the answer to
 * "this person needs to send messages now" was to delete them and make a new
 * account — which loses their sessions — or to edit the database by hand. Both
 * happened.
 */
func (s *Server) handleSetUserRole(w http.ResponseWriter, r *http.Request) {
	current := userFrom(r.Context())
	id := r.PathValue("id")

	var body struct {
		Role string `json:"role"`
	}
	if !s.decode(w, r, &body) {
		return
	}

	/*
	 * You cannot change your own role.
	 *
	 * Demoting yourself is how an administrator locks themselves out, and the
	 * last-admin guard below does not catch it: with two admins, either may
	 * demote themselves and the count stays legal while the person who did it
	 * can no longer undo it. Promoting yourself is the other direction of the
	 * same problem and is refused by the rule below anyway.
	 */
	if current != nil && current.ID == id {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeOperationRejected,
			"You cannot change your own role. Ask another administrator.", nil)
		return
	}

	/*
	 * Nobody may grant a role they do not hold.
	 *
	 * An admin has MANAGE_USERS but not VIEW_ALL_SESSIONS or MANAGE_SERVER.
	 * Without this, making someone else a super administrator and signing in
	 * as them would be a two-step privilege escalation that the permission
	 * table alone does not prevent.
	 */
	if body.Role == store.RoleSuperAdmin && (current == nil || current.Role != store.RoleSuperAdmin) {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied,
			"Only a super administrator can grant that role.", nil)
		return
	}

	if err := s.Store.SetUserRole(r.Context(), id, body.Role); err != nil {
		switch {
		case errors.Is(err, store.ErrUserNotFound):
			s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That user does not exist.", nil)
		case errors.Is(err, store.ErrUnknownRole):
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That is not a role.", nil)
		case errors.Is(err, store.ErrLastAdmin):
			// Named the fix, not only the rule, matching the delete path.
			s.fail(w, r, http.StatusBadRequest, sessions.CodeOperationRejected,
				"That is the only administrator. Promote someone else first, or nobody will be able to manage this Manager.", nil)
		default:
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not change the role.", err)
		}
		return
	}

	// Logged because a privilege change is exactly what an administrator needs
	// to be able to reconstruct afterwards.
	actor := "unknown"
	if current != nil {
		actor = current.ID
	}
	s.Log.Info("changed a user's role", "user", id, "role", body.Role, "by", actor)

	s.writeJSON(w, http.StatusOK, map[string]any{"id": id, "role": body.Role})
}

/**
 * What this server thinks of the asking client's version.
 *
 * The client sends its own version; the server owns the policy. That split is
 * the point: an app old enough to be refused is also old enough to predate
 * whatever rule refuses it, so the rule cannot live in the app.
 */
func (s *Server) handleAppVersion(w http.ResponseWriter, r *http.Request) {
	report := appversion.Evaluate(r.URL.Query().Get("version"), s.AppVersions)
	s.writeJSON(w, http.StatusOK, report)
}

/*
 * Searching a session's files, and reading one back.
 *
 * Both are scoped to the session's working directory by the bridge, which
 * only answers for whatever session the connection last attached. Going
 * through the Watcher is what makes that true here: it already owns an
 * attached connection, so the requirement is met by construction rather than
 * by remembering to attach.
 *
 * jcode only. Claude Code and Codex run as subprocesses with no bridge to
 * ask, and answering with an empty result would claim their working
 * directories contain no matches rather than that nobody looked.
 */

// maxSearchResults caps a single search. Enough to be useful in a list, few
// enough that a common word in a large repository cannot flood the response.
const maxSearchResults = 200

/*
 * maxFileBytes caps a single file read.
 *
 * The viewer renders one <tr> per line, so a large file is not merely a large
 * response: it is tens of thousands of DOM nodes in a side panel. The bridge
 * reports truncation, so a capped read is visibly a partial one rather than a
 * quietly incomplete file.
 */
const maxFileBytes = 512 * 1024

func (s *Server) handleSearchText(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.isClaudeSession(id) || s.isCodexSession(id) {
		s.fail(w, r, http.StatusNotImplemented, sessions.CodeUnsupportedCapability,
			"Searching files is only available for jcode sessions.", nil)
		return
	}

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		// Rejected here rather than forwarded: the bridge answers an empty
		// query with "query must not be empty", which reads like a bug in the
		// Manager rather than an empty search box.
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"Enter something to search for.", nil)
		return
	}

	// The Manager can run without a jcode connection: the desktop app starts
	// before the bridge is reachable, and a Manager with only subprocess
	// runtimes never has one. Without this the handler dereferences a nil
	// service and takes the process down, which the established guard on the
	// queue and insights handlers already avoids.
	if s.Sessions == nil {
		s.fail(w, r, http.StatusServiceUnavailable, sessions.CodeServerConnectionFailed,
			"The jcode server is not currently reachable.", nil)
		return
	}

	limit := maxSearchResults
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed < limit {
			limit = parsed
		}
	}

	watcher, err := s.Sessions.Open(r.Context(), id)
	if err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	// An optional subdirectory. The bridge scopes the walk to it, which is the
	// difference between searching a monorepo and searching the part of it you
	// are actually reading.
	subdir := strings.TrimSpace(r.URL.Query().Get("path"))

	matches, err := watcher.SearchText(r.Context(), query, subdir, limit)
	if err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"matches": matches, "query": query})
}

func (s *Server) handleReadFile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.isClaudeSession(id) || s.isCodexSession(id) {
		s.fail(w, r, http.StatusNotImplemented, sessions.CodeUnsupportedCapability,
			"Reading files is only available for jcode sessions.", nil)
		return
	}

	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if path == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"Which file?", nil)
		return
	}

	// The Manager can run without a jcode connection: the desktop app starts
	// before the bridge is reachable, and a Manager with only subprocess
	// runtimes never has one. Without this the handler dereferences a nil
	// service and takes the process down, which the established guard on the
	// queue and insights handlers already avoids.
	if s.Sessions == nil {
		s.fail(w, r, http.StatusServiceUnavailable, sessions.CodeServerConnectionFailed,
			"The jcode server is not currently reachable.", nil)
		return
	}

	watcher, err := s.Sessions.Open(r.Context(), id)
	if err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	// Traversal is refused by the bridge ("path may not contain `..`"), so it
	// is not re-checked here: one rule in one place cannot disagree with
	// itself, and the bridge's is the one that actually guards the read.
	file, err := watcher.ReadFile(r.Context(), path, maxFileBytes)
	if err != nil {
		/*
		 * A file that is not there is 404, not 400.
		 *
		 * The generic mapper cannot tell the two apart: the bridge reports
		 * both a missing file and a rejected path as invalid input, so asking
		 * for a file that does not exist answered "jcode rejected the request
		 * as invalid", which blames the caller for a perfectly well-formed
		 * request and gives a UI no way to say "no such file".
		 *
		 * Matched on the bridge's own message, which is the OS one:
		 * "No such file or directory (os error 2)".
		 */
		if strings.Contains(err.Error(), "No such file or directory") {
			// FILESYSTEM_ERROR, not SESSION_NOT_FOUND: the session is fine, and
			// a client told its session had vanished would navigate away from
			// a perfectly healthy one.
			s.fail(w, r, http.StatusNotFound, sessions.CodeFilesystemError,
				"That file is not in this session's working directory.", err)
			return
		}
		s.failFromHarness(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, file)
}
