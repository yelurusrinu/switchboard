package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func actionsServer(t *testing.T) (*Server, http.Handler, string) {
	t.Helper()
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@equal.in"})
	var items []store.InboxItem
	for i, title := range []string{
		"Re: Ripple Hire || ATS || RITM7699541- 238777",
		"Re: RITM7669572 - Please clear Onboarding or share pendency",
		"Documents pendency West 2",
		"Lunch on Friday",
	} {
		body := "--- Tue, 06 Oct 2026 ---\nFrom: Support <support@ripplehire.com>\n\nKindly check the document pendency status for the candidates."
		if i == 3 {
			body = "--- Tue ---\nFrom: Priya <priya@equal.in>\n\nShall we get lunch?"
		}
		items = append(items, store.InboxItem{ID: "gmail-thread-a" + string(rune('0'+i)), Source: "gmail", Title: title, Sender: "Support", FullContent: body})
	}
	if _, _, err := srv.Store.UpsertInboxItems(ctx, "gmail", items, true); err != nil {
		t.Fatal(err)
	}
	return srv, handler, token
}

// Doing the same thing by hand three times (on three messages) offers it as
// an action, named from a word the messages share; saving it closes the
// suggestion, and it then fits the messages that mention that word.
func TestCustomActionSuggestedAfterThreeTimes(t *testing.T) {
	_, handler, token := actionsServer(t)
	observe := func(item string) map[string]any {
		res := do(handler, http.MethodPost, "/api/v1/inbox/actions/observe", token,
			`{"itemId":"`+item+`","mode":"reply","addTo":["Simon John S <simon@equal.in>"],"addCc":["dhoorjati@equal.in","Sarath@equal.in"],"text":"Hi Simon, please check and respond."}`)
		if res.Code != http.StatusOK {
			t.Fatalf("observe: %d %s", res.Code, res.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(res.Body.Bytes(), &out)
		return out
	}
	if out := observe("gmail-thread-a0"); out["suggestion"] != nil {
		t.Fatal("suggested after one")
	}
	// The same message twice still counts once.
	if out := observe("gmail-thread-a0"); out["suggestion"] != nil {
		t.Fatal("suggested after the same message twice")
	}
	observe("gmail-thread-a1")
	out := observe("gmail-thread-a2")
	sg, _ := out["suggestion"].(map[string]any)
	if sg == nil {
		t.Fatalf("no suggestion after three: %v", out)
	}
	kw, _ := sg["keywords"].([]any)
	if len(kw) == 0 || !strings.Contains(strings.ToLower(sg["name"].(string)), "pendency") && !containsAny(kw, "pendency") {
		t.Fatalf("keywords should include pendency: %v (name %v)", kw, sg["name"])
	}

	// Save it (as the dialog would, with the user's name for it).
	res := do(handler, http.MethodPost, "/api/v1/inbox/actions", token,
		`{"name":"Document pendency","mode":"reply","addTo":["simon@equal.in"],"addCc":["dhoorjati@equal.in","sarath@equal.in"],"text":"Ask Simon to check and respond","generate":true,"keywords":["pendency"],"sig":"`+sg["sig"].(string)+`"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("save: %d %s", res.Code, res.Body.String())
	}
	var saved store.InboxCustomAction
	_ = json.Unmarshal(res.Body.Bytes(), &saved)

	res = do(handler, http.MethodGet, "/api/v1/inbox/actions?item=gmail-thread-a0", token, "")
	var list struct {
		Actions     []store.InboxCustomAction     `json:"actions"`
		Suggestions []store.InboxActionSuggestion `json:"suggestions"`
		Matching    []string                      `json:"matching"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &list)
	if len(list.Actions) != 1 || len(list.Suggestions) != 0 {
		t.Fatalf("after saving: %d actions, %d suggestions", len(list.Actions), len(list.Suggestions))
	}
	if len(list.Matching) != 1 || list.Matching[0] != saved.ID {
		t.Fatalf("should fit the pendency mail: %v", list.Matching)
	}
	res = do(handler, http.MethodGet, "/api/v1/inbox/actions?item=gmail-thread-a3", token, "")
	_ = json.Unmarshal(res.Body.Bytes(), &list)
	if len(list.Matching) != 0 {
		t.Fatalf("should not fit the lunch mail: %v", list.Matching)
	}

}

func containsAny(l []any, want string) bool {
	for _, x := range l {
		if s, _ := x.(string); s == want {
			return true
		}
	}
	return false
}

// "Not now" on a suggestion: it is not offered again, even after more sends.
func TestCustomActionSuggestionDismissed(t *testing.T) {
	_, handler, token := actionsServer(t)
	for _, id := range []string{"gmail-thread-a0", "gmail-thread-a1", "gmail-thread-a2"} {
		do(handler, http.MethodPost, "/api/v1/inbox/actions/observe", token, `{"itemId":"`+id+`","mode":"forward","addTo":["ops@equal.in"]}`)
	}
	res := do(handler, http.MethodGet, "/api/v1/inbox/actions", token, "")
	var list struct {
		Suggestions []store.InboxActionSuggestion `json:"suggestions"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &list)
	if len(list.Suggestions) != 1 {
		t.Fatalf("want one suggestion, got %d", len(list.Suggestions))
	}
	do(handler, http.MethodPost, "/api/v1/inbox/actions/dismiss", token, `{"sig":"`+list.Suggestions[0].Sig+`"}`)
	do(handler, http.MethodPost, "/api/v1/inbox/actions/observe", token, `{"itemId":"gmail-thread-a3","mode":"forward","addTo":["ops@equal.in"]}`)
	res = do(handler, http.MethodGet, "/api/v1/inbox/actions", token, "")
	_ = json.Unmarshal(res.Body.Bytes(), &list)
	if len(list.Suggestions) != 0 {
		t.Fatalf("dismissed suggestion came back: %+v", list.Suggestions)
	}
}

// Bad input is refused with a plain message; delete removes it.
func TestCustomActionValidationAndDelete(t *testing.T) {
	_, handler, token := actionsServer(t)
	for body, want := range map[string]string{
		`{"name":"","addTo":["a@b.co"]}`:                  "short name",
		`{"name":"X","addTo":["not an address"]}`:         "Not an email",
		`{"name":"X","mode":"forward"}`:                   "forward to",
		`{"name":"X","generate":true,"addTo":["a@b.co"]}`: "draft should say",
		`{"name":"X","mode":"delete","addTo":["a@b.co"]}`: "replies or forwards",
	} {
		res := do(handler, http.MethodPost, "/api/v1/inbox/actions", token, body)
		if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), want) {
			t.Fatalf("%s: %d %s", body, res.Code, res.Body.String())
		}
	}
	res := do(handler, http.MethodPost, "/api/v1/inbox/actions", token, `{"name":"Loop in ops","addCc":["ops@equal.in, ops@equal.in"],"text":"Looping in ops."}`)
	var a store.InboxCustomAction
	_ = json.Unmarshal(res.Body.Bytes(), &a)
	if a.ID == "" || len(a.AddCc) != 1 || a.Mode != "reply" {
		t.Fatalf("saved: %+v", a)
	}
	if res := do(handler, http.MethodPost, "/api/v1/inbox/actions", token, `{"name":"loop in OPS","addCc":["x@y.co"]}`); res.Code != http.StatusBadRequest {
		t.Fatalf("duplicate name allowed: %d", res.Code)
	}
	if res := do(handler, http.MethodDelete, "/api/v1/inbox/actions/"+a.ID, token, ""); res.Code != http.StatusOK {
		t.Fatalf("delete: %d", res.Code)
	}
	if res := do(handler, http.MethodDelete, "/api/v1/inbox/actions/"+a.ID, token, ""); res.Code != http.StatusNotFound {
		t.Fatalf("delete twice: %d", res.Code)
	}
}

// Deleting a saved action does not block its suggestion for good: the old
// repeats go with it, and three new ones offer it again.
func TestCustomActionDeletedCanBeSuggestedAgain(t *testing.T) {
	_, handler, token := actionsServer(t)
	observe := func(id string) {
		do(handler, http.MethodPost, "/api/v1/inbox/actions/observe", token, `{"itemId":"`+id+`","mode":"reply","addTo":["simon@equal.in"],"addCc":["dhoorjati@equal.in"]}`)
	}
	suggestions := func() int {
		var l struct {
			Suggestions []store.InboxActionSuggestion `json:"suggestions"`
		}
		_ = json.Unmarshal(do(handler, http.MethodGet, "/api/v1/inbox/actions", token, "").Body.Bytes(), &l)
		return len(l.Suggestions)
	}
	for _, id := range []string{"gmail-thread-a0", "gmail-thread-a1", "gmail-thread-a2"} {
		observe(id)
	}
	res := do(handler, http.MethodPost, "/api/v1/inbox/actions", token, `{"name":"Pendency","addTo":["simon@equal.in"],"addCc":["dhoorjati@equal.in"],"text":"Please check"}`)
	var a store.InboxCustomAction
	_ = json.Unmarshal(res.Body.Bytes(), &a)
	if n := suggestions(); n != 0 {
		t.Fatalf("saved, but still suggested: %d", n)
	}
	do(handler, http.MethodDelete, "/api/v1/inbox/actions/"+a.ID, token, "")
	if n := suggestions(); n != 0 {
		t.Fatalf("old repeats brought it straight back: %d", n)
	}
	for _, id := range []string{"gmail-thread-a0", "gmail-thread-a1", "gmail-thread-a3"} {
		observe(id)
	}
	if n := suggestions(); n != 1 {
		t.Fatalf("three new repeats should offer it again, got %d", n)
	}
}

// The words a suggestion is named from come from what the other side wrote:
// not headers, addresses, or your own earlier reply on the thread.
func TestLatestMessageSkipsHeadersAndYou(t *testing.T) {
	full := "--- Tue, 6 Oct 2026 ---\nFrom: Support <support@ripplehire.com>\nTo: swapnali@hdfc.bank.in, me@equal.in\nCc: ats_hr@hdfcbank.com\n\nKindly check the document pendency status.\n" +
		"--- Tue, 6 Oct 2026 ---\nFrom: me@equal.in\nTo: Simon John S <simon@equal.in>\n\nHi Simon, can you please check these cases?"
	got := strings.Join(store.MessageWords(latestMessage(full, "me@equal.in")), " ")
	if !strings.Contains(got, "pendency") || strings.Contains(got, "simon") || strings.Contains(got, "hdfcbank") || strings.Contains(got, "swapnali") {
		t.Fatalf("words: %s", got)
	}
}

// Reply all plus the action's people: nobody twice, someone moved to To
// leaves Cc, and the original order is kept.
func TestMergeRecipients(t *testing.T) {
	to, cc := mergeRecipients(
		[]string{"Support <support@ripplehire.com>", "swapnali@hdfc.bank.in"},
		[]string{"Simon <SIMON@equal.in>", "ats_hr@hdfcbank.com"},
		[]string{"simon@equal.in"},
		[]string{"dhoorjati@equal.in", "sarath@equal.in", "ats_hr@hdfcbank.com"},
	)
	if strings.Join(to, "|") != "Support <support@ripplehire.com>|swapnali@hdfc.bank.in|simon@equal.in" {
		t.Fatalf("to: %v", to)
	}
	if strings.Join(cc, "|") != "ats_hr@hdfcbank.com|dhoorjati@equal.in|sarath@equal.in" {
		t.Fatalf("cc: %v", cc)
	}
}
