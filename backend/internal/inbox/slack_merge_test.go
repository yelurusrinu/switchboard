package inbox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
)

// A thread is one item. Slack's search often returns a reply WITHOUT its
// thread_ts, so the reply used to become an item of its own (id from the
// reply's time) whose text was the whole thread again: two cards for one
// conversation. The reply must join the item of the thread's first message.
func slackThreadServer(replyHasThreadTS bool) *httptest.Server {
	root := map[string]any{"user": "UJ", "text": "<@UME> issue 550, should we approve?", "ts": "100.0", "thread_ts": "100.0", "reply_count": 2}
	mid := map[string]any{"user": "UK", "text": "no, ops sends it to L1", "ts": "150.0", "thread_ts": "100.0"}
	reply := map[string]any{"user": "UJ", "text": "<@UME> This is a gap then", "ts": "200.0", "thread_ts": "100.0"}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := map[string]any{"ok": true}
		switch strings.TrimPrefix(r.URL.Path, "/") {
		case "auth.test":
			out["url"], out["user"] = "https://acme.slack.com/", "me"
		case "users.conversations":
			out["channels"] = []map[string]any{{"id": "CIN"}}
		case "search.messages":
			matches := []map[string]any{}
			if strings.HasPrefix(r.URL.Query().Get("query"), "<@UME>") {
				rm := map[string]any{"user": "UJ", "text": reply["text"], "ts": "200.0", "channel": map[string]any{"id": "CIN", "name": "sol"}}
				if replyHasThreadTS {
					rm["thread_ts"] = "100.0"
				}
				matches = []map[string]any{
					rm,
					{"user": "UJ", "text": root["text"], "ts": "100.0", "thread_ts": "100.0", "channel": map[string]any{"id": "CIN", "name": "sol"}},
				}
			}
			out["messages"] = map[string]any{"paging": map[string]int{"pages": 1}, "matches": matches}
		case "conversations.replies":
			// Asked for the reply's own time, Slack answers with the whole thread.
			out["messages"] = []map[string]any{root, mid, reply}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
}

func TestSlackReplyJoinsItsThread(t *testing.T) {
	for _, withTS := range []bool{false, true} {
		srv := slackThreadServer(withTS)
		s := &Slack{Base: srv.URL, UserID: "UME", NoDMs: true, Token: func() (Tokens, error) { return Tokens{AccessToken: "xoxp"}, nil }}
		items, _, err := s.Fetch(context.Background())
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, it := range items {
			ids = append(ids, it.ID)
		}
		sort.Strings(ids)
		if len(items) != 1 || items[0].ID != "slack-100.0-CIN" {
			t.Fatalf("thread_ts on the match=%v: want one item slack-100.0-CIN, got %v", withTS, ids)
		}
		it := items[0]
		if !strings.Contains(it.FullContent, "This is a gap then") || !strings.Contains(it.FullContent, "issue 550") {
			t.Errorf("the merged item should hold the whole thread: %q", it.FullContent)
		}
		if !strings.Contains(it.Title, "issue 550") || strings.Contains(it.Title, "gap") {
			t.Errorf("the title should be the thread's first message, got %q", it.Title)
		}
		if it.ExternalID != "200.0" {
			t.Errorf("the item should be as new as the latest message, got %q", it.ExternalID)
		}
	}
}

// In a watched channel, a reply that was also sent to the channel
// (thread_broadcast) shows up in the channel's history as its own message.
// It still belongs to its thread: one item, under the first message.
func TestSlackWatchedBroadcastReplyJoinsThread(t *testing.T) {
	root := map[string]any{"user": "UJ", "text": "can someone look at 550?", "ts": "100.0", "thread_ts": "100.0", "reply_count": 1}
	bcast := map[string]any{"user": "UK", "text": "looking now", "ts": "200.0", "thread_ts": "100.0", "subtype": "thread_broadcast"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := map[string]any{"ok": true}
		switch strings.TrimPrefix(r.URL.Path, "/") {
		case "auth.test":
			out["url"], out["user"] = "https://acme.slack.com/", "me"
		case "users.conversations":
			out["channels"] = []map[string]any{{"id": "CW"}}
		case "conversations.history":
			out["messages"] = []map[string]any{bcast, root}
		case "conversations.replies":
			out["messages"] = []map[string]any{root, bcast}
		case "search.messages":
			out["messages"] = map[string]any{"paging": map[string]int{"pages": 1}, "matches": []map[string]any{}}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()
	s := &Slack{Base: srv.URL, UserID: "UME", NoDMs: true, NoMentions: true, NoGroupMentions: true, Channels: []string{"CW"},
		Token: func() (Tokens, error) { return Tokens{AccessToken: "xoxp"}, nil }}
	items, _, err := s.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "slack-100.0-CW" {
		var ids []string
		for _, it := range items {
			ids = append(ids, it.ID)
		}
		t.Fatalf("want one item slack-100.0-CW, got %v", ids)
	}
	if items[0].ExternalID != "200.0" || !strings.Contains(items[0].FullContent, "looking now") {
		t.Errorf("the item should carry the whole thread, newest 200.0: %q %q", items[0].ExternalID, items[0].FullContent)
	}
}
