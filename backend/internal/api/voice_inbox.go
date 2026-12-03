package api

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
	"github.com/bhargava/equal-work-manager/backend/internal/voice"
)

// voiceInboxEnabled: the inbox tools are offered only on the admin-only server inbox, to a super_admin.
func (s *Server) voiceInboxEnabled(ctx context.Context) bool {
	return s.Inbox != nil && s.Inbox.AdminOnly && !s.inboxHiddenFor(ctx)
}

var voiceInboxToolNames = map[string]bool{"inbox_summary": true, "inbox_search": true, "inbox_read": true}

func voiceInboxFunctions() []voice.FunctionDecl {
	fns := []voice.FunctionDecl{
		{Name: "inbox_summary", Description: "The user's shared inbox (Gmail, Outlook, Slack, Teams, WhatsApp, Freshdesk): unread and needs-reply counts per source and the top items by priority. Read only. Call for 'my mails', 'my inbox', 'any messages'.",
			Parameters: objParam(map[string]any{})},
		{Name: "inbox_search", Description: "Search the user's inbox by sender, subject, source or words in the message. Read only.",
			Parameters: objParam(map[string]any{"query": strParam("Words to look for, e.g. a sender name, a subject or 'slack'.")}, "query")},
		{Name: "inbox_read", Description: "Read one inbox item in full (summary and trimmed body). Read only. Use the id from inbox_summary or inbox_search.",
			Parameters: objParam(map[string]any{"id": strParam("The inbox item id.")}, "id")},
	}
	for i := range fns {
		fns[i].Behavior = "NON_BLOCKING"
	}
	return fns
}

const voiceInboxPrompt = `

Inbox: you can read the user's shared inbox (mail, Slack, Teams, WhatsApp, Freshdesk). When they ask about their mails, inbox, messages or who wrote to them, call inbox_summary, inbox_search or inbox_read. Never say you have no access to their inbox. Read out sender, source and the gist, not the whole text.`

var voiceInboxPriorityRank = map[string]int{"urgent": 0, "critical": 0, "high": 1, "medium": 2, "normal": 2, "low": 3}

func voiceInboxRank(p string) int {
	if r, ok := voiceInboxPriorityRank[strings.ToLower(p)]; ok {
		return r
	}
	return 2
}

func voiceInboxAge(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%d days ago", int(d.Hours()/24))
	}
}

func voiceInboxTrim(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func voiceInboxRow(it *store.InboxItem) map[string]any {
	return map[string]any{
		"id": it.ID, "source": it.Source, "sender": it.Sender, "subject": it.Title,
		"summary": voiceInboxTrim(it.Summary, 160), "priority": it.Priority,
		"status": it.Status, "unread": !it.Read, "age": voiceInboxAge(it.SourceTime),
	}
}

func (s *Server) voiceInboxTool(ctx context.Context, name string, args map[string]any) map[string]any {
	if !s.voiceInboxEnabled(ctx) {
		return map[string]any{"error": "The inbox is not available to this user."}
	}
	str := func(k string) string { v, _ := args[k].(string); return strings.TrimSpace(v) }
	switch name {
	case "inbox_read":
		it, err := s.Store.InboxItem(ctx, str("id"))
		if err != nil || it == nil {
			return map[string]any{"note": "No inbox item with that id."}
		}
		out := voiceInboxRow(it)
		if sm, err := s.Store.InboxSummaryFor(ctx, it.ID); err == nil && sm != nil && sm.Text != "" {
			out["summary"] = voiceInboxTrim(sm.Text, 600)
		}
		body := it.FullContent
		if body == "" {
			body = it.Summary
		}
		out["body"] = voiceInboxTrim(body, 1500)
		return out
	}

	items, err := s.Store.InboxItems(ctx)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	byPriority := func(xs []*store.InboxItem) {
		sort.SliceStable(xs, func(i, j int) bool {
			if a, b := voiceInboxRank(xs[i].Priority), voiceInboxRank(xs[j].Priority); a != b {
				return a < b
			}
			return xs[i].SourceTime.After(xs[j].SourceTime)
		})
	}
	rows := func(xs []*store.InboxItem, n int) []map[string]any {
		out := []map[string]any{}
		for i, it := range xs {
			if i == n {
				break
			}
			out = append(out, voiceInboxRow(it))
		}
		return out
	}

	switch name {
	case "inbox_summary":
		type counts struct {
			Unread     int `json:"unread"`
			NeedsReply int `json:"needsReply"`
		}
		perSource := map[string]*counts{}
		var pending []*store.InboxItem
		for _, it := range items {
			if it.Status != store.InboxPending {
				continue
			}
			c := perSource[it.Source]
			if c == nil {
				c = &counts{}
				perSource[it.Source] = c
			}
			c.NeedsReply++
			if !it.Read {
				c.Unread++
			}
			pending = append(pending, it)
		}
		byPriority(pending)
		if len(pending) == 0 {
			return map[string]any{"note": "The inbox is clear: nothing waits for a reply.", "sources": perSource}
		}
		return map[string]any{"sources": perSource, "needsReply": len(pending), "top": rows(pending, 8)}
	case "inbox_search":
		words := strings.Fields(strings.ToLower(str("query")))
		if len(words) == 0 {
			return map[string]any{"error": "Say what to search for."}
		}
		type scored struct {
			it    *store.InboxItem
			score int
		}
		var hits []scored
		for _, it := range items {
			hay := strings.ToLower(strings.Join([]string{it.Source, it.Sender, it.Title, it.Summary, it.Channel, it.FullContent}, " "))
			n := 0
			for _, w := range words {
				if strings.Contains(hay, w) {
					n++
				}
			}
			if n > 0 {
				hits = append(hits, scored{it, n})
			}
		}
		sort.SliceStable(hits, func(i, j int) bool {
			if hits[i].score != hits[j].score {
				return hits[i].score > hits[j].score
			}
			return hits[i].it.SourceTime.After(hits[j].it.SourceTime)
		})
		var found []*store.InboxItem
		for _, h := range hits {
			found = append(found, h.it)
		}
		if len(found) == 0 {
			return map[string]any{"results": []map[string]any{}, "note": "Nothing in the inbox matches."}
		}
		return map[string]any{"results": rows(found, 8), "total": len(found)}
	}
	return map[string]any{"error": "unknown inbox tool " + name}
}
