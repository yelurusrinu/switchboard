package api

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/costs"
	"github.com/bhargava/equal-work-manager/backend/internal/insights"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

// Side panel data: the facts about a session that sit beside the transcript.
//
// These are separate endpoints rather than fields on the session summary
// because they have different costs and different lifetimes. Usage limits are
// account-wide and rate limited by the provider; todos and memories are files
// that change independently of any harness event. Folding them into the list
// response would make every session row pay for all of it.

// sessionContext reports occupancy, not cost.
//
// UsedTokens is everything the model read on its most recent turn, including the
// part served from cache, because that is what occupies the context regardless
// of how it was delivered. Output is reported separately: it is what the model
// wrote, and counting it as occupancy would double-count once it becomes input
// on the following turn.
//
// WindowTokens is a measured lower bound taken from this session's own peak,
// never a published figure. See internal/insights/context.go for why a model
// name cannot supply one.
type sessionContext struct {
	Model    string `json:"model,omitempty"`
	Provider string `json:"provider,omitempty"`

	UsedTokens       int64 `json:"usedTokens"`
	InputTokens      int64 `json:"inputTokens"`
	OutputTokens     int64 `json:"outputTokens"`
	CacheReadTokens  int64 `json:"cacheReadTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`

	// TotalOutputTokens is everything written across the session, which is a
	// different question from how full the context is.
	TotalOutputTokens int64 `json:"totalOutputTokens"`
	Turns             int   `json:"turns"`

	// WindowTokens is zero when nothing is known, in which case the UI shows
	// counts without a percentage.
	WindowTokens int64  `json:"windowTokens"`
	WindowSource string `json:"windowSource,omitempty"`

	// Live is true when these counts came from the event stream of an open
	// session, and false when they were read from jcode's session file. The UI
	// labels the difference rather than presenting a file as live.
	Live bool `json:"live"`
}

// sessionInsights is the whole per-session panel payload.
type sessionInsights struct {
	Todos  *insights.TodoList   `json:"todos"`
	Memory *insights.MemoryList `json:"memory"`
	// The agent's own side-panel pages: long-lived notes it keeps beside the
	// conversation, a pending tracker being the motivating case. Durable state
	// like todos and memory, so it belongs in the same payload rather than on a
	// route of its own that the panel would have to fetch separately.
	SidePanel *insights.SidePanel `json:"sidePanel,omitempty"`
	Context   *sessionContext     `json:"context,omitempty"`
}

// handleSessionInsights returns the per-session panel data: the agent's todo
// list, the memories stored for the session's project, and the context window
// against which its token counts can be read.
//
// Every part is optional. A session with no todo file, no project memories, and
// no open watcher returns empty sections rather than an error, because the panel
// is an aid beside the transcript and must never be the reason a session cannot
// be viewed.
func (s *Server) handleSessionInsights(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	root := s.insightsRoot()

	out := sessionInsights{}

	todos, err := root.Todos(id)
	if err != nil {
		// A malformed todo file must not deny the rest of the panel.
		s.Log.Debug("could not read todos", "session", id, "error", err)
		todos = &insights.TodoList{Items: []insights.Todo{}}
	}
	out.Todos = todos

	panel, err := root.SidePanel(id)
	if err != nil {
		// An unreadable page must not deny the rest of the panel, the same as a
		// malformed todo file.
		s.Log.Debug("could not read side panel pages", "session", id, "error", err)
		panel = &insights.SidePanel{Pages: []insights.SidePanelPage{}}
	}
	out.SidePanel = panel

	limit := 50
	if v := r.URL.Query().Get("memoryLimit"); v != "" {
		if n, convErr := strconv.Atoi(v); convErr == nil && n > 0 && n <= 500 {
			limit = n
		}
	}

	// The working directory decides which project's memories apply. Resolving it
	// must not fail the request: an unopened session still has todos to show.
	dir, err := s.resolveWorkingDir(r.Context(), id)
	if err != nil {
		s.Log.Debug("could not resolve working dir for insights", "session", id, "error", err)
	}
	hints, err := s.memoryHints(r.Context(), id)
	if err != nil {
		s.Log.Debug("could not resolve memory hints", "session", id, "error", err)
	}
	memory, err := root.MemoriesWithHints(dir, hints, limit)
	if err != nil {
		s.Log.Debug("could not read memories", "session", id, "error", err)
		memory = &insights.MemoryList{Items: []insights.Memory{}, ByCategory: map[string]int{}}
	}
	out.Memory = memory

	// Token counts.
	//
	// The harness emits token_usage only while a turn runs, so a watcher knows
	// nothing about a session that finished before the Manager attached. Reading
	// jcode's session file first is what makes the context size real for an
	// already-finished session, which is most of them.
	if recorded, usageErr := root.Usage(id); usageErr != nil {
		s.Log.Debug("could not read token usage", "session", id, "error", usageErr)
	} else if recorded != nil {
		out.Context = &sessionContext{
			Model:             recorded.Model,
			UsedTokens:        recorded.ContextTokens,
			InputTokens:       recorded.InputTokens,
			OutputTokens:      recorded.OutputTokens,
			CacheReadTokens:   recorded.CacheReadTokens,
			CacheWriteTokens:  recorded.CacheWriteTokens,
			TotalOutputTokens: recorded.TotalOutputTokens,
			Turns:             recorded.Turns,
			// The only honest scale available: how much context this session has
			// actually held. Never a published per-model figure.
			WindowTokens: recorded.PeakContextTokens,
			WindowSource: "observed",
		}
	}

	// A watched session's events are more current than the file, which jcode
	// writes at its own pace. They are used only when they actually report more
	// context, so a mid-turn event cannot make a long session look empty.
	if s.Sessions != nil {
		if watcher, ok := s.watcher(id); ok {
			snap := watcher.Snapshot()
			live := snap.Usage.Input + snap.Usage.CacheReadInput
			if out.Context == nil {
				out.Context = &sessionContext{}
			}
			if snap.Model != "" {
				out.Context.Model = snap.Model
			}
			out.Context.Provider = snap.Provider
			if live > out.Context.UsedTokens {
				out.Context.UsedTokens = live
				out.Context.InputTokens = snap.Usage.Input
				out.Context.OutputTokens = snap.Usage.Output
				out.Context.CacheReadTokens = snap.Usage.CacheReadInput
				out.Context.Live = true
				if live > out.Context.WindowTokens {
					out.Context.WindowTokens = live
					out.Context.WindowSource = "observed"
				}
			}
			if out.Context.UsedTokens == 0 {
				// Nothing known from either source: report no context rather than
				// a row of zeros that reads as a measurement.
				out.Context = nil
			}
		}
	}

	/**
	 * The published window, when the price table knows the model (S3).
	 *
	 * A hand-kept table here once claimed 200K for models that were running
	 * at 800K (see insights/context.go). LiteLLM's table, which ccusage keeps
	 * current, lists 1M for them, and none of the 264 sessions on the machine
	 * this was built on had ever exceeded it. It is still only trusted as far
	 * as the evidence goes: a session that has held more than the table says
	 * keeps its observed peak as the window.
	 */
	if out.Context != nil {
		applyPublishedWindow(out.Context, costs.Prices())
	}

	s.writeJSON(w, http.StatusOK, out)
}

// handleUsage returns provider usage limits. These belong to the account rather
// than to any session, so the endpoint is not session scoped.
func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	fetcher := s.usageFetcher()
	report, err := fetcher.Get(r.Context())
	if err != nil {
		// Not being able to reach a provider's usage API is a normal condition,
		// not a Manager failure. Report it as an explicitly empty panel so the UI
		// says "unavailable" instead of implying a zero allowance.
		s.Log.Debug("usage lookup failed", "error", err)
		s.writeJSON(w, http.StatusOK, map[string]any{
			"providers": []insights.ProviderUsage{},
			"error":     "Usage limits are not available right now.",
		})
		return
	}
	s.writeJSON(w, http.StatusOK, report)
}

/*
 * resolveWorkingDir finds where a session runs, whichever runtime owns it.
 *
 * It asked jcode and nobody else, so for a Claude Code or Codex session it
 * returned nothing: jcode has never heard of those ids. Everything keyed on
 * the directory then reported an empty answer that looked like a fact --
 * "not a git repository" for a session running in this very checkout, and no
 * project memories at all. Two runtimes silently lost two panels.
 *
 * The subprocess runtimes are asked first because they know their own
 * directory outright, having been told it at creation, where jcode's answer
 * costs a round trip to the harness.
 *
 * An absent directory is still not an error: a session whose runtime cannot
 * say where it runs simply has no memories and no repository, and the panel
 * beside a transcript must never be the reason a session cannot be read.
 */
func (s *Server) resolveWorkingDir(ctx context.Context, id string) (string, error) {
	if s.WorkingDirFor != nil {
		return s.WorkingDirFor(ctx, id)
	}
	if session, ok := s.claude().Get(id); ok {
		return session.WorkingDir, nil
	}
	if session, ok := s.codex().Get(id); ok {
		return session.WorkingDir, nil
	}
	if s.Sessions == nil {
		return "", nil
	}
	return s.Sessions.WorkingDir(ctx, id)
}

func (s *Server) memoryHints(ctx context.Context, id string) ([]string, error) {
	if s.Store == nil {
		return nil, nil
	}
	return s.Store.GroupNamesForSession(ctx, "local", id)
}

/**
 * handleSessionSkills lists the skills a session can be asked to run.
 *
 * Per session rather than global, because a project can carry its own skills in
 * `.claude/skills`, and which ones apply depends on where the session is
 * working. The list is cheap to compute and changes when files change, so it is
 * read on request rather than cached.
 *
 * Never fails. No skills is an empty list: the composer's picker simply says
 * there are none, which is true and actionable, whereas an error would suggest
 * the session itself is broken.
 */
func (s *Server) handleSessionSkills(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	dir, err := s.resolveWorkingDir(r.Context(), id)
	if err != nil {
		// Only project skills are lost by this, so it is a debug note rather
		// than a refusal.
		s.Log.Debug("could not resolve working dir for skills", "session", id, "error", err)
	}

	items := s.insightsRoot().Skills(dir)
	if items == nil {
		items = []insights.Skill{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

/**
 * handleSkills lists skills available to every session: user-level and plugin
 * skills, with no project in scope. For the Library area, which is not about
 * one session. Project skills appear per session through the route above.
 */
func (s *Server) handleSkills(w http.ResponseWriter, r *http.Request) {
	items := s.insightsRoot().Skills("")
	if items == nil {
		items = []insights.Skill{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

/**
 * handleSkillFile returns one SKILL.md, for reading in the Library.
 *
 * Only a path that discovery itself returned is served. The request names a
 * file, and a handler that read whatever path it was given would be a file
 * reader for the whole disk; matching against the discovered list means the
 * only readable files are the ones already shown by name.
 */
func (s *Server) handleSkillFile(w http.ResponseWriter, r *http.Request) {
	want := r.URL.Query().Get("path")
	for _, skill := range s.insightsRoot().Skills("") {
		if skill.Path != want {
			continue
		}
		data, err := os.ReadFile(skill.Path)
		if err != nil {
			s.fail(w, r, http.StatusNotFound, sessions.CodeFilesystemError, "That skill could not be read.", err)
			return
		}
		const max = 256 * 1024
		if len(data) > max {
			data = data[:max]
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"path": skill.Path, "content": string(data)})
		return
	}
	s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such skill.", nil)
}

/**
 * handleSessionInstructions lists the AGENTS.md / CLAUDE.md files a session
 * works under, with their contents, for the side panel.
 *
 * Never fails, like skills: an unresolved session still gets the user-wide
 * files, and a missing file is simply absent from the list.
 */
func (s *Server) handleSessionInstructions(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	dir, err := s.resolveWorkingDir(r.Context(), id)
	if err != nil {
		s.Log.Debug("could not resolve working dir for instructions", "session", id, "error", err)
	}
	items := s.insightsRoot().Instructions(dir)
	if items == nil {
		items = []insights.Instruction{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

/**
 * handleSessionFiles lists project files for the composer's `@` mentions.
 *
 * Per session, because which files exist depends on where the session is
 * working. Never fails: an unopened session, a missing directory, or an
 * unreadable folder all mean an empty list, which the picker states plainly
 * rather than presenting as a broken session.
 */
func (s *Server) handleSessionFiles(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	dir, err := s.resolveWorkingDir(r.Context(), id)
	if err != nil {
		s.Log.Debug("could not resolve working dir for files", "session", id, "error", err)
	}

	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, convErr := strconv.Atoi(v); convErr == nil && n > 0 && n <= 200 {
			limit = n
		}
	}

	items := s.insightsRoot().Files(dir, r.URL.Query().Get("q"), limit)
	if items == nil {
		items = []insights.ProjectFile{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) insightsRoot() insights.Root {
	if s.InsightsRoot != nil {
		return *s.InsightsRoot
	}
	return insights.DefaultRoot()
}

func (s *Server) usageFetcher() *insights.UsageFetcher {
	if s.Usage != nil {
		return s.Usage
	}
	return defaultUsageFetcher
}

// defaultUsageFetcher is process-wide so the provider rate limit is respected
// across requests rather than per handler call.
var defaultUsageFetcher = insights.NewUsageFetcher("")

// applyPublishedWindow uses the model's published window when the table knows
// it and the session has never held more than it; otherwise the observed peak
// stands (see the note in handleInsights).
func applyPublishedWindow(ctx *sessionContext, table map[string]costs.Price) {
	if ctx.Model == "" {
		return
	}
	price, ok := costs.Lookup(table, strings.TrimSuffix(ctx.Model, "[1m]"), ctx.Provider)
	if !ok || price.MaxInput <= 0 || price.MaxInput < ctx.WindowTokens {
		return
	}
	ctx.WindowTokens = price.MaxInput
	ctx.WindowSource = "published"
}
