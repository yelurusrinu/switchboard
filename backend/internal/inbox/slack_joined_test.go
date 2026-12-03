package inbox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Slack's search covers public channels you never joined: their @channel
// and mentions are left out; channels you are in still count.
func TestSlackOnlyJoinedChannels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := map[string]any{"ok": true}
		switch strings.TrimPrefix(r.URL.Path, "/") {
		case "auth.test":
			reply["url"], reply["user"] = "https://acme.slack.com/", "me"
		case "users.conversations":
			reply["channels"] = []map[string]any{{"id": "CIN"}}
		case "search.messages":
			q := r.URL.Query().Get("query")
			matches := []map[string]any{}
			if strings.HasPrefix(q, "<@UME>") {
				matches = []map[string]any{
					{"user": "UJ", "text": "<@UME> in mine", "ts": "500.0", "channel": map[string]any{"id": "CIN", "name": "mine"}},
					{"user": "UJ", "text": "<@UME> in theirs", "ts": "510.0", "channel": map[string]any{"id": "COUT", "name": "theirs"}},
				}
			}
			if strings.HasPrefix(q, "<!channel>") {
				matches = []map[string]any{{"user": "UK", "text": "<!channel> all hands", "ts": "900.0", "channel": map[string]any{"id": "COUT", "name": "general-announcements"}}}
			}
			reply["messages"] = map[string]any{"paging": map[string]int{"pages": 1}, "matches": matches}
		case "conversations.replies":
			reply["messages"] = []map[string]any{}
		}
		_ = json.NewEncoder(w).Encode(reply)
	}))
	defer srv.Close()
	s := &Slack{Base: srv.URL, UserID: "UME", NoDMs: true, Token: func() (Tokens, error) { return Tokens{AccessToken: "xoxp"}, nil }}
	items, _, err := s.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, it := range items {
		ids[it.ID] = true
	}
	if !ids["slack-500.0-CIN"] {
		t.Errorf("mention in a joined channel is missing: %v", ids)
	}
	if ids["slack-510.0-COUT"] || ids["slack-900.0-COUT"] {
		t.Errorf("items from a channel you are not in: %v", ids)
	}
}
