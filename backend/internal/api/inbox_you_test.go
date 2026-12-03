package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// "Your rules keep N messages out of this tab": each hidden waiting message is counted under the ONE tab
// it would have been in (You, else Mentions, else Other), so the three numbers add up to what is hidden.
// A greeting that also has you in To is counted once, under You.
func TestHiddenCountsPutEachMessageInOneTab(t *testing.T) {
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "bhargava@equal.in"})
	_ = srv.Store.PutInboxSettings(ctx, "gmail", store.InboxSettings{Muted: []string{"from:noisy@hdfc.bank.in"}})
	mail := func(id, body string) store.InboxItem {
		return store.InboxItem{ID: id, Title: id, Sender: "Noisy", ExternalID: id, SourceTime: time.Now(), Status: store.InboxPending,
			FullContent: "--- d ---\nFrom: Noisy <noisy@hdfc.bank.in>\nTo: Bhargava <bhargava@equal.in>\n\n" + body}
	}
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{
		mail("gmail-thread-greets", "Classification - Internal\n\nDear Bhargava,\n\nplease check"),
		mail("gmail-thread-named", "Hello all,\n\nPlease ask Bhargava to check"),
		{ID: "gmail-thread-neither", Title: "n", Sender: "Noisy", ExternalID: "n", SourceTime: time.Now(), Status: store.InboxPending,
			FullContent: "--- d ---\nFrom: Noisy <noisy@hdfc.bank.in>\nTo: list@equal.in\n\nHello team"},
	}, true)

	res := do(h, "GET", "/api/v1/inbox", "", "")
	var out struct {
		Hidden map[string]int `json:"hidden"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil || res.Code != 200 {
		t.Fatalf("%d %v %s", res.Code, err, res.Body.String())
	}
	if out.Hidden["you"] != 1 || out.Hidden["mentions"] != 1 || out.Hidden["other"] != 1 {
		t.Fatalf("hidden by tab: %v (want one each: a greeting is counted under You only)", out.Hidden)
	}
	// For you is You and Mentions, so a message hidden under either is hidden from it, once.
	if out.Hidden["foryou"] != 2 {
		t.Fatalf("hidden from For you: %v (want 2: the greeting and the named one)", out.Hidden)
	}
}
