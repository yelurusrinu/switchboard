package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// A thread of two earlier emails, a fake Gmail that records what is sent, and an inbox item for it.
func trailRig(t *testing.T) (http.Handler, *[]string, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var sent []string
	msg := func(id, from, text string, at int) map[string]any {
		return map[string]any{
			"id": id, "threadId": "T9", "labelIds": []string{"INBOX"}, "internalDate": "17900000" + string(rune('0'+at)) + "0000", "snippet": text,
			"payload": map[string]any{
				"mimeType": "text/plain", "body": map[string]any{"data": base64.URLEncoding.EncodeToString([]byte(text))},
				"headers": []map[string]string{{"name": "From", "value": from}, {"name": "To", "value": "Me <me@x.in>"}, {"name": "Subject", "value": "Quote"}, {"name": "Date", "value": "Mon, 26 Oct 2026 17:30:45 +0530"}, {"name": "Message-ID", "value": "<" + id + "@x>"}},
			},
		}
	}
	gm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/threads/T9"):
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": []map[string]any{
				msg("a1", "Asha <asha@client.example>", "Can you share the price list?", 1),
				msg("a2", "Me <me@x.in>", "Sent it yesterday.", 2),
				msg("a3", "Asha <asha@client.example>", "Thanks, one question on the discount.", 3),
			}})
		case strings.HasSuffix(r.URL.Path, "/messages/send"):
			b, _ := io.ReadAll(r.Body)
			var p struct {
				Raw string `json:"raw"`
			}
			_ = json.Unmarshal(b, &p)
			raw, _ := base64.RawURLEncoding.DecodeString(p.Raw)
			mu.Lock()
			sent = append(sent, string(raw))
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "s"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	t.Cleanup(gm.Close)
	inbox.SetGmailBaseForTest(gm.URL)
	t.Cleanup(func() { inbox.SetGmailBaseForTest("") })
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@x.in"})
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "tok", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-T9", Title: "Quote", Sender: "Asha", ExternalID: "a3", SourceTime: time.Now()}}, true)
	return h, &sent, &mu
}

func TestTrailRouteShowsWhatAReplyWouldCarry(t *testing.T) {
	h, _, _ := trailRig(t)
	res := do(h, "GET", "/api/v1/inbox/items/gmail-thread-T9/trail", "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	var got struct {
		Supported bool `json:"supported"`
		Messages  []struct{ Lead, Text string }
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Supported || len(got.Messages) != 3 {
		t.Fatalf("want 3 earlier emails, got %+v", got)
	}
	// Newest first, with who wrote it.
	if !strings.Contains(got.Messages[0].Text, "one question on the discount") || !strings.Contains(got.Messages[2].Text, "price list") || !strings.Contains(got.Messages[0].Lead, "Asha") {
		t.Errorf("order or lead wrong: %+v", got.Messages)
	}
	// A chat item has no mail trail to show.
	res = do(h, "GET", "/api/v1/inbox/items/slack-dm-D1/trail", "", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"supported":false`) {
		t.Errorf("a chat item: %d %s", res.Code, res.Body.String())
	}
}

func TestReplySendsTheTrailUnlessTheyChoseNotTo(t *testing.T) {
	h, sent, mu := trailRig(t)
	// Default: with the trail.
	if res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-T9/reply", "", `{"text":"The discount is 10%."}`); res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	// Chosen: without it.
	if res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-T9/reply", "", `{"text":"The discount is 10%.","noTrail":true}`); res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*sent) != 2 {
		t.Fatalf("want 2 sends, got %d", len(*sent))
	}
	with, without := (*sent)[0], (*sent)[1]
	if !strings.Contains(with, "wrote:") || !strings.Contains(with, "> Thanks, one question on the discount.") || !strings.Contains(with, "> Can you share the price list?") {
		t.Errorf("the default reply lacks the trail:\n%s", with)
	}
	if strings.Contains(without, "wrote:") || strings.Contains(without, "price list") || !strings.Contains(without, "The discount is 10%.") {
		t.Errorf("a reply sent without the trail carried it (or lost its text):\n%s", without)
	}
}

// A reply held for the undo window keeps the choice made when it was written, not a later default.
func TestHeldReplyKeepsTheTrailChoice(t *testing.T) {
	old := undoWindow
	undoWindow = 100 * time.Millisecond
	t.Cleanup(func() { undoWindow = old })
	h, sent, mu := trailRig(t)
	if res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-T9/reply", "", `{"text":"Held without a trail.","noTrail":true,"undo":true}`); res.Code != http.StatusAccepted {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(*sent)
		mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*sent) != 1 || strings.Contains((*sent)[0], "wrote:") || !strings.Contains((*sent)[0], "Held without a trail.") {
		t.Fatalf("the held reply lost the choice: %v", *sent)
	}
}
