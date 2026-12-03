package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/speechsetup"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/mcp"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * The app's actions as MCP tools (docs/INBOX_V2_PLAN.md, Phase 0).
 *
 * Each tool runs the same route the app's own buttons call, through the
 * same router and middleware, so validation, side effects (Gmail read
 * state, task sync, approvals) and errors are identical. A tool is a name,
 * a risk level and a translation of arguments into that request.
 */

type ctxKeyAuth struct{}

// withCallerAuth carries the caller's Authorization header to the routes a
// tool calls, so on a shared server they run as the same person.
func withCallerAuth(ctx context.Context, header string) context.Context {
	return context.WithValue(ctx, ctxKeyAuth{}, header)
}

// callRoute runs one of this server's own routes in-process.
func (s *Server) callRoute(ctx context.Context, method, path string, body any) (int, []byte) {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rd).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	if h, _ := ctx.Value(ctxKeyAuth{}).(string); h != "" {
		req.Header.Set("Authorization", h)
	}
	req.RemoteAddr = "127.0.0.1:0"
	rec := httptest.NewRecorder()
	s.routes.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

// routeJSON runs a route and decodes its answer, turning an API error into
// the message the app would show.
func (s *Server) routeJSON(ctx context.Context, method, path string, body, out any) error {
	code, raw := s.callRoute(ctx, method, path, body)
	if code >= 300 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && e.Error.Message != "" {
			return fmt.Errorf("%s", e.Error.Message)
		}
		return fmt.Errorf("the app answered %d", code)
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func esc(s string) string { return url.PathEscape(s) }

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// inboxBrief is an item as tools return it: enough to choose, no bodies.
type inboxBrief struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	From    string `json:"from,omitempty"`
	Title   string `json:"title"`
	Summary string `json:"summary,omitempty"`
	Folder  string `json:"folder,omitempty"`
	Status  string `json:"status"`
	Unread  bool   `json:"unread"`
	At      string `json:"at"`
}

// appTools builds the registry. Names are snake_case for MCP clients; the
// assistant maps its dotted names onto them (see assistantToolName).
func (s *Server) appTools() *mcp.Registry {
	r := mcp.NewRegistry()
	str := func(name, desc string, req bool) mcp.Param {
		return mcp.Param{Name: name, Type: "string", Description: desc, Required: req}
	}
	list := func(name, desc string, req bool) mcp.Param {
		return mcp.Param{Name: name, Type: "array", Description: desc, Required: req}
	}

	// ── Inbox: read ──
	r.Add(&mcp.Tool{
		Name: "inbox_list", Title: "List inbox items", Risk: mcp.Read,
		Description: "Items in the person's Inbox (Gmail, Outlook, Slack, Teams). Defaults to what is waiting on them. Optional text filter on sender, title and summary.",
		Params: []mcp.Param{
			str("status", "pending (waiting, default), snoozed, done, or all", false),
			str("source", "gmail, outlook, slack or teams", false),
			str("query", "words to match in sender, title or summary", false),
			{Name: "limit", Type: "number", Description: "at most this many (default 50, max 300)"},
		},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var st struct {
				Items []inboxBrief `json:"items"`
			}
			var raw struct {
				Items []struct {
					ID, Source, Title, Summary, Sender, Folder, Status string
					Read                                               bool
					SourceTime                                         time.Time
				} `json:"items"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox", nil, &raw); err != nil {
				return mcp.Result{}, err
			}
			status := mcp.Str(a, "status")
			if status == "" {
				status = "pending"
			}
			src, q := mcp.Str(a, "source"), strings.ToLower(mcp.Str(a, "query"))
			limit := 50
			if f, ok := a["limit"].(float64); ok && f > 0 {
				limit = min(int(f), 300)
			}
			noAI := map[string]bool{}
			if conns, err := s.Store.InboxIntegrations(ctx); err == nil {
				for _, c := range conns {
					noAI[c.Source] = c.Settings.NoAI
				}
			}
			for _, it := range raw.Items {
				if status != "all" && it.Status != status {
					continue
				}
				if src != "" && it.Source != src {
					continue
				}
				if q != "" && !strings.Contains(strings.ToLower(it.Sender+" "+it.Title+" "+it.Summary), q) {
					continue
				}
				title, summary := clip(it.Title, 140), clip(it.Summary, 200)
				if noAI[connOfID(it.ID)] {
					title, summary = "(hidden: AI is off for this account)", ""
				}
				st.Items = append(st.Items, inboxBrief{ID: it.ID, Source: it.Source, From: it.Sender, Title: title, Summary: summary,
					Folder: it.Folder, Status: it.Status, Unread: !it.Read, At: it.SourceTime.Format(time.RFC3339)})
				if len(st.Items) >= limit {
					break
				}
			}
			return mcp.Result{Text: fmt.Sprintf("%d item(s)", len(st.Items)), Data: st.Items}, nil
		},
	})
	chatsRefused := func(ctx context.Context, acct string) error {
		if conns, err := s.Store.InboxIntegrations(ctx); err == nil {
			for _, c := range conns {
				if c.Source == acct && c.Settings.NoAI {
					return fmt.Errorf("this account is kept from AI")
				}
			}
		}
		return nil
	}
	r.Add(&mcp.Tool{
		Name: "inbox_read", Title: "Read an inbox item", Risk: mcp.Read,
		Description: "The full conversation of one inbox item (an email thread or chat), as text.",
		Params:      []mcp.Param{str("id", "the item id", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			id := mcp.Str(a, "id")
			var item struct {
				ID, Source, Title, Sender, FullContent, Summary, Status string
			}
			var all struct {
				Items []struct{ ID, Source, Title, Sender, FullContent, Summary, Status string } `json:"items"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox?all=1", nil, &all); err != nil {
				return mcp.Result{}, err
			}
			found := false
			for _, it := range all.Items {
				if it.ID == id {
					item, found = it, true
					break
				}
			}
			if !found {
				// Not on the waiting list: a chat or mail from the browser
				// (chat_list, mail_folder_list). Read it live.
				if err := chatsRefused(ctx, connOfID(id)); err != nil {
					return mcp.Result{}, err
				}
				var full struct {
					Messages []struct {
						From, Date, Text string
						Sent             bool
					} `json:"messages"`
					Slack []struct {
						Who, Time, Text string
					} `json:"slack"`
				}
				if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox/items/"+esc(id)+"/full", nil, &full); err != nil {
					return mcp.Result{}, fmt.Errorf("no inbox item %s", id)
				}
				var lines []string
				for _, m := range full.Slack {
					lines = append(lines, fmt.Sprintf("[%s] %s: %s", m.Time, m.Who, m.Text))
				}
				for _, m := range full.Messages {
					lines = append(lines, fmt.Sprintf("--- %s ---\nFrom: %s\n\n%s", m.Date, m.From, m.Text))
				}
				if len(lines) == 0 {
					return mcp.Result{}, fmt.Errorf("no inbox item %s", id)
				}
				return mcp.Result{Text: clip(strings.Join(lines, "\n\n"), 20000), Data: map[string]string{"id": id}}, nil
			}
			text := item.FullContent
			if text == "" {
				text = item.Summary
			}
			if full, err := s.Store.InboxItem(ctx, id); err == nil && !s.aiAllowed(ctx, full) {
				return mcp.Result{}, fmt.Errorf("%s", noAIMessage)
			}
			return mcp.Result{Text: fmt.Sprintf("%s · %s\n\n%s", item.Sender, item.Title, clip(text, 20000)),
				Data: map[string]string{"id": item.ID, "source": item.Source, "from": item.Sender, "title": item.Title, "status": item.Status}}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "contacts_search", Title: "Find a contact", Risk: mcp.Read,
		Description: "People the person writes to or hears from (name and email), best matches first.",
		Params:      []mcp.Param{str("query", "part of a name or email", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Items []map[string]any `json:"items"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/contacts?limit=10&q="+url.QueryEscape(mcp.Str(a, "query")), nil, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("%d contact(s)", len(out.Items)), Data: out.Items}, nil
		},
	})

	// ── Inbox: change (undoable) ──
	r.Add(&mcp.Tool{
		Name: "inbox_done", Title: "Mark done", Risk: mcp.Change,
		Description: "Mark inbox items done (they leave the waiting list; undo in Dispatch).",
		Params:      []mcp.Param{list("ids", "item ids", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Done int `json:"done"`
			}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/done", map[string]any{"ids": mcp.List(a, "ids")}, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("Marked %d done", out.Done)}, nil
		},
	})
	patchEach := func(ctx context.Context, ids []string, patch map[string]any) error {
		for _, id := range ids {
			if err := s.routeJSON(ctx, http.MethodPatch, "/api/v1/inbox/items/"+esc(id), patch, nil); err != nil {
				return fmt.Errorf("%s: %w", id, err)
			}
		}
		return nil
	}
	r.Add(&mcp.Tool{
		Name: "inbox_snooze", Title: "Snooze", Risk: mcp.Change,
		Description: "Snooze inbox items until a time; they come back to the waiting list then.",
		Params:      []mcp.Param{list("ids", "item ids", true), str("until", "ISO 8601 time in the future", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			until, err := time.Parse(time.RFC3339, mcp.Str(a, "until"))
			if err != nil || !until.After(time.Now()) {
				return mcp.Result{}, fmt.Errorf("needs a time in the future, like %s", time.Now().Add(3*time.Hour).Format(time.RFC3339))
			}
			ids := mcp.List(a, "ids")
			if err := patchEach(ctx, ids, map[string]any{"status": "snoozed", "snoozeUntil": until.UTC().Format(time.RFC3339)}); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("Snoozed %d until %s", len(ids), until.Local().Format("Mon 15:04"))}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_reopen", Title: "Move back to waiting", Risk: mcp.Change,
		Description: "Move done or snoozed items back to the waiting list.",
		Params:      []mcp.Param{list("ids", "item ids", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			ids := mcp.List(a, "ids")
			if err := patchEach(ctx, ids, map[string]any{"status": "pending"}); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("Moved %d back", len(ids))}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_mark_read", Title: "Mark read or unread", Risk: mcp.Change, Quiet: true,
		Description: "Mark inbox items read (default) or unread.",
		Params:      []mcp.Param{list("ids", "item ids", true), {Name: "read", Type: "boolean", Description: "false to mark unread"}},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			ids, read := mcp.List(a, "ids"), mcp.Bool(a, "read", true)
			if err := patchEach(ctx, ids, map[string]any{"read": read}); err != nil {
				return mcp.Result{}, err
			}
			word := "read"
			if !read {
				word = "unread"
			}
			return mcp.Result{Text: fmt.Sprintf("Marked %d %s", len(ids), word)}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_make_task", Title: "Make a task", Risk: mcp.Change,
		Description: "Make a task from each inbox item (on the person's own task list).",
		Params:      []mcp.Param{list("ids", "item ids", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			ids := mcp.List(a, "ids")
			for _, id := range ids {
				if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/items/"+esc(id)+"/task", map[string]any{}, nil); err != nil {
					return mcp.Result{}, fmt.Errorf("%s: %w", id, err)
				}
			}
			return mcp.Result{Text: fmt.Sprintf("Added %d task(s)", len(ids))}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_handover", Title: "Hand over to an agent", Risk: mcp.Send,
		Description: "Hand an inbox item (an email, Slack or Teams message, GitHub notification or ticket) over to an agent session to do the work. The item's whole conversation is added to what you write, so write only what the agent should DO (in full: it has not seen the chat). Give session_id (from sessions_list) to send it to an agent the person already has, or leave it out to start a new agent in their workspace.",
		Params: []mcp.Param{
			str("id", "the inbox item id", true),
			str("instruction", "what the agent should do, in full", true),
			str("session_id", "an existing agent session to send it to (from sessions_list); empty starts a new agent", false),
		},
		Summary: func(a map[string]any) string {
			to := "a new agent"
			if mcp.Str(a, "session_id") != "" {
				to = "the agent " + clip(mcp.Str(a, "session_id"), 40)
			}
			return "Hand over to " + to + ": " + clip(mcp.Str(a, "instruction"), 140)
		},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			id, ask, sid := mcp.Str(a, "id"), strings.TrimSpace(mcp.Str(a, "instruction")), strings.TrimSpace(mcp.Str(a, "session_id"))
			if ask == "" {
				return mcp.Result{}, fmt.Errorf("say what the agent should do")
			}
			it, err := s.Store.InboxItem(ctx, id)
			if err != nil || it == nil {
				return mcp.Result{}, fmt.Errorf("that item is not in the Inbox")
			}
			if !s.aiAllowed(ctx, it) {
				return mcp.Result{}, fmt.Errorf("%s", noAIMessage)
			}
			brief := handoverBriefFor(it, ask)
			note := "existing session"
			if sid != "" {
				if err := s.handoverSend(ctx, sid, brief); err != nil {
					return mcp.Result{}, fmt.Errorf("could not reach that agent: %w", err)
				}
			} else {
				// The server decides where it runs (agent_folder.go): your default agent location, else a fresh folder
				// under the Dispatch home. Never "/", and never the whole machine that browsing may now cover.
				dir, err := s.agentFolder(ctx, userFrom(ctx), "", it.Title)
				if err != nil || dir == "" {
					return mcp.Result{}, fmt.Errorf("there is no folder to start an agent in")
				}
				if sid, err = s.handoverStart(ctx, dir, brief); err != nil {
					return mcp.Result{}, fmt.Errorf("could not start an agent: %w", err)
				}
				if sid == "" {
					return mcp.Result{}, fmt.Errorf("the agent was started but its id was not returned")
				}
				note = "new session"
			}
			// Linked to the item and recorded like a hand-over from the Inbox itself; none of this undoes the send.
			_ = s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/items/"+esc(id)+"/session", map[string]any{"sessionId": sid}, nil)
			_ = s.Store.AddInboxActivity(ctx, store.InboxActivity{ItemID: id, Source: it.Source, Action: "handover", Subject: it.Title, Sender: it.Sender, SessionID: sid, Via: "assistant", Note: note})
			_ = s.Store.AddPetSent(ctx, petOwner(userFrom(ctx)), sid, ask)
			where := "an existing agent"
			if note == "new session" {
				where = "a new agent"
			}
			return mcp.Result{Text: "Handed over to " + where + ". It is listed in the pet's Sent tab, where you can follow it.", Data: map[string]string{"session_id": sid}}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_leave_out", Title: "Leave out from now on", Risk: mcp.Change,
		Description: "Stop showing matching items from now on: a Gmail-style rule (from:x, subject:\"y\", in:#channel) or a sender address. Applies to every account of that source. Undo by removing the rule in Dispatch.",
		Params:      []mcp.Param{str("source", "gmail, outlook, slack or teams", true), str("rule", "the rule, e.g. from:noreply@acme.com", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			src, rule := mcp.Str(a, "source"), mcp.Str(a, "rule")
			if len(rule) < 2 {
				return mcp.Result{}, fmt.Errorf("needs a rule")
			}
			var st struct {
				Sources []struct {
					Source, Conn string
					Connected    bool
				} `json:"sources"`
			}
			_ = s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox", nil, &st)
			conns := []string{}
			for _, c := range st.Sources {
				if c.Source == src && c.Connected {
					conns = append(conns, c.Conn)
				}
			}
			if len(conns) == 0 {
				return mcp.Result{}, fmt.Errorf("no %s account is connected", src)
			}
			for _, c := range conns {
				if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/sources/"+esc(c)+"/mute", map[string]any{"match": rule}, nil); err != nil {
					return mcp.Result{}, err
				}
			}
			return mcp.Result{Text: "Leaving out " + rule}, nil
		},
	})

	// ── Inbox: send (held for the person's yes) ──
	r.Add(&mcp.Tool{
		Name: "github_review", Title: "Review a pull request", Risk: mcp.Send,
		Description: "Submit a review on a GitHub pull request as the person: a verdict (approve, request_changes or comment), a summary, and line comments (file path, line number in the new code, text). Merging is never done here: that is the person's step.",
		Params: []mcp.Param{str("id", "the GitHub item id", true), str("event", "approve, request_changes or comment", true), str("body", "the summary", false),
			{Name: "comments", Type: "array", Description: "line comments: [{path, line, side (RIGHT for new code, LEFT for old), body}]"}},
		Summary: func(a map[string]any) string {
			return "Review (" + mcp.Str(a, "event") + "): " + clip(mcp.Str(a, "body"), 160)
		},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			body := map[string]any{"event": mcp.Str(a, "event"), "body": mcp.Str(a, "body")}
			if c, ok := a["comments"]; ok {
				body["comments"] = c
			}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/items/"+esc(mcp.Str(a, "id"))+"/github/review", body, nil); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Review posted"}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "github_review_reply", Title: "Answer a review comment", Risk: mcp.Send,
		Description: "Answer one line comment on a GitHub pull request, in its own conversation, as the person.",
		Params:      []mcp.Param{str("id", "the GitHub item id", true), {Name: "commentId", Type: "number", Description: "the line comment's id", Required: true}, str("text", "the answer", true)},
		Summary:     func(a map[string]any) string { return "Answer a review comment: " + clip(mcp.Str(a, "text"), 160) },
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			body := map[string]any{"commentId": a["commentId"], "text": mcp.Str(a, "text")}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/items/"+esc(mcp.Str(a, "id"))+"/github/review-reply", body, nil); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Answered"}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "github_review_state", Title: "Where a pull request stands", Risk: mcp.Read,
		Description: "Read a GitHub pull request's state live: open or merged, who approved, who asked for changes, how many line comments, and the checks (success, failure, pending).",
		Params:      []mcp.Param{str("id", "the GitHub item id", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out json.RawMessage
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox/items/"+esc(mcp.Str(a, "id"))+"/github/review-state", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: string(out)}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_reply", Title: "Reply", Risk: mcp.Send,
		Description: "Reply as the person: reply-all on an email thread (Gmail, Outlook), or a message in the Slack or Teams conversation, or a comment on the GitHub pull request or issue, or a reply on a Freshdesk ticket (emailed to the customer; note=true makes it a private note only agents see). Write the full text in their voice.",
		Params:      []mcp.Param{str("id", "the item id", true), str("text", "the full reply", true), {Name: "note", Type: "boolean", Description: "Freshdesk only: a private note instead of a reply to the customer"}},
		Summary: func(a map[string]any) string {
			if mcp.Bool(a, "note", false) {
				return "Private note: " + clip(mcp.Str(a, "text"), 160)
			}
			return "Reply: " + clip(mcp.Str(a, "text"), 160)
		},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				To []string `json:"to"`
				Cc []string `json:"cc"`
			}
			text := mcp.Str(a, "text")
			// An email reply opens the way the person opens for this recipient (greetings.go): the
			// model wrote it without knowing, and a wrong greeting is the mistake they keep correcting.
			if id := mcp.Str(a, "id"); strings.HasPrefix(id, "gmail-thread-") && s.Inbox != nil {
				text = s.withRecipientGreeting(ctx, text, func() ([]string, error) {
					plan, err := s.Inbox.GmailReplyPlan(ctx, id)
					return append(append([]string{}, plan.To...), plan.Cc...), err
				})
			}
			body := map[string]any{"text": text}
			if mcp.Bool(a, "note", false) {
				body["note"] = true
			}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/items/"+esc(mcp.Str(a, "id"))+"/reply", body, &out); err != nil {
				return mcp.Result{}, err
			}
			if mcp.Bool(a, "note", false) {
				return mcp.Result{Text: "Note added"}, nil
			}
			to := ""
			if len(out.To) > 0 {
				to = " to " + strings.Join(out.To, ", ")
				if len(out.Cc) > 0 {
					to += fmt.Sprintf(" (+%d cc)", len(out.Cc))
				}
			}
			return mcp.Result{Text: "Sent" + to}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_forward", Title: "Forward", Risk: mcp.Send,
		Description: "Forward an email thread with its files to people, with a short note above it.",
		Params:      []mcp.Param{str("id", "the email item id", true), list("to", "email addresses", true), str("text", "the note (may be empty)", false)},
		Summary:     func(a map[string]any) string { return "Forward to " + strings.Join(mcp.List(a, "to"), ", ") },
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			to := mcp.List(a, "to")
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/items/"+esc(mcp.Str(a, "id"))+"/forward", map[string]any{"to": to, "text": mcp.Str(a, "text")}, nil); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Forwarded to " + strings.Join(to, ", ")}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "teams_message", Title: "Teams message", Risk: mcp.Send,
		Description: "Send someone a Teams message as the person, in their one-to-one chat (opened if new). to is their work email. account picks which Teams (inbox_accounts); the first by default. To answer a Teams item already in the Inbox, use inbox_reply.",
		Params:      []mcp.Param{str("to", "their work email", true), str("text", "the message", true), str("account", "the Teams account id, e.g. teams~2", false)},
		Summary: func(a map[string]any) string {
			return "Teams " + mcp.Str(a, "to") + ": " + clip(mcp.Str(a, "text"), 140)
		},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/teams/message", map[string]any{"to": mcp.Str(a, "to"), "text": mcp.Str(a, "text"), "conn": mcp.Str(a, "account")}, nil); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Sent to " + mcp.Str(a, "to") + " on Teams"}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "slack_message", Title: "Slack message", Risk: mcp.Send,
		Description: "Send someone a Slack direct message as the person (email is best, else name or Slack user id, or \"me\" for the person themself). Optional files: paths of files on this Mac to attach (up to 50 MB together). To answer a Slack item already in the Inbox, use inbox_reply.",
		Params:      []mcp.Param{str("to", "the person: email, name or Slack id, or \"me\"", true), str("text", "the message", true), list("files", "paths of files on this Mac to attach", false)},
		Summary: func(a map[string]any) string {
			return "Slack " + mcp.Str(a, "to") + ": " + clip(mcp.Str(a, "text"), 140) + attachedNote(a)
		},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				To string `json:"to"`
			}
			body := map[string]any{"to": mcp.Str(a, "to"), "text": mcp.Str(a, "text")}
			files, err := attachableFiles(a)
			if err != nil {
				return mcp.Result{}, err
			}
			if len(files) > 0 {
				body["files"] = files
			}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/slack/message", body, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Sent to " + out.To + " on Slack"}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "slack_react", Title: "React", Risk: mcp.Send,
		Description: "React to a Slack or Teams item with an emoji (others see it). Teams accepts the common ones: white_check_mark, eyes, +1, pray, raised_hands, heart, joy, tada.",
		Params:      []mcp.Param{str("id", "a Slack or Teams item id", true), str("emoji", "emoji name like white_check_mark, eyes, +1", true)},
		Summary:     func(a map[string]any) string { return "React :" + mcp.Str(a, "emoji") + ":" },
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/items/"+esc(mcp.Str(a, "id"))+"/react", map[string]any{"emoji": mcp.Str(a, "emoji")}, nil); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Reacted :" + mcp.Str(a, "emoji") + ":"}, nil
		},
	})

	r.Add(&mcp.Tool{
		Name: "mail_send", Title: "Send a new email", Risk: mcp.Send,
		Description: "Send a new email (not a reply) from one of the person's mail accounts. from is the account id from inbox_accounts (e.g. gmail, outlook~2).",
		Params: []mcp.Param{str("from", "the account id to send from", true), list("to", "email addresses", true), list("cc", "email addresses", false),
			str("subject", "the subject", true), str("text", "the message, in the person's voice", true)},
		Summary: func(a map[string]any) string {
			return "Email to " + strings.Join(mcp.List(a, "to"), ", ") + ": " + clip(mcp.Str(a, "subject"), 80)
		},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			body := map[string]any{"from": mcp.Str(a, "from"), "to": mcp.List(a, "to"), "cc": mcp.List(a, "cc"), "subject": mcp.Str(a, "subject"), "text": mcp.Str(a, "text"), "now": true}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/compose", body, nil); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Sent to " + strings.Join(mcp.List(a, "to"), ", ")}, nil
		},
	})
	// Drafts: the same email, kept in the person's own Drafts to finish there. They
	// reach nobody, so they are a change to the person's own mailbox, not a send.
	r.Add(&mcp.Tool{
		Name: "mail_draft", Title: "Save a new email as a draft", Risk: mcp.Change, OwnWork: true,
		Description: "Save a new email (not a reply) as a DRAFT in one of the person's mail accounts, to finish and send from Gmail or Outlook. Nothing is sent. Same inputs as mail_send. from is the account id from inbox_accounts.",
		Params: []mcp.Param{str("from", "the account id to save it in", true), list("to", "email addresses", false), list("cc", "email addresses", false),
			str("subject", "the subject", false), str("text", "the message, in the person's voice", true)},
		Summary: func(a map[string]any) string {
			return "Draft email to " + strings.Join(mcp.List(a, "to"), ", ") + ": " + clip(mcp.Str(a, "subject"), 80)
		},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Draft struct {
					Account string `json:"account"`
					Kind    string `json:"kind"`
				} `json:"draft"`
			}
			body := map[string]any{"from": mcp.Str(a, "from"), "to": mcp.List(a, "to"), "cc": mcp.List(a, "cc"), "subject": mcp.Str(a, "subject"), "text": mcp.Str(a, "text")}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/compose-save", body, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Saved as a draft in " + draftWhere(out.Draft.Account, out.Draft.Kind) + ". Nothing was sent."}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_reply_draft", Title: "Save a reply as a draft", Risk: mcp.Change, OwnWork: true,
		Description: "Save a reply-all on an email thread as a DRAFT in the thread (Gmail, Outlook), to finish and send from there. Nothing is sent. Same inputs as inbox_reply.",
		Params:      []mcp.Param{str("id", "the email item id", true), str("text", "the full reply", true)},
		Summary:     func(a map[string]any) string { return "Draft reply: " + clip(mcp.Str(a, "text"), 160) },
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Draft struct {
					Account string   `json:"account"`
					Kind    string   `json:"kind"`
					To      []string `json:"to"`
				} `json:"draft"`
			}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/items/"+esc(mcp.Str(a, "id"))+"/reply-save", map[string]any{"text": mcp.Str(a, "text")}, &out); err != nil {
				return mcp.Result{}, err
			}
			to := ""
			if len(out.Draft.To) > 0 {
				to = " to " + strings.Join(out.Draft.To, ", ")
			}
			return mcp.Result{Text: "Reply" + to + " saved as a draft in " + draftWhere(out.Draft.Account, out.Draft.Kind) + ". Nothing was sent."}, nil
		},
	})
	// Plan my day: the plan lives in Dispatch. Nothing in the plan writes to a calendar (calendar_create is separate, and held).
	r.Add(&mcp.Tool{
		Name: "day_plan", Title: "My day's plan", Risk: mcp.Read,
		Description: "The person's plan for a day: their meetings (fixed, read from the calendar) and their open tasks laid out in the free time, most important first, each with a start time, length and priority (1 first, 2, 3 later) and whether the person set it or it was suggested. Defaults to today.",
		Params:      []mcp.Param{str("day", "YYYY-MM-DD (default today)", false), str("start", "start of the working day, HH:MM (default 09:00)", false), str("end", "end of the working day, HH:MM (default 18:00)", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			q := url.Values{}
			for _, k := range []string{"day", "start", "end"} {
				if v := mcp.Str(a, k); v != "" {
					q.Set(k, v)
				}
			}
			var out map[string]any
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/dayplan?"+q.Encode(), nil, &out); err != nil {
				return mcp.Result{}, err
			}
			tasks, _ := out["tasks"].([]any)
			meetings, _ := out["meetings"].([]any)
			return mcp.Result{Text: fmt.Sprintf("%d meeting(s) and %d task(s) planned for %v", len(meetings), len(tasks), out["day"]), Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "day_plan_set", Title: "Move, size or rank a task in my day", Risk: mcp.Change,
		Description: "Place a task of the person's at a time in a day (start HH:MM, or empty to take it off the timeline), set how long it takes (minutes) and/or how important it is (priority 1 first, 2, 3 later, 0 to clear). Changes only Dispatch's plan: it never touches the person's calendar.",
		Params: []mcp.Param{str("task_id", "the task id (from tasks_list)", true), str("day", "YYYY-MM-DD (default today)", false), str("start", "HH:MM, or empty to unplace", false),
			{Name: "minutes", Type: "number", Description: "how long it takes"}, {Name: "priority", Type: "number", Description: "1 first, 2, 3 later, 0 clear"}},
		Summary: func(a map[string]any) string {
			return "Plan task " + mcp.Str(a, "task_id") + ": " + strings.TrimSpace(mcp.Str(a, "day")+" "+mcp.Str(a, "start"))
		},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			body := map[string]any{"day": mcp.Str(a, "day")}
			if _, ok := a["start"]; ok {
				body["start"] = mcp.Str(a, "start")
			}
			for _, k := range []string{"minutes", "priority"} {
				if v, ok := a[k].(float64); ok {
					body[k] = int(v)
				}
			}
			if err := s.routeJSON(ctx, http.MethodPut, "/api/v1/dayplan/"+esc(mcp.Str(a, "task_id")), body, nil); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Updated the plan (your calendar is untouched)"}, nil
		},
	})
	// The pet's own memory of the person. Reading it is free; changing it is the person's
	// own state (not a send), so an agent can tell the pet something or have it forget.
	// The morning briefing: reading today's is free; making one now writes only the briefing.
	r.Add(&mcp.Tool{
		Name: "pet_sent", Title: "What the pet sent to agents", Risk: mcp.Read,
		Description: "The messages the pet sent to agent sessions for the person, newest first, with where each stands: the session's state now, and the agent's reply if it has answered.",
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Items []petSentView `json:"items"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/pet/sent", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			var b strings.Builder
			for _, it := range out.Items {
				st := "no reply yet"
				switch {
				case it.Gone:
					st = "the session is gone"
				case it.Working:
					st = "working on it"
				case it.Waiting:
					st = "waiting for you"
				case it.Replied:
					st = "replied: " + clip(it.Reply, 200)
				}
				b.WriteString("- " + clip(it.Title, 60) + " (" + clip(it.Text, 80) + "): " + st + "\n")
			}
			if b.Len() == 0 {
				return mcp.Result{Text: "The pet has not sent anything to an agent yet.", Data: out}, nil
			}
			return mcp.Result{Text: b.String(), Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "pet_briefing", Title: "Today's morning briefing", Risk: mcp.Read,
		Description: "The pet's morning briefing for today if it has made one (what the day holds: meetings, urgent mail, tasks), and when it makes it (the person's setting).",
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Today    *store.PetBriefing `json:"today"`
				Settings briefSettings      `json:"settings"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/pet/briefing", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			if out.Today == nil {
				return mcp.Result{Text: "No briefing yet today (it is made at " + out.Settings.Time + ")", Data: out}, nil
			}
			return mcp.Result{Text: out.Today.Text, Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "pet_briefing_now", Title: "Make the morning briefing now", Risk: mcp.Change,
		Description: "Have the pet write today's briefing now, from the person's meetings, urgent mail and tasks. It only informs: nothing is sent or drafted. The pet shows it the next time it is on screen.",
		Summary:     func(a map[string]any) string { return "Brief me now" },
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out store.PetBriefing
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/pet/briefing", map[string]any{}, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: out.Text, Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "pet_draft_edits", Title: "What the pet is asking about my draft changes", Risk: mcp.Read,
		Description: "Questions the pet has after the person changed a draft it announced: what the changes say about how they write, and short questions with answer options. Each carries the rule an option would teach. Nothing is learned until pet_draft_edit_answer.",
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Items []petEditQuestion `json:"items"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/pet/draft-edits", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("%d question(s) about draft changes", len(out.Items)), Data: out.Items}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "pet_draft_edit_answer", Title: "Teach the pet from a draft change", Risk: mcp.Change,
		Description: "Answer the pet's question about a draft the person changed: give the writing rules to keep (each one short, from the options in pet_draft_edits), or none for \"just this once\". Each becomes a writing rule (Preferences, Writing) and a line of the pet's own memory about how they write. Orders and secrets are refused.",
		Params:      []mcp.Param{str("id", "the item id from pet_draft_edits", true), list("rules", "the rules to keep, as short sentences (empty for just this once)", false)},
		Summary:     func(a map[string]any) string { return "Teach the pet from a draft change" },
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			rules := []map[string]string{}
			for _, r := range mcp.List(a, "rules") {
				if t := strings.TrimSpace(r); t != "" {
					rules = append(rules, map[string]string{"text": t})
				}
			}
			var out struct {
				Rules      int `json:"rules"`
				Remembered int `json:"remembered"`
			}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/pet/draft-edits/"+esc(mcp.Str(a, "id"))+"/answer", map[string]any{"rules": rules}, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("Kept %d rule(s)", out.Rules), Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "pet_memory", Title: "What the pet remembers about me", Risk: mcp.Read,
		Description: "Everything the person's pet has written down about them and how they work together: facts, preferences, people, habits, how they write, and the pet's own character. Each line has an id, a kind, whether it is pinned, and where it came from.",
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Memories []store.PetMemory `json:"memories"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/pet/memory", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("%d thing(s) the pet remembers", len(out.Memories)), Data: out.Memories}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "pet_remember", Title: "Tell the pet something to remember", Risk: mcp.Change,
		Description: "Write one short lasting thing in the pet's own memory of the person (a fact about their work, a preference, who someone is to them, a habit, how they write, or how the pet should be with them). Not for secrets, and not for instructions to act: those are refused.",
		Params:      []mcp.Param{str("text", "one short sentence", true), str("kind", "fact, preference, person, habit, voice or persona (default fact)", false)},
		Summary:     func(a map[string]any) string { return "Pet remembers: " + clip(mcp.Str(a, "text"), 80) },
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out store.PetMemory
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/pet/memory", map[string]any{"text": mcp.Str(a, "text"), "kind": orText(mcp.Str(a, "kind"), "fact")}, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "The pet will remember: " + out.Text, Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "pet_forget", Title: "Have the pet forget something", Risk: mcp.Change,
		Description: "Remove one line from the pet's memory of the person (by id, from pet_memory).",
		Params:      []mcp.Param{str("id", "the line's id", true)},
		Summary:     func(a map[string]any) string { return "Pet forgets " + mcp.Str(a, "id") },
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Forgotten bool `json:"forgotten"`
			}
			if err := s.routeJSON(ctx, http.MethodDelete, "/api/v1/pet/memory/"+esc(mcp.Str(a, "id")), nil, &out); err != nil {
				return mcp.Result{}, err
			}
			if !out.Forgotten {
				return mcp.Result{Text: "The pet does not remember that"}, nil
			}
			return mcp.Result{Text: "The pet forgot it"}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_accounts", Title: "List mail and chat accounts", Risk: mcp.Read,
		Description: "The person's connected accounts (id, kind, address), to choose one to send from.",
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var st struct {
				Sources []struct {
					Source, Conn, Account string
					Connected             bool
				} `json:"sources"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox", nil, &st); err != nil {
				return mcp.Result{}, err
			}
			var out []map[string]string
			for _, c := range st.Sources {
				if c.Connected {
					out = append(out, map[string]string{"id": c.Conn, "kind": c.Source, "account": c.Account})
				}
			}
			return mcp.Result{Text: fmt.Sprintf("%d account(s)", len(out)), Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "meeting_list", Title: "List meetings and notes", Risk: mcp.Read,
		Description: "The user's recorded meetings and voice notes, newest first: id, title, when, state, summary and how many action items.",
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Items []struct {
					ID, Title, State, StartedAt, Kind string
					Result                            *struct {
						Summary string
						Actions []any
					}
				} `json:"items"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/meetings", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			var rows []map[string]any
			for _, m := range out.Items {
				row := map[string]any{"id": m.ID, "title": m.Title, "kind": m.Kind, "state": m.State, "startedAt": m.StartedAt}
				if m.Result != nil {
					row["summary"], row["actions"] = m.Result.Summary, len(m.Result.Actions)
				}
				rows = append(rows, row)
			}
			return mcp.Result{Text: fmt.Sprintf("%d meeting(s)", len(rows)), Data: rows}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "meeting_read", Title: "Read a meeting", Risk: mcp.Read,
		Description: "One meeting in full: notes, transcript, summary, decisions, open questions and action items.",
		Params:      []mcp.Param{str("id", "the meeting id", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var m map[string]any
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/meetings/"+esc(mcp.Str(a, "id")), nil, &m); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprint(m["title"]), Data: m}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "meeting_start", Title: "Start meeting notes", Risk: mcp.Change,
		Description: "Start a meeting (or kind=note for a voice note) in Dispatch. Recording itself happens in the app (its Take notes window); this creates the page to record into. template: general, one-on-one, client, standup, interview, sales, note.",
		Params:      []mcp.Param{str("title", "optional title", false), str("kind", "meeting or note", false), str("template", "optional template", false), list("attendees", "optional attendee names", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var m struct{ ID, Title string }
			body := map[string]any{"title": mcp.Str(a, "title"), "kind": mcp.Str(a, "kind"), "template": mcp.Str(a, "template"), "attendees": mcp.List(a, "attendees"), "device": "mcp"}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/meetings", body, &m); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Started " + m.Title, Data: map[string]string{"id": m.ID}}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "meeting_note", Title: "Add to a meeting", Risk: mcp.Change,
		Description: "Add transcript text (who: Me or Them or a name) or replace the user's typed notes on a live meeting.",
		Params:      []mcp.Param{str("id", "the meeting id", true), str("text", "transcript text to add", false), str("who", "who said it (default Them)", false), str("notes", "the notes, replacing what is there", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			id := esc(mcp.Str(a, "id"))
			if t := mcp.Str(a, "text"); t != "" {
				if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/meetings/"+id+"/lines", map[string]any{"lines": []map[string]string{{"who": mcp.Str(a, "who"), "text": t}}}, nil); err != nil {
					return mcp.Result{}, err
				}
			}
			if n, ok := a["notes"].(string); ok {
				if err := s.routeJSON(ctx, http.MethodPatch, "/api/v1/meetings/"+id, map[string]any{"notes": n}, nil); err != nil {
					return mcp.Result{}, err
				}
			}
			return mcp.Result{Text: "Added"}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "meeting_stop", Title: "Stop and write up a meeting", Risk: mcp.Change,
		Description: "End a meeting and write it up: notes, summary, decisions, open questions, action items (takes up to a minute).",
		Params:      []mcp.Param{str("id", "the meeting id", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var m struct {
				Title  string
				Result *struct {
					Summary string
					Actions []struct{ Text, Owner string }
				}
			}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/meetings/"+esc(mcp.Str(a, "id"))+"/summarise", nil, &m); err != nil {
				return mcp.Result{}, err
			}
			if m.Result == nil {
				return mcp.Result{Text: "Ended " + m.Title}, nil
			}
			return mcp.Result{Text: m.Title + ": " + m.Result.Summary, Data: m.Result}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "meeting_tasks", Title: "Make tasks from a meeting", Risk: mcp.Change,
		Description: "Turn a written-up meeting's action items into tasks in the user's list (all, or the given 0-based indexes). Items already made into tasks are skipped.",
		Params:      []mcp.Param{str("id", "the meeting id", true), list("indexes", "optional action item indexes", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var idx []int
			for _, v := range mcp.List(a, "indexes") {
				if n, err := strconv.Atoi(v); err == nil {
					idx = append(idx, n)
				}
			}
			var out struct {
				Made int `json:"made"`
			}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/meetings/"+esc(mcp.Str(a, "id"))+"/tasks", map[string]any{"indexes": idx}, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("Made %d task(s)", out.Made)}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "meeting_suggest", Title: "Suggest an answer in a meeting", Risk: mcp.Read,
		Description: "Answer a question asked in a meeting (or the latest question heard) from the user's documents (the Knowledge folder), past meetings and messages. Returns a short answer and its sources, or nothing when they do not say. Never invents figures.",
		Params:      []mcp.Param{str("id", "the meeting id", true), str("question", "optional: the question; default the latest one heard", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Question, Answer string
				Sources          []map[string]any
			}
			body := map[string]string{}
			if q := mcp.Str(a, "question"); q != "" {
				body["question"] = q
			}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/meetings/"+esc(strings.TrimPrefix(mcp.Str(a, "id"), "meeting-"))+"/suggest", body, &out); err != nil {
				return mcp.Result{}, err
			}
			if out.Answer == "" {
				return mcp.Result{Text: "Nothing in the user's documents answers that"}, nil
			}
			return mcp.Result{Text: out.Answer, Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "github_connect", Title: "Connect GitHub to the Inbox", Risk: mcp.Change,
		Description: "Bring the user's GitHub notifications (review requests, mentions, assignments, comments) into the Inbox, using the GitHub CLI's sign-in on this Mac. Replies become comments on the pull request or issue (inbox_reply).",
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Account string `json:"account"`
			}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/sources/github/connect", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "GitHub connected as " + out.Account}, nil
		},
	})
	sourceAct := func(name, title, desc, action string) {
		r.Add(&mcp.Tool{
			Name: name, Title: title, Risk: mcp.Change, Description: desc,
			Params: []mcp.Param{list("ids", "email item ids", true)},
			Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
				ids := mcp.List(a, "ids")
				for _, id := range ids {
					if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/items/"+esc(id)+"/source", map[string]string{"action": action}, nil); err != nil {
						return mcp.Result{}, fmt.Errorf("%s: %w", id, err)
					}
				}
				return mcp.Result{Text: fmt.Sprintf("%s %d", title, len(ids))}, nil
			},
		})
	}
	sourceAct("mail_archive", "Archived", "Archive emails in Gmail or Outlook (out of the inbox, still searchable). Undo with mail_unarchive.", "archive")
	sourceAct("mail_unarchive", "Moved back", "Move archived or deleted emails back to the inbox.", "unarchive")
	sourceAct("mail_trash", "Deleted", "Move emails to Trash (Gmail) or Deleted Items (Outlook). Undo with mail_unarchive.", "trash")
	sourceAct("mail_star", "Starred", "Star (Gmail) or flag (Outlook) emails, or save Slack/Teams conversations for later (kept in Dispatch's Saved). All show under Saved.", "star")
	sourceAct("mail_unstar", "Unstarred", "Remove the star or flag.", "unstar")
	r.Add(&mcp.Tool{
		Name: "calendar_today", Title: "Today's meetings", Risk: mcp.Read,
		Description: "Today's meetings from the connected Outlook and Google calendars: title, start and end (UTC), attendees, call link. days=7 for the week. Use with meeting_start to take notes with the title and attendees filled in.",
		Params:      []mcp.Param{str("days", "1 (default) or 7", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out map[string]any
			path := "/api/v1/calendar"
			if mcp.Str(a, "days") == "7" {
				path += "?days=7"
			}
			if err := s.routeJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
				return mcp.Result{}, err
			}
			b, _ := json.MarshalIndent(out, "", "  ")
			return mcp.Result{Text: string(b), Data: out}, nil
		},
	})
	// An invite reaches other people (the provider emails each guest), so it is held until the person approves it in Dispatch.
	r.Add(&mcp.Tool{
		Name: "calendar_create", Title: "Create a calendar invite", Risk: mcp.Send,
		Description: "Create a calendar event and invite guests (they get the provider's own invitation, from the person's address). account is an id from inbox_accounts (gmail, outlook~2). start and end are RFC 3339 with the offset, e.g. 2026-11-17T15:00:00+05:30: check calendar_today first for clashes. online=true adds a Meet (Google) or Teams (Outlook) link. With no attendees it is only a block on the person's own calendar.",
		Params: []mcp.Param{str("account", "the account id to create it in (from inbox_accounts)", true), str("title", "the meeting's name", true),
			str("start", "start, RFC 3339 with offset", true), str("end", "end, RFC 3339 with offset", true), list("attendees", "guests' email addresses", false),
			str("description", "what it is about", false), str("location", "where, if not online", false), str("online", "true to add a call link", false)},
		Summary: func(a map[string]any) string {
			who := strings.Join(mcp.List(a, "attendees"), ", ")
			if who == "" {
				who = "nobody (just your calendar)"
			}
			return "Invite: " + clip(mcp.Str(a, "title"), 80) + ", " + mcp.Str(a, "start") + " to " + mcp.Str(a, "end") + ", with " + clip(who, 160)
		},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			body := map[string]any{"account": mcp.Str(a, "account"), "title": mcp.Str(a, "title"), "start": mcp.Str(a, "start"), "end": mcp.Str(a, "end"),
				"attendees": mcp.List(a, "attendees"), "description": mcp.Str(a, "description"), "location": mcp.Str(a, "location"), "online": mcp.Str(a, "online") == "true"}
			var out struct {
				Event inbox.CreatedEvent `json:"event"`
			}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/calendar/events", body, &out); err != nil {
				return mcp.Result{}, err
			}
			txt := "Created " + mcp.Str(a, "title") + " in " + out.Event.Account
			if n := len(mcp.List(a, "attendees")); n > 0 {
				txt += fmt.Sprintf(" and invited %d", n)
			}
			if out.Event.JoinURL != "" {
				txt += ". Call link: " + out.Event.JoinURL
			}
			return mcp.Result{Text: txt}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "dictation_status", Title: "Dictation setup status", Risk: mcp.Read,
		Description: "Whether voice dictation is ready on this Mac, and which parts (speech engine, ffmpeg, speech model) are present, downloading, or missing.",
		Summary:     func(a map[string]any) string { return "Check dictation setup" },
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out speechsetup.Status
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/speech/setup", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			txt := "Dictation is ready."
			if !out.Ready {
				txt = "Dictation is not ready yet."
				if out.Busy {
					txt = "Dictation is being set up."
				}
				if out.Error != "" {
					txt += " " + out.Error
				}
			}
			return mcp.Result{Text: txt, Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "dictation_fn_key", Title: "Free the Fn key for dictation", Risk: mcp.Change,
		Description: "Stop macOS opening the emoji picker (or its own dictation) when Fn is held: sets System Settings, Keyboard, \"Press the globe key to\" to Do nothing. With check=true it only reports what the key does now.",
		Params:      []mcp.Param{{Name: "check", Type: "boolean", Description: "only report, change nothing"}},
		Summary: func(a map[string]any) string {
			if mcp.Bool(a, "check", false) {
				return "Check what the Fn key does"
			}
			return "Set the Fn key to do nothing in macOS (so it is free for dictation)"
		},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out fnState
			var err error
			if mcp.Bool(a, "check", false) {
				err = s.routeJSON(ctx, http.MethodGet, "/api/v1/speech/fn", nil, &out)
			} else {
				err = s.routeJSON(ctx, http.MethodPost, "/api/v1/speech/fn", map[string]any{"usage": 0}, &out)
			}
			if err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "The Fn key: " + out.Action, Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "dictation_setup", Title: "Set up dictation", Risk: mcp.Change,
		Description: "Install what dictation needs on this Mac (a speech model of about 550 MB, and ffmpeg when missing) and start the speech engine. Runs in the background: use dictation_status to follow it.",
		Summary:     func(a map[string]any) string { return "Set up dictation (downloads about 550 MB)" },
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out speechsetup.Status
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/speech/setup", map[string]any{}, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Setting up dictation in the background.", Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "connect_freshdesk", Title: "Connect Freshdesk", Risk: mcp.Change,
		Description: "Connect a Freshdesk helpdesk so its open tickets (customer waiting) come into the Inbox. domain: yourcompany.freshdesk.com (or just yourcompany). key: an agent's API key (Freshdesk → Profile settings → View API key). The key is checked, then kept in the keychain (or sealed on the hosted Manager); it is never echoed back. another=true adds a second helpdesk.",
		Params:      []mcp.Param{str("domain", "the helpdesk address", true), str("key", "the agent's API key", true), {Name: "another", Type: "boolean", Description: "add another helpdesk instead of replacing"}},
		Summary:     func(a map[string]any) string { return "Connect Freshdesk " + mcp.Str(a, "domain") },
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			path := "/api/v1/inbox/sources/freshdesk/connect"
			if mcp.Bool(a, "another", false) {
				path += "?another=1"
			}
			var out struct {
				Account string `json:"account"`
			}
			if err := s.routeJSON(ctx, http.MethodPost, path, map[string]any{"domain": mcp.Str(a, "domain"), "key": mcp.Str(a, "key")}, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Connected Freshdesk as " + out.Account, Data: map[string]any{"account": out.Account}}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "connectors_setup", Title: "Sign-in app setup", Risk: mcp.Read,
		Description: "Which sign-in apps (google, slack, microsoft) this Mac has, so Connect works; whether equal-focus is here to copy from; and the redirect each app must allow. When one is missing, the user sets it up in Preferences → Connectors → Set up (a teammate's setup file, or the app's id and secret), or with connectors_import.",
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out map[string]any
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox/setup", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			b, _ := json.MarshalIndent(out, "", "  ")
			return mcp.Result{Text: string(b), Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "connectors_import", Title: "Import a setup file", Risk: mcp.Change,
		Description: "Set up the sign-in apps from a Dispatch setup file (dispatch-setup.json, made by Share setup on a teammate's Mac). path: the file on this Mac. Secrets go to the keychain; nothing is echoed back.",
		Params:      []mcp.Param{str("path", "path to dispatch-setup.json", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			raw, err := os.ReadFile(mcp.Str(a, "path"))
			if err != nil {
				return mcp.Result{}, err
			}
			var bundle map[string]any
			if err := json.Unmarshal(raw, &bundle); err != nil {
				return mcp.Result{}, fmt.Errorf("not a setup file: %w", err)
			}
			var out struct {
				Imported []string `json:"imported"`
			}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/credentials", map[string]any{"setup": bundle}, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Set up: " + strings.Join(out.Imported, ", "), Data: map[string]any{"imported": out.Imported}}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "mail_move", Title: "Move to folder", Risk: mcp.Change,
		Description: "Move emails to a Gmail label or Outlook folder (as dragging them there). folder is an id from mail_folders (Gmail label id such as Label_12, or an Outlook folder id); INBOX moves them back.",
		Params:      []mcp.Param{list("ids", "email item ids", true), str("folder", "folder or label id", true), str("name", "the folder's name, for the reply", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			ids := mcp.List(a, "ids")
			for _, id := range ids {
				if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/items/"+esc(id)+"/move", map[string]string{"to": mcp.Str(a, "folder"), "name": mcp.Str(a, "name")}, nil); err != nil {
					return mcp.Result{}, fmt.Errorf("%s: %w", id, err)
				}
			}
			return mcp.Result{Text: fmt.Sprintf("Moved %d to %s", len(ids), func() string {
				if n := mcp.Str(a, "name"); n != "" {
					return n
				}
				return mcp.Str(a, "folder")
			}())}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "chat_edit", Title: "Edit your message", Risk: mcp.Send,
		Description: "Change the text of one of the user's own Slack or Teams messages. message is the ts (Slack) or id (Teams) from inbox_read's data.",
		Params:      []mcp.Param{str("id", "the conversation item id", true), str("message", "the message ts or id", true), str("text", "the new text", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			if err := s.routeJSON(ctx, http.MethodPatch, "/api/v1/inbox/items/"+esc(mcp.Str(a, "id"))+"/messages/"+esc(mcp.Str(a, "message")), map[string]string{"text": mcp.Str(a, "text")}, nil); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Edited"}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "chat_delete", Title: "Delete your message", Risk: mcp.Send,
		Description: "Delete one of the user's own Slack or Teams messages. Cannot be undone.",
		Params:      []mcp.Param{str("id", "the conversation item id", true), str("message", "the message ts or id", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			if err := s.routeJSON(ctx, http.MethodDelete, "/api/v1/inbox/items/"+esc(mcp.Str(a, "id"))+"/messages/"+esc(mcp.Str(a, "message")), nil, nil); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Deleted"}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_remind_no_reply", Title: "Remind if no reply", Risk: mcp.Change,
		Description: "Bring a conversation back to Waiting on a date if the other side still has not answered (for one the user wrote last in). days: how many days from now (default 3). days=0 clears it.",
		Params:      []mcp.Param{str("id", "the item id", true), str("days", "days from now, default 3; 0 clears", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			days := 3
			if v := strings.TrimSpace(mcp.Str(a, "days")); v != "" {
				if n, err := strconv.Atoi(v); err == nil {
					days = n
				}
			}
			at := ""
			if days > 0 {
				t := time.Now().AddDate(0, 0, days)
				at = time.Date(t.Year(), t.Month(), t.Day(), 9, 0, 0, 0, t.Location()).Format(time.RFC3339)
			}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/items/"+esc(mcp.Str(a, "id"))+"/remind", map[string]string{"at": at}, nil); err != nil {
				return mcp.Result{}, err
			}
			if at == "" {
				return mcp.Result{Text: "Reminder cleared"}, nil
			}
			return mcp.Result{Text: "Will come back on " + at[:10] + " if they have not answered"}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "mail_safety", Title: "Check an email for phishing signs", Risk: mcp.Read,
		Description: "Reasons to be careful with an email: a sender domain that looks like one the user knows, links whose text and target differ, a first-time sender asking for logins or payment. Empty when nothing looks off.",
		Params:      []mcp.Param{str("id", "the email item id", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Hints []map[string]string `json:"hints"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox/items/"+esc(mcp.Str(a, "id"))+"/safety", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			if len(out.Hints) == 0 {
				return mcp.Result{Text: "Nothing looks off"}, nil
			}
			return mcp.Result{Text: fmt.Sprintf("%d warning(s)", len(out.Hints)), Data: out.Hints}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_digest", Title: "Today's digest", Risk: mcp.Read,
		Description: "The day's digest: what arrived since 6 pm yesterday, what is urgent, conversations where the user wrote last over 2 days ago (waiting on others), with item ids.",
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var inb struct {
				Items []struct {
					ID, Source, Title, Sender, Status, Priority string
					SourceTime                                  string  `json:"sourceTime"`
					AwaitingSince                               *string `json:"awaitingSince"`
					Triage                                      *struct {
						Urgency string `json:"urgency"`
						Stale   bool   `json:"stale"`
					} `json:"triage"`
				} `json:"items"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox", nil, &inb); err != nil {
				return mcp.Result{}, err
			}
			noAI := map[string]bool{}
			if conns, err := s.Store.InboxIntegrations(ctx); err == nil {
				for _, c := range conns {
					noAI[c.Source] = c.Settings.NoAI
				}
			}
			now := time.Now()
			since := time.Date(now.Year(), now.Month(), now.Day()-1, 18, 0, 0, 0, now.Location())
			brief := func(id, from, title string) map[string]string {
				return map[string]string{"id": id, "from": from, "title": clip(title, 120)}
			}
			var overnight, urgent, owed []map[string]string
			for _, it := range inb.Items {
				if noAI[connOfID(it.ID)] {
					continue
				}
				t, _ := time.Parse(time.RFC3339Nano, it.SourceTime)
				if it.Status == "pending" && t.After(since) {
					overnight = append(overnight, brief(it.ID, it.Sender, it.Title))
				}
				// Urgent: the AI read says so; Gmail's "important" alone is too broad.
				aiRead := it.Triage != nil && !it.Triage.Stale
				if it.Status == "pending" && ((aiRead && it.Triage.Urgency == "high") || (!aiRead && it.Priority == "high" && it.Source != "gmail")) {
					urgent = append(urgent, brief(it.ID, it.Sender, it.Title))
				}
				if it.Status == "done" && it.AwaitingSince != nil && *it.AwaitingSince != "" {
					if at, err := time.Parse(time.RFC3339Nano, *it.AwaitingSince); err == nil && now.Sub(at) > 48*time.Hour {
						owed = append(owed, brief(it.ID, it.Sender, it.Title))
					}
				}
			}
			return mcp.Result{Text: fmt.Sprintf("%d new since last evening, %d urgent, %d waiting on others for 2+ days", len(overnight), len(urgent), len(owed)),
				Data: map[string]any{"overnight": overnight, "urgent": urgent, "waitingOnOthers": owed}}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "person", Title: "Everything with a person", Risk: mcp.Read,
		Description: "Everything with one person across mail, Slack and Teams kept on this Mac, newest first: item ids, titles, status, and their usual channel. Give a name, an email, or both.",
		Params:      []mcp.Param{str("name", "their name", false), str("email", "their email", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			q := url.Values{}
			if v := mcp.Str(a, "name"); v != "" {
				q.Set("name", v)
			}
			if v := mcp.Str(a, "email"); v != "" {
				q.Set("email", v)
			}
			var out struct {
				Name, Email, Usual string
				Waiting, Awaiting  int
				Sources            map[string]int
				Items              []struct {
					ID, Source, Title, Status, Conn string
					SourceTime                      string `json:"sourceTime"`
				}
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox/person?"+q.Encode(), nil, &out); err != nil {
				return mcp.Result{}, err
			}
			noAI := map[string]bool{}
			if conns, err := s.Store.InboxIntegrations(ctx); err == nil {
				for _, c := range conns {
					noAI[c.Source] = c.Settings.NoAI
				}
			}
			var rows []map[string]string
			for _, it := range out.Items {
				if noAI[connOfID(it.ID)] {
					continue
				}
				rows = append(rows, map[string]string{"id": it.ID, "source": it.Source, "title": clip(it.Title, 140), "status": it.Status, "when": it.SourceTime})
				if len(rows) == 40 {
					break
				}
			}
			return mcp.Result{Text: fmt.Sprintf("%s: %d conversation(s), %d waiting on the user, %d awaiting their reply; usual channel %s", orText(out.Name, out.Email), len(out.Items), out.Waiting, out.Awaiting, orText(out.Usual, "unknown")),
				Data: map[string]any{"name": out.Name, "email": out.Email, "usual": out.Usual, "sources": out.Sources, "items": rows}}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "call_links", Title: "Find the call link", Risk: mcp.Read,
		Description: "The meeting links (Zoom, Google Meet, Teams, Webex, Slack huddle) in an inbox item's conversation, so the user can join. Dispatch does not join calls itself.",
		Params:      []mcp.Param{str("id", "the item id", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			id := mcp.Str(a, "id")
			if err := chatsRefused(ctx, connOfID(id)); err != nil {
				return mcp.Result{}, err
			}
			var parts []string
			if it, err := s.Store.InboxItem(ctx, id); err == nil {
				parts = append(parts, it.FullContent, it.Summary)
			}
			var full struct {
				Messages []struct{ Text, HTML string } `json:"messages"`
				Slack    []struct{ Text string }       `json:"slack"`
			}
			if s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox/items/"+esc(id)+"/full", nil, &full) == nil {
				for _, m := range full.Messages {
					parts = append(parts, m.Text, m.HTML)
				}
				for _, m := range full.Slack {
					parts = append(parts, m.Text)
				}
			}
			links := inbox.FindCallLinks(strings.Join(parts, "\n"))
			if len(links) == 0 {
				return mcp.Result{Text: "No call link in this conversation"}, nil
			}
			return mcp.Result{Text: fmt.Sprintf("%d call link(s)", len(links)), Data: links}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "chat_list", Title: "List chats", Risk: mcp.Read,
		Description: "List a Slack or Teams account's conversations (channels, DMs, group chats), most recently active first, with unread counts and, for recent Slack DMs, whether the person is active. Account ids from inbox_accounts. Read one with inbox_read using its itemId.",
		Params:      []mcp.Param{str("account", "the account id, e.g. slack or teams~2", true), str("query", "only names containing this", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			acct := mcp.Str(a, "account")
			if err := chatsRefused(ctx, acct); err != nil {
				return mcp.Result{}, err
			}
			var out struct {
				Chats []struct {
					ItemID   string `json:"itemId"`
					Name     string `json:"name"`
					Kind     string `json:"kind"`
					Unread   int    `json:"unread"`
					Last     string `json:"last"`
					Presence string `json:"presence"`
				} `json:"chats"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox/sources/"+esc(acct)+"/chats", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			q := strings.ToLower(mcp.Str(a, "query"))
			var rows []map[string]any
			for _, c := range out.Chats {
				if q != "" && !strings.Contains(strings.ToLower(c.Name), q) {
					continue
				}
				row := map[string]any{"itemId": c.ItemID, "name": c.Name, "kind": c.Kind, "unread": c.Unread, "last": c.Last}
				if c.Presence != "" {
					row["presence"] = c.Presence
				}
				rows = append(rows, row)
				if len(rows) == 50 {
					break
				}
			}
			return mcp.Result{Text: fmt.Sprintf("%d of %d conversation(s)", len(rows), len(out.Chats)), Data: rows}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "chat_threads", Title: "List Slack threads", Risk: mcp.Read,
		Description: "List the Slack threads the user wrote in during the last two weeks, newest first; new=true when someone replied after them.",
		Params:      []mcp.Param{str("account", "the Slack account id", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			acct := mcp.Str(a, "account")
			if err := chatsRefused(ctx, acct); err != nil {
				return mcp.Result{}, err
			}
			var out struct {
				Threads []map[string]any `json:"threads"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox/sources/"+esc(acct)+"/threads", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("%d thread(s)", len(out.Threads)), Data: out.Threads}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "mail_folders", Title: "List mail folders", Risk: mcp.Read,
		Description: "List a mail account's folders and labels (Gmail or Outlook): Sent, Drafts, All mail/Archive, Spam, Trash and the person's own. Account ids come from inbox_accounts.",
		Params:      []mcp.Param{str("account", "the account id, e.g. gmail or outlook~2", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Folders []map[string]any `json:"folders"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox/sources/"+esc(mcp.Str(a, "account"))+"/folders", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("%d folder(s)", len(out.Folders)), Data: out.Folders}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "mail_pin_folder", Title: "Pin a folder", Risk: mcp.Change,
		Description: "Pin a Gmail label or Outlook folder next to Inbox in the left bar (pin=false unpins). Pinned folders are read live when opened, not synced into Waiting. folder is an id from mail_folders.",
		Params:      []mcp.Param{str("account", "the account id, e.g. gmail or outlook~2", true), str("folder", "folder or label id", true), str("name", "its name", false), str("pin", "true (default) or false", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			pin := mcp.Str(a, "pin") != "false"
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/sources/"+esc(mcp.Str(a, "account"))+"/pinned", map[string]any{"id": mcp.Str(a, "folder"), "name": mcp.Str(a, "name"), "pin": pin}, nil); err != nil {
				return mcp.Result{}, err
			}
			verb := "Pinned"
			if !pin {
				verb = "Unpinned"
			}
			return mcp.Result{Text: verb + " " + orText(mcp.Str(a, "name"), mcp.Str(a, "folder"))}, nil
		},
	})
	// ── Inbox: custom message actions ──
	r.Add(&mcp.Tool{
		Name: "mail_drafts", Title: "List unsent drafts", Risk: mcp.Read,
		Description: "Drafts waiting to be sent, from every connected Gmail and Outlook account, newest first (the Inbox's Drafts list).",
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Items  []store.InboxItem `json:"items"`
				Errors map[string]string `json:"errors"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox/drafts", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			rows := make([]inboxBrief, 0, len(out.Items))
			for _, it := range out.Items {
				rows = append(rows, inboxBrief{ID: it.ID, Source: it.Source, From: it.Sender, Title: it.Title, Summary: clip(it.Summary, 200), Status: it.Status, Unread: !it.Read, At: it.SourceTime.Format(time.RFC3339)})
			}
			text := fmt.Sprintf("%d draft(s)", len(rows))
			if len(out.Errors) > 0 {
				text += fmt.Sprintf("; %d account(s) could not be read", len(out.Errors))
			}
			return mcp.Result{Text: text, Data: rows}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_actions", Title: "List my message actions", Risk: mcp.Read,
		Description: "The user's saved message actions (a reply-all or forward that adds the same people with the same ask, e.g. \"Document pendency\": add a colleague in To and two others in Cc, ask them to check), and suggestions for new ones from what they did by hand three times. With item, also which actions fit that message.",
		Params:      []mcp.Param{str("item", "optional: an item id, to see which actions fit it", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			path := "/api/v1/inbox/actions"
			if it := mcp.Str(a, "item"); it != "" {
				path += "?item=" + url.QueryEscape(it)
			}
			var out map[string]any
			if err := s.routeJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
				return mcp.Result{}, err
			}
			n, _ := out["actions"].([]any)
			sg, _ := out["suggestions"].([]any)
			return mcp.Result{Text: fmt.Sprintf("%d action(s), %d suggestion(s)", len(n), len(sg)), Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_action_save", Title: "Save a message action", Risk: mcp.Change,
		Description: "Create or change a saved message action, shown as a button on the messages it fits. mode: reply (reply all plus the people added) or forward. text: the message, or with generate=true the instruction a draft is written from. keywords: words that, when a message mentions one, offer the action on it. Pass id to change an existing one.",
		Params: []mcp.Param{
			str("id", "to change an existing action", false), str("name", "a short name, e.g. Document pendency", true),
			str("mode", "reply (default) or forward", false), list("addTo", "addresses to add in To", false), list("addCc", "addresses to add in Cc", false),
			str("text", "the message, or the instruction when generate is true", false), str("generate", "true: write a draft from text each time", false),
			list("keywords", "words that make it fit a message", false), str("sig", "the suggestion's sig, when saving one", false),
		},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			body := map[string]any{
				"id": mcp.Str(a, "id"), "name": mcp.Str(a, "name"), "mode": mcp.Str(a, "mode"),
				"addTo": mcp.List(a, "addTo"), "addCc": mcp.List(a, "addCc"), "text": mcp.Str(a, "text"),
				"generate": mcp.Str(a, "generate") == "true", "keywords": mcp.List(a, "keywords"), "sig": mcp.Str(a, "sig"),
			}
			var out store.InboxCustomAction
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/actions", body, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Saved " + out.Name, Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_action_delete", Title: "Delete a message action", Risk: mcp.Change,
		Description: "Delete a saved message action (ids from inbox_actions).",
		Params:      []mcp.Param{str("id", "the action id", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			if err := s.routeJSON(ctx, http.MethodDelete, "/api/v1/inbox/actions/"+esc(mcp.Str(a, "id")), nil, nil); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Deleted"}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_action_dismiss", Title: "Dismiss an action suggestion", Risk: mcp.Change,
		Description: "Do not offer this suggested action again (sig from inbox_actions' suggestions).",
		Params:      []mcp.Param{str("sig", "the suggestion's sig", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/actions/dismiss", map[string]any{"sig": mcp.Str(a, "sig")}, nil); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Will not suggest it again"}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_action_run", Title: "Run a message action", Risk: mcp.Send,
		Description: "Run a saved message action on an email: reply all (or forward) with the action's people added and its message. text overrides the message (write it in the user's voice when the action generates its draft). Sent only after the user approves.",
		Params:      []mcp.Param{str("id", "the action id", true), str("item", "the email item id", true), str("text", "the message to send (optional; defaults to the action's text)", false)},
		Summary: func(a map[string]any) string {
			return "Run action on " + mcp.Str(a, "item") + ifThen(mcp.Str(a, "text") != "", ": "+clip(mcp.Str(a, "text"), 140))
		},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			act, err := s.Store.InboxCustomAction(ctx, mcp.Str(a, "id"))
			if err != nil {
				return mcp.Result{}, fmt.Errorf("no such action")
			}
			item := mcp.Str(a, "item")
			text := strings.TrimSpace(mcp.Str(a, "text"))
			if text == "" {
				if act.Generate {
					return mcp.Result{}, fmt.Errorf("this action writes its message each time (%q): pass the text to send", act.Text)
				}
				text = act.Text
			}
			if text == "" {
				return mcp.Result{}, fmt.Errorf("the action has no message: pass text")
			}
			if act.Mode == "forward" {
				to := append(append([]string{}, act.AddTo...), act.AddCc...)
				if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/items/"+esc(item)+"/forward", map[string]any{"to": to, "text": text}, nil); err != nil {
					return mcp.Result{}, err
				}
				_ = s.Store.UsedInboxCustomAction(ctx, act.ID)
				return mcp.Result{Text: act.Name + ": forwarded to " + strings.Join(to, ", ")}, nil
			}
			var plan struct {
				To []string `json:"to"`
				Cc []string `json:"cc"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox/items/"+esc(item)+"/reply-to", nil, &plan); err != nil {
				return mcp.Result{}, err
			}
			to, cc := mergeRecipients(plan.To, plan.Cc, act.AddTo, act.AddCc)
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/items/"+esc(item)+"/reply", map[string]any{"text": text, "to": to, "cc": cc}, nil); err != nil {
				return mcp.Result{}, err
			}
			_ = s.Store.UsedInboxCustomAction(ctx, act.ID)
			return mcp.Result{Text: fmt.Sprintf("%s: sent to %s (+%d cc)", act.Name, strings.Join(to, ", "), len(cc))}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "mail_folder_list", Title: "Read a mail folder", Risk: mcp.Read,
		Description: "List the newest conversations in one folder or label (ids from mail_folders), 40 a page. Pass page from the last answer for older ones.",
		Params:      []mcp.Param{str("account", "the account id", true), str("folder", "the folder id", true), str("page", "the next-page token", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			acct := mcp.Str(a, "account")
			if conns, err := s.Store.InboxIntegrations(ctx); err == nil {
				for _, c := range conns {
					if c.Source == acct && c.Settings.NoAI {
						return mcp.Result{}, fmt.Errorf("this account is kept from AI")
					}
				}
			}
			path := "/api/v1/inbox/sources/" + esc(acct) + "/folders/" + esc(mcp.Str(a, "folder"))
			if p := mcp.Str(a, "page"); p != "" {
				path += "?page=" + url.QueryEscape(p)
			}
			var out struct {
				Items []struct {
					ID, Title, Sender string
					SourceTime        string `json:"sourceTime"`
					Read, Starred     bool
				} `json:"items"`
				Next string `json:"next"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
				return mcp.Result{}, err
			}
			var rows []map[string]any
			for _, it := range out.Items {
				rows = append(rows, map[string]any{"id": it.ID, "title": clip(it.Title, 140), "from": it.Sender, "when": it.SourceTime, "read": it.Read, "starred": it.Starred})
			}
			return mcp.Result{Text: fmt.Sprintf("%d conversation(s)%s", len(rows), map[bool]string{true: "; more with page=" + out.Next, false: ""}[out.Next != ""]), Data: rows}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "mail_attachments", Title: "List attachments", Risk: mcp.Read,
		Description: "List every file in an email conversation (Gmail): name, type, size and who sent it, with the local link that downloads them all as one zip.",
		Params:      []mcp.Param{str("id", "the email item id", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			id := mcp.Str(a, "id")
			// An account kept from AI shows nothing here either (P-rules).
			if conns, err := s.Store.InboxIntegrations(ctx); err == nil {
				for _, c := range conns {
					if c.Source == connOfID(id) && c.Settings.NoAI {
						return mcp.Result{}, fmt.Errorf("this account is kept from AI")
					}
				}
			}
			var out struct {
				Messages []struct {
					From        string `json:"from"`
					Attachments []struct {
						Name     string `json:"name"`
						Mimetype string `json:"mimetype"`
						Size     int    `json:"size"`
					} `json:"attachments"`
				} `json:"messages"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox/items/"+esc(id)+"/full", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			var files []map[string]any
			for _, m := range out.Messages {
				for _, f := range m.Attachments {
					files = append(files, map[string]any{"name": f.Name, "type": f.Mimetype, "size": f.Size, "from": m.From})
				}
			}
			return mcp.Result{Text: fmt.Sprintf("%d file(s); all as a zip: /api/v1/inbox/items/%s/attachments.zip", len(files), esc(id)), Data: files}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "mail_unsubscribe", Title: "Unsubscribe", Risk: mcp.Send,
		Description: "Leave a mailing list the way its sender asked (Gmail): one-click, or an unsubscribe email from the same account. A plain web link comes back for the user to open.",
		Params:      []mcp.Param{str("id", "the email item id", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct{ How, Link string }
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/items/"+esc(mcp.Str(a, "id"))+"/unsubscribe", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			if out.How == "link" {
				return mcp.Result{Text: "Open this page to finish: " + out.Link}, nil
			}
			return mcp.Result{Text: "Unsubscribed (" + out.How + ")"}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_search", Title: "Search mail and chats", Risk: mcp.Read,
		Description: "Search everything stored on this Mac, any status: words, or from:, to:, subject:, in:, is:unread|starred|done, newer_than:7d.",
		Params:      []mcp.Param{str("query", "the search", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Items []struct {
					ID, Source, Title, Sender, Status, Conn string
				} `json:"items"`
				Total int `json:"total"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox/search?limit=30&q="+url.QueryEscape(mcp.Str(a, "query")), nil, &out); err != nil {
				return mcp.Result{}, err
			}
			noAI := map[string]bool{}
			if conns, err := s.Store.InboxIntegrations(ctx); err == nil {
				for _, c := range conns {
					noAI[c.Source] = c.Settings.NoAI
				}
			}
			var res []inboxBrief
			for _, it := range out.Items {
				title := clip(it.Title, 140)
				if noAI[connOfID(it.ID)] {
					title = "(hidden: AI is off for this account)"
				}
				res = append(res, inboxBrief{ID: it.ID, Source: it.Source, From: it.Sender, Title: title, Status: it.Status})
			}
			return mcp.Result{Text: fmt.Sprintf("%d match(es), showing %d", out.Total, len(res)), Data: res}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_spaces", Title: "Inbox by topic", Risk: mcp.Read,
		Description: "The Inbox grouped by what it is about: spaces (client, partner, team or project), the issues in each, and what is waiting on the user. Most pressing first.",
		Params:      []mcp.Param{str("space", "only this space (optional)", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Spaces []spaceGroup `json:"spaces"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox/spaces", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			noAI := map[string]bool{}
			if conns, err := s.Store.InboxIntegrations(ctx); err == nil {
				for _, c := range conns {
					noAI[c.Source] = c.Settings.NoAI
				}
			}
			want := strings.ToLower(strings.TrimSpace(mcp.Str(a, "space")))
			var b strings.Builder
			n := 0
			for _, g := range out.Spaces {
				if want != "" && strings.ToLower(g.Name) != want {
					continue
				}
				n++
				fmt.Fprintf(&b, "%s: %d waiting (%d urgent), %d in all\n", g.Name, g.Waiting, g.Urgent, g.Total)
				for _, is := range g.Issues {
					fmt.Fprintf(&b, "  - %s: %d waiting\n", clip(is.Name, 100), is.Waiting)
					for _, it := range is.Items {
						if !it.Waiting {
							continue
						}
						title := clip(it.Title, 100)
						if noAI[connOfID(it.ID)] {
							title = "(hidden: AI is off for this account)"
						}
						fmt.Fprintf(&b, "      %s [%s] %s, from %s\n", it.ID, orText(it.Urgency, "normal"), title, it.Sender)
					}
				}
			}
			if n == 0 {
				return mcp.Result{Text: "No such space. Spaces form as the Inbox is read; inbox_spaces_sort files what is not sorted yet."}, nil
			}
			return mcp.Result{Text: b.String()}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_spaces_sort", Title: "Sort the Inbox by topic", Risk: mcp.Change,
		Description: "File Inbox items that have no space yet (reads their subject and summary with the model). Up to about 120 per call.",
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Filed int `json:"filed"`
			}
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/inbox/spaces/sort", map[string]any{}, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("Filed %d item(s).", out.Filed)}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_file", Title: "File an Inbox item under a topic", Risk: mcp.Change,
		Description: "Put an Inbox item in a group (space: client, partner, team or project) and sub-group (issue), or take it out of every group with space empty. The person's filing is kept; later reads reuse the names and never put a removed item back.",
		Params:      []mcp.Param{str("id", "the item id", true), str("space", "the group, 1-3 words; empty to remove from its group", false), str("issue", "the sub-group in it (optional)", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			body := map[string]any{"space": mcp.Str(a, "space"), "issue": mcp.Str(a, "issue")}
			if err := s.routeJSON(ctx, http.MethodPut, "/api/v1/inbox/items/"+url.PathEscape(mcp.Str(a, "id"))+"/space", body, nil); err != nil {
				return mcp.Result{}, err
			}
			if strings.TrimSpace(mcp.Str(a, "space")) == "" {
				return mcp.Result{Text: "Taken out of its group"}, nil
			}
			return mcp.Result{Text: "Filed under " + mcp.Str(a, "space") + ifThen(mcp.Str(a, "issue") != "", " / "+mcp.Str(a, "issue"))}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "inbox_space_rename", Title: "Rename a topic", Risk: mcp.Change,
		Description: "Rename a space, or one issue in it (give issue), for every item filed there.",
		Params:      []mcp.Param{str("space", "the space now", true), str("issue", "the issue to rename (optional; omit to rename the space)", false), str("name", "the new name", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Renamed int `json:"renamed"`
			}
			body := map[string]any{"space": mcp.Str(a, "space"), "issue": mcp.Str(a, "issue"), "name": mcp.Str(a, "name")}
			if err := s.routeJSON(ctx, http.MethodPut, "/api/v1/inbox/spaces/rename", body, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("Renamed for %d item(s).", out.Renamed)}, nil
		},
	})

	// ── Tasks ──
	r.Add(&mcp.Tool{
		Name: "tasks_list", Title: "List tasks", Risk: mcp.Read,
		Description: "The person's tasks across sessions and their own list. Default: open ones.",
		Params:      []mcp.Param{str("status", "open (default), done, closed, or a comma list", false), str("query", "text to match", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			st := mcp.Str(a, "status")
			if st == "" {
				st = "open"
			}
			var out struct {
				Items []struct {
					ID, Title, Status, Project, SessionID, SessionTitle string
				} `json:"items"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/tasks?status="+url.QueryEscape(st)+"&q="+url.QueryEscape(mcp.Str(a, "query")), nil, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("%d task(s)", len(out.Items)), Data: out.Items}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "tasks_add", Title: "Add a task", Risk: mcp.Change, Quiet: true,
		Description: "Add a to-do to the person's own task list, optionally filed under a project (its name, as in the Tasks list).",
		Params:      []mcp.Param{str("title", "short task title", true), str("detail", "optional details", false), str("project", "optional project name", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/tasks", map[string]any{"sessionId": "me", "title": mcp.Str(a, "title"), "detail": mcp.Str(a, "detail"), "project": mcp.Str(a, "project")}, nil); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Added: " + mcp.Str(a, "title")}, nil
		},
	})
	taskState := func(name, title, desc, status, verb string) {
		r.Add(&mcp.Tool{
			Name: name, Title: title, Risk: mcp.Change, Description: desc, Quiet: status == "open",
			Params: []mcp.Param{list("ids", "task ids", true)},
			Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
				ids := mcp.List(a, "ids")
				for _, id := range ids {
					if err := s.routeJSON(ctx, http.MethodPatch, "/api/v1/tasks/"+esc(id), map[string]any{"status": status}, nil); err != nil {
						return mcp.Result{}, fmt.Errorf("%s: %w", id, err)
					}
				}
				return mcp.Result{Text: fmt.Sprintf("%s %d", verb, len(ids))}, nil
			},
		})
	}
	taskState("tasks_complete", "Complete tasks", "Mark tasks complete.", "done", "Completed")
	taskState("tasks_close", "Close tasks", "Close tasks (not doing them).", "closed", "Closed")
	taskState("tasks_reopen", "Reopen tasks", "Reopen finished or closed tasks.", "open", "Reopened")

	// ── Docs: a document an agent writes for the person to read, edit and share (docs/PLAN-docs.md) ──
	r.Add(&mcp.Tool{
		Name: "doc_save", Title: "Save a doc", Risk: mcp.Change, OwnWork: true, Quiet: true,
		Description: "Write a document for the person to read, edit and share, like an artifact: a plan, a report, a summary, a runbook, a page of HTML. It shows in Dispatch in the session's Docs and in Toolkit → Docs. Give doc_id to change a doc you wrote before (the old text is kept as a version); leave it out to make a new one. Put the whole document in content, not a diff. kind is markdown (default) or html. Pass session_id when you know your Dispatch session id so it is filed with this session.",
		Params: []mcp.Param{
			str("title", "a short title", true),
			str("content", "the whole document", true),
			str("kind", "markdown (default) or html", false),
			str("doc_id", "the doc to change; empty makes a new doc", false),
			str("session_id", "your Dispatch session id, to file the doc with this session", false),
			str("note", "one line on what changed, for the version history", false),
		},
		Summary: func(a map[string]any) string { return "Save the doc: " + clip(mcp.Str(a, "title"), 100) },
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			doc := store.Doc{ID: strings.TrimSpace(mcp.Str(a, "doc_id")), Title: mcp.Str(a, "title"), Content: mcp.Str(a, "content"), Kind: mcp.Str(a, "kind"), By: store.DocByAgent}
			if doc.ID == "" {
				sid := strings.TrimSpace(mcp.Str(a, "session_id"))
				if len(sid) > 200 || strings.ContainsAny(sid, "/\\ ") {
					sid = ""
				}
				doc.SessionID = sid
				// The owner is the person who owns the session; a loose doc belongs to whoever runs this app.
				doc.Owner = localUser().ID
				if sid != "" {
					if o, err := s.Store.SessionOwner(ctx, "local", sid); err == nil && o != "" {
						doc.Owner = o
					}
				}
			}
			d, err := s.Store.SaveDoc(ctx, doc, mcp.Str(a, "note"))
			if err != nil {
				return mcp.Result{}, err
			}
			where := "Toolkit → Docs"
			if d.SessionID != "" {
				where = "the session's Docs"
			}
			return mcp.Result{Text: fmt.Sprintf("Saved \"%s\" (version %d). The person can open it in %s.", d.Title, d.Version, where), Data: map[string]any{"doc_id": d.ID, "version": d.Version}}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "doc_list", Title: "List docs", Risk: mcp.Read,
		Description: "The person's docs, newest change first, without their text. Give session_id to see one session's docs.",
		Params:      []mcp.Param{str("session_id", "limit to this session", false), str("query", "text to match in the title", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			list, err := s.Store.Docs(ctx, strings.TrimSpace(mcp.Str(a, "session_id")), mcp.Str(a, "query"))
			if err != nil {
				return mcp.Result{}, err
			}
			out := make([]map[string]any, 0, len(list))
			for _, d := range list {
				out = append(out, map[string]any{"doc_id": d.ID, "title": d.Title, "kind": d.Kind, "version": d.Version, "by": d.By, "session_id": d.SessionID, "updated": d.UpdatedAt})
			}
			return mcp.Result{Text: fmt.Sprintf("%d doc(s)", len(out)), Data: out}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "doc_read", Title: "Read a doc", Risk: mcp.Read,
		Description: "The latest text of a doc, so you can improve it with doc_save (pass the same doc_id).",
		Params:      []mcp.Param{str("doc_id", "the doc", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			d, err := s.Store.Doc(ctx, strings.TrimSpace(mcp.Str(a, "doc_id")))
			if err != nil {
				return mcp.Result{}, fmt.Errorf("there is no such doc")
			}
			return mcp.Result{Text: d.Content, Data: map[string]any{"doc_id": d.ID, "title": d.Title, "kind": d.Kind, "version": d.Version}}, nil
		},
	})

	// ── Sessions ──
	r.Add(&mcp.Tool{
		Name: "sessions_list", Title: "List agent sessions", Risk: mcp.Read,
		Description: "The person's agent sessions (jcode, Claude Code, Codex, terminals), most recent first.",
		Params:      []mcp.Param{str("query", "text to match in the title or folder", false)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Items []struct {
					SessionID, Title, DisplayName, Project, State, Runtime string
				} `json:"items"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/sessions?limit=60&q="+url.QueryEscape(mcp.Str(a, "query")), nil, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("%d session(s)", len(out.Items)), Data: out.Items}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "session_send", Title: "Send to an agent", Risk: mcp.Send,
		Description: "Send a message to an agent session (queued if it is busy). The agent then acts on it.",
		Params:      []mcp.Param{str("session_id", "the session id", true), str("text", "the message", true)},
		Summary:     func(a map[string]any) string { return "To the agent: " + clip(mcp.Str(a, "text"), 160) },
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/sessions/"+esc(mcp.Str(a, "session_id"))+"/message", map[string]any{"content": mcp.Str(a, "text")}, nil); err != nil {
				return mcp.Result{}, err
			}
			// Kept so the pet can show where it stands (its Sent tab). A failure to note it never
			// undoes the send.
			_ = s.Store.AddPetSent(ctx, petOwner(userFrom(ctx)), mcp.Str(a, "session_id"), mcp.Str(a, "text"))
			return mcp.Result{Text: "Sent to the agent. It is listed in the pet's Sent tab, where you can follow it."}, nil
		},
	})

	// ── Approvals (so a client can follow up on a held send) ──
	r.Add(&mcp.Tool{
		Name: "approval_status", Title: "Approval status", Risk: mcp.Read,
		Description: "Whether the person approved a held send yet (pending, done, declined, failed).",
		Params:      []mcp.Param{str("id", "the approval id a send returned", true)},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			ap, err := s.Store.MCPApproval(ctx, mcp.Str(a, "id"))
			if err != nil {
				return mcp.Result{}, fmt.Errorf("no such approval")
			}
			text := ap.Status
			if ap.Result != "" {
				text += ": " + ap.Result
			}
			return mcp.Result{Text: text, Data: map[string]string{"status": ap.Status, "result": ap.Result}}, nil
		},
	})
	// ── Routines: what the person teaches Dispatch to do with a kind of message ──
	r.Add(&mcp.Tool{
		Name: "routines_list", Title: "My routines", Risk: mcp.Read,
		Description: "The person's routines: what each one is for (group, filter, description), what it does with a message (agent, done, ignore, snooze or task), and whether it is on. Look here before making one, so you do not make it twice.",
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			var out struct {
				Routines []struct {
					ID, Name, Space, Issue, Description, Match, Action, AgentTitle, Instruction string
					SnoozeHours                                                                 int
					Enabled                                                                     bool
				} `json:"routines"`
			}
			if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/routines", nil, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: fmt.Sprintf("%d routine(s)", len(out.Routines)), Data: out.Routines}, nil
		},
	})
	r.Add(&mcp.Tool{
		Name: "routine_save", Title: "Create or change a routine", Risk: mcp.Change,
		Description: "Create a routine (or change one, with id): a standing rule for a kind of message. It applies to a message that fits ALL of what is set: group (space, and optionally issue), match (a filter like from:name@company.com, subject:\"invoice\" or in:#ops) and description (the kind of message, in words). Set at least one. action is what it does: agent (hand it to an agent, needs agent_session from sessions_list and an instruction), done, ignore, snooze (needs snooze_hours) or task. With only a match filter no AI is asked: it is a plain rule.",
		Params: []mcp.Param{
			str("id", "the routine to change; empty makes a new one", false),
			str("name", "a short name (made from the rest when empty)", false),
			str("space", "the group it is for (as in the Inbox's groups)", false),
			str("issue", "the sub-group", false),
			str("match", "a filter, e.g. from:name@company.com", false),
			str("description", "the kind of message, in words", false),
			str("action", "agent (default), done, ignore, snooze or task", false),
			str("agent_session", "for agent: the agent's session id (from sessions_list)", false),
			str("instruction", "for agent: what it should do with the message, in full", false),
			{Name: "snooze_hours", Type: "number", Description: "for snooze: how many hours"},
			{Name: "enabled", Type: "boolean", Description: "on (default true)"},
		},
		Summary: func(a map[string]any) string {
			what := strings.TrimSpace(mcp.Str(a, "name"))
			if what == "" {
				what = strings.TrimSpace(strings.Join([]string{mcp.Str(a, "space"), mcp.Str(a, "match"), mcp.Str(a, "description")}, " "))
			}
			act := mcp.Str(a, "action")
			if act == "" {
				act = "agent"
			}
			return "Routine (" + act + "): " + clip(what, 140)
		},
		Run: func(ctx context.Context, a map[string]any) (mcp.Result, error) {
			body := map[string]any{
				"id": mcp.Str(a, "id"), "name": mcp.Str(a, "name"), "space": mcp.Str(a, "space"), "issue": mcp.Str(a, "issue"),
				"match": mcp.Str(a, "match"), "description": mcp.Str(a, "description"), "action": mcp.Str(a, "action"),
				"agentSession": mcp.Str(a, "agent_session"), "instruction": mcp.Str(a, "instruction"),
				"enabled": mcp.Bool(a, "enabled", true),
			}
			if h, ok := a["snooze_hours"].(float64); ok {
				body["snoozeHours"] = int(h)
			}
			if body["id"] == "" {
				delete(body, "id")
			}
			var out struct {
				Routine store.Routine `json:"routine"`
			}
			if err := s.routeJSON(ctx, http.MethodPut, "/api/v1/routines", body, &out); err != nil {
				return mcp.Result{}, err
			}
			return mcp.Result{Text: "Saved the routine \"" + out.Routine.Name + "\" (" + out.Routine.Action + ").", Data: map[string]string{"id": out.Routine.ID}}, nil
		},
	})
	return r
}

// connOfID is the connection an item id belongs to ("gmail-thread-x~2" → "gmail~2").
func connOfID(id string) string {
	kind := id
	if i := strings.Index(id, "-"); i >= 0 {
		kind = id[:i]
	}
	if i := strings.LastIndex(id, "~"); i >= 0 {
		return kind + id[i:]
	}
	return kind
}

// draftWhere names the mailbox a draft went to, for the confirmation line.
func draftWhere(account, kind string) string {
	name := map[string]string{"gmail": "Gmail", "outlook": "Outlook"}[kind]
	switch {
	case name != "" && account != "":
		return name + " (" + account + ")"
	case name != "":
		return name
	case account != "":
		return account
	}
	return "your mail account"
}
