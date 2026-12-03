package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func TestTriageRulesOfferActAndBackground(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail"})
	mail := func(id string) store.InboxItem {
		return store.InboxItem{ID: id, Title: "Digest " + id, Sender: "News", ExternalID: id + "-m", FullContent: "--- d ---\nFrom: News <digest@news.example>\n\nhello", SourceTime: time.Now()}
	}
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{mail("gmail-thread-1"), mail("gmail-thread-2"), mail("gmail-thread-3")}, true)
	old := runAssistant
	runAssistant = func(_ context.Context, _, p string) (assistantRun, error) {
		var out []string
		for _, line := range strings.Split(p, "\n") {
			if id, ok := strings.CutPrefix(line, "=== id: "); ok {
				out = append(out, fmt.Sprintf(`{"id":%q,"ask":"News: a digest","urgency":"low","forMe":false,"suggestion":"done","reason":"FYI"}`, id))
			}
		}
		return assistantRun{Text: "[" + strings.Join(out, ",") + "]"}, nil
	}
	defer func() { runAssistant = old }()
	// Background triage reads all three (no client involved).
	srv.backgroundTriage(ctx)
	kept, _ := srv.Store.InboxTriageAll(ctx)
	if len(kept) != 3 {
		t.Fatalf("background read %d", len(kept))
	}
	// Accept "done" three times: a rule is offered for that sender's address.
	for _, id := range []string{"gmail-thread-1", "gmail-thread-2", "gmail-thread-3"} {
		do(handler, "POST", "/api/v1/inbox/items/"+id+"/triage", token, `{"decision":"accepted"}`)
	}
	var state struct {
		Enabled bool
		Rules   []triageRule
		Offers  []ruleOffer
	}
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox/triage/rules", token, "").Body.Bytes(), &state)
	if !state.Enabled || len(state.Offers) != 1 || state.Offers[0].Match != "from:digest@news.example" || state.Offers[0].Action != "done" || state.Offers[0].Count != 3 {
		t.Fatalf("offers: %+v", state)
	}
	// "Make it a rule" makes a ROUTINE with that filter and action; there is no separate rule any more.
	var made struct{ Routine store.Routine }
	r := do(handler, "POST", "/api/v1/inbox/triage/rules", token, `{"match":"from:digest@news.example","action":"done"}`)
	if r.Code != http.StatusOK {
		t.Fatalf("add rule: %d %s", r.Code, r.Body.String())
	}
	_ = json.Unmarshal(r.Body.Bytes(), &made)
	if made.Routine.ID == "" || made.Routine.Match != "from:digest@news.example" || made.Routine.Action != store.RoutineDone || !made.Routine.Enabled {
		t.Fatalf("not a routine: %+v", made.Routine)
	}
	// The same offer accepted twice is the one routine, and the offer is gone.
	_ = json.Unmarshal(do(handler, "POST", "/api/v1/inbox/triage/rules", token, `{"match":"from:digest@news.example","action":"done"}`).Body.Bytes(), &made)
	if rs, _ := srv.Store.Routines(ctx); len(rs) != 1 {
		t.Fatalf("a second accept made %d routines", len(rs))
	}
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox/triage/rules", token, "").Body.Bytes(), &state)
	if len(state.Offers) != 0 || len(state.Rules) != 0 {
		t.Fatalf("after: %+v", state)
	}
	// A new mail from them is done when the routines sweep, and says so on the message.
	time.Sleep(3 * time.Millisecond)
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{mail("gmail-thread-4")}, true)
	srv.backgroundTriage(ctx)
	srv.sweepRoutines(ctx)
	it, _ := srv.Store.InboxItem(ctx, "gmail-thread-4")
	kept, _ = srv.Store.InboxTriageAll(ctx)
	if it.Status != store.InboxDone || !strings.Contains(kept["gmail-thread-4"].Auto, "by your routine") {
		t.Fatalf("routine did not act: %s %+v", it.Status, kept["gmail-thread-4"])
	}
	// Handover offers need an agent; bad actions are refused.
	if r := do(handler, "POST", "/api/v1/inbox/triage/rules", token, `{"match":"from:x.com","action":"handover"}`); r.Code != http.StatusBadRequest {
		t.Errorf("handover without agent: %d", r.Code)
	}
	if r := do(handler, "POST", "/api/v1/inbox/triage/rules", token, `{"match":"from:x.com","action":"reply"}`); r.Code != http.StatusBadRequest {
		t.Errorf("reply rule: %d", r.Code)
	}
	// Off: background triage does nothing.
	do(handler, "PUT", "/api/v1/inbox/triage/settings", token, `{"enabled":false}`)
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{mail("gmail-thread-5")}, false)
	srv.backgroundTriage(ctx)
	kept, _ = srv.Store.InboxTriageAll(ctx)
	if kept["gmail-thread-5"] != nil {
		t.Error("triaged while off")
	}
	// Remove it: it is a routine like any other.
	do(handler, "DELETE", "/api/v1/routines/"+made.Routine.ID, token, "")
	if rs, _ := srv.Store.Routines(ctx); len(rs) != 0 {
		t.Errorf("routine not deleted: %+v", rs)
	}
}

// A company's many addresses are not "mail like this": the offer is per address.
func TestRuleOfferIsPerSenderAddressNotDomain(t *testing.T) {
	mk := func(from string) *store.InboxItem {
		return &store.InboxItem{Source: "gmail", FullContent: "--- d ---\nFrom: " + from + "\n\nhi"}
	}
	for from, want := range map[string]string{
		"OneMoney Alerts <alerts@onemoney.in>": "from:alerts@onemoney.in",
		"alerts@onemoney.in":                   "from:alerts@onemoney.in",
		"Priya <Priya@OneMoney.in>":            "from:priya@onemoney.in",
		"Jane <jane@gmail.com>":                "from:jane@gmail.com",
		"no address here":                      "",
	} {
		if got := ruleMatchFor(mk(from)); got != want {
			t.Errorf("%q: %q, want %q", from, got, want)
		}
	}
	if a, b := ruleMatchFor(mk("A <alerts@onemoney.in>")), ruleMatchFor(mk("B <invoices@onemoney.in>")); a == b {
		t.Errorf("two senders at one domain must not share a rule: %q", a)
	}
}
