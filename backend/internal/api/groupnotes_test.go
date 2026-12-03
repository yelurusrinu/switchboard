package api

import (
	"context"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func getNotes(t *testing.T, srv *Server) []store.GroupNote {
	t.Helper()
	n, err := srv.Store.GroupNotes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// A definition is one per group: writing it again replaces it, an empty one removes it.
func TestGroupDefinitionRoutesReplaceAndRemove(t *testing.T) {
	srv, h := mcpTestServer(t)
	put := func(body string) int { return do(h, "PUT", "/api/v1/inbox/group-notes/definition", "", body).Code }
	if c := put(`{"space":"HDFC","issue":"Onboarding follow-ups","body":"candidates HDFC HR chase about their kit"}`); c != 200 {
		t.Fatalf("%d", c)
	}
	if c := put(`{"space":"HDFC","issue":"Onboarding follow-ups","body":"candidates HDFC HR chase about the pre-offer or onboarding kit"}`); c != 200 {
		t.Fatalf("%d", c)
	}
	n := getNotes(t, srv)
	if len(n) != 1 || !strings.Contains(n[0].Body, "pre-offer") || n[0].Kind != store.NoteDefinition {
		t.Fatalf("%+v", n)
	}
	if c := put(`{"space":"HDFC","issue":"Onboarding follow-ups","body":""}`); c != 200 || len(getNotes(t, srv)) != 0 {
		t.Fatalf("not removed: %d %+v", c, getNotes(t, srv))
	}
	for _, bad := range []string{`{"space":"","body":"x"}`, `{"space":"No group","body":"x"}`, `{"space":"Not sorted yet","body":"x"}`, `{"space":"HDFC","body":"` + strings.Repeat("x", 601) + `"}`} {
		if c := put(bad); c != 400 {
			t.Fatalf("%q accepted: %d", bad, c)
		}
	}
}

// A lesson says why a message was moved; it is kept with the message it was about and read back.
func TestGroupLessonKeepsWhyAndWhatWasMoved(t *testing.T) {
	srv, h := mcpTestServer(t)
	res := do(h, "POST", "/api/v1/inbox/group-notes/lesson", "", `{"itemId":"gmail-thread-t9","space":"HDFC","issue":"UAN verification","why":"it is about the UAN check, not onboarding"}`)
	if res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	n := getNotes(t, srv)
	if len(n) != 1 || n[0].Kind != store.NoteLesson || n[0].Space != "HDFC" || n[0].Issue != "UAN verification" || !strings.Contains(n[0].Context, "Renewal quote") {
		t.Fatalf("%+v", n)
	}
	for _, bad := range []string{`{"space":"HDFC","why":""}`, `{"space":"","why":"because"}`, `{"space":"No group","why":"because"}`} {
		if c := do(h, "POST", "/api/v1/inbox/group-notes/lesson", "", bad).Code; c != 400 {
			t.Fatalf("%q accepted: %d", bad, c)
		}
	}
	// Forget it.
	if c := do(h, "DELETE", "/api/v1/inbox/group-notes/"+n[0].ID, "", "").Code; c != 200 || len(getNotes(t, srv)) != 0 {
		t.Fatalf("not forgotten: %d", c)
	}
}

// Only the newest lessons are kept for a group, so an old correction does not outvote a recent one.
func TestGroupLessonsKeepTheNewestPerGroup(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	for i := 0; i < 35; i++ {
		_, _ = srv.Store.AddGroupLesson(ctx, "HDFC", "BGV", "reason "+string(rune('A'+i%26))+string(rune('a'+i/26)), "")
	}
	_, _ = srv.Store.AddGroupLesson(ctx, "HDFC", "Other issue", "different group", "")
	n := getNotes(t, srv)
	bgv, other := 0, 0
	for _, x := range n {
		if x.Issue == "BGV" {
			bgv++
		} else {
			other++
		}
	}
	if bgv != 30 || other != 1 {
		t.Fatalf("kept %d for BGV and %d for the other group", bgv, other)
	}
}

// The notes reach the model that files mail, and with none, the prompt has no empty heading.
func TestFilingPromptCarriesWhatTheUserSaid(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	if p := srv.groupNotesPrompt(ctx); p != "" {
		t.Fatalf("no notes should add nothing: %q", p)
	}
	_ = srv.Store.SetGroupDefinition(ctx, "HDFC", "Onboarding follow-ups", "candidates HDFC HR chases about their kit")
	_, _ = srv.Store.AddGroupLesson(ctx, "HDFC", "UAN verification", "UAN mismatch is its own thing", "EPFO check from Mamta")
	batch := []*store.InboxItem{{ID: "gmail-thread-1", Title: "Kit pending", Sender: "Mamta"}}
	p := filingPrompt(batch, nil, srv.groupNotesPrompt(ctx))
	for _, want := range []string{"HDFC > Onboarding follow-ups: candidates HDFC HR chases about their kit", "moved to HDFC > UAN verification because: UAN mismatch is its own thing", "EPFO check from Mamta"} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt is missing %q:\n%s", want, p)
		}
	}
	if strings.Index(p, "chases about their kit") > strings.Index(p, "Kit pending") {
		t.Fatal("the notes must come before the mail they apply to")
	}
	// Triage names groups too, so it reads the same notes.
	if tp := srv.triagePrompt(ctx, batch, triageRequest{}, nil); !strings.Contains(tp, "chases about their kit") {
		t.Fatalf("triage does not see the notes:\n%s", tp)
	}
}

// Renaming a group takes what was said about it along.
func TestRenamingAGroupKeepsItsNotes(t *testing.T) {
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	_ = srv.Store.SetGroupDefinition(ctx, "HDFC", "Onboarding", "kit questions")
	_, _ = srv.Store.AddGroupLesson(ctx, "HDFC", "Onboarding", "because of the kit", "")
	_ = srv.Store.SetGroupDefinition(ctx, "HDFC", "Billing", "invoices")
	if c := do(h, "PUT", "/api/v1/inbox/spaces/rename", "", `{"space":"HDFC","issue":"Onboarding","name":"Onboarding follow-ups"}`).Code; c != 200 {
		t.Fatalf("%d", c)
	}
	var onb, bill, old int
	for _, n := range getNotes(t, srv) {
		switch n.Issue {
		case "Onboarding follow-ups":
			onb++
		case "Billing":
			bill++
		case "Onboarding":
			old++
		}
	}
	if onb != 2 || bill != 1 || old != 0 {
		t.Fatalf("renamed %d, untouched %d, left behind %d", onb, bill, old)
	}
}
