package api

import (
	"encoding/json"
	"testing"
	"time"
)

var t0 = time.Date(2026, 10, 25, 10, 0, 0, 0, time.UTC)

func d(id string) petDraft { return petDraft{ItemID: id, Subject: "Re: " + id} }

func ids(ds []petDraft) []string {
	out := []string{}
	for _, x := range ds {
		out = append(out, x.ItemID)
	}
	return out
}

// The first look only learns what is already there: nothing old is announced.
func TestPetDraftsFirstLookAnnouncesNothing(t *testing.T) {
	var b petDraftBook
	b.turnEnded(t0)
	if got := b.observe(t0.Add(time.Minute), []petDraft{d("old1"), d("old2")}); len(got) != 0 {
		t.Fatalf("announced old drafts: %v", ids(got))
	}
	if len(b.list()) != 0 {
		t.Fatal("old drafts are waiting")
	}
}

// A new draft soon after an agent finished a turn is announced once.
func TestPetDraftsNewDraftAfterATurnIsAnnouncedOnce(t *testing.T) {
	var b petDraftBook
	b.observe(t0, []petDraft{d("old")})
	b.turnEnded(t0.Add(time.Minute))
	got := b.observe(t0.Add(2*time.Minute), []petDraft{d("old"), d("new")})
	if len(got) != 1 || got[0].ItemID != "new" {
		t.Fatalf("%v", ids(got))
	}
	if len(b.list()) != 1 {
		t.Fatal("not waiting")
	}
	// Seen again on the next look: not announced a second time.
	if again := b.observe(t0.Add(4*time.Minute), []petDraft{d("old"), d("new")}); len(again) != 0 {
		t.Fatalf("announced twice: %v", ids(again))
	}
}

// A draft with no agent turn near it (you started it) is left alone, and so is one long after the turn.
func TestPetDraftsNeedsAnAgentTurnNearby(t *testing.T) {
	var b petDraftBook
	b.observe(t0, nil)
	if got := b.observe(t0.Add(time.Minute), []petDraft{d("mine")}); len(got) != 0 {
		t.Fatalf("no agent has worked, but announced %v", ids(got))
	}
	b.turnEnded(t0.Add(2 * time.Minute))
	if got := b.observe(t0.Add(2*time.Minute+draftWindow+time.Minute), []petDraft{d("mine"), d("late")}); len(got) != 0 {
		t.Fatalf("a draft long after the turn was announced: %v", ids(got))
	}
}

// Closing the card drops it; a draft that is gone (sent) and comes back is announced again; one that is
// gone is no longer waiting.
func TestPetDraftsDismissGoneAndReturn(t *testing.T) {
	var b petDraftBook
	b.observe(t0, nil)
	b.turnEnded(t0.Add(time.Minute))
	b.observe(t0.Add(2*time.Minute), []petDraft{d("x")})
	b.drop("x")
	if len(b.list()) != 0 {
		t.Fatal("dismissed card still waiting")
	}
	// Still there on the next look: stays dismissed.
	b.observe(t0.Add(3*time.Minute), []petDraft{d("x")})
	if len(b.list()) != 0 {
		t.Fatal("a dismissed draft came back while still there")
	}
	// Gone (sent), then a new one with the same id after another turn: announced again.
	b.observe(t0.Add(4*time.Minute), nil)
	b.turnEnded(t0.Add(5 * time.Minute))
	if got := b.observe(t0.Add(6*time.Minute), []petDraft{d("x")}); len(got) != 1 {
		t.Fatalf("returned draft not announced: %v", ids(got))
	}
	b.observe(t0.Add(7*time.Minute), nil)
	if len(b.list()) != 0 {
		t.Fatal("a gone draft is still waiting")
	}
}

// The routes: the list, closing a card, and the off switch (which also empties the list).
func TestPetDraftRoutesAndOffSwitch(t *testing.T) {
	srv, h := mcpTestServer(t)
	srv.petDrafts.observe(t0, nil)
	srv.petDrafts.turnEnded(t0.Add(time.Minute))
	srv.petDrafts.observe(t0.Add(2*time.Minute), []petDraft{d("gmail-thread-1")})
	type resp struct {
		Items []petDraft `json:"items"`
		Off   bool       `json:"off"`
	}
	get := func() resp {
		var r resp
		res := do(h, "GET", "/api/v1/pet/drafts", "", "")
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &r) != nil {
			t.Fatalf("%d %s", res.Code, res.Body.String())
		}
		return r
	}
	if r := get(); len(r.Items) != 1 || r.Items[0].ItemID != "gmail-thread-1" {
		t.Fatalf("%+v", r)
	}
	if c := do(h, "PUT", "/api/v1/pet/drafts/off", "", `{"off":true}`).Code; c != 200 {
		t.Fatalf("off: %d", c)
	}
	if r := get(); len(r.Items) != 0 || !r.Off {
		t.Fatalf("still listing while off: %+v", r)
	}
	if c := do(h, "PUT", "/api/v1/pet/drafts/off", "", `{"off":false}`).Code; c != 200 {
		t.Fatal(c)
	}
	if r := get(); len(r.Items) != 1 {
		t.Fatalf("not back on: %+v", r)
	}
	if c := do(h, "DELETE", "/api/v1/pet/drafts/gmail-thread-1", "", "").Code; c != 200 || len(get().Items) != 0 {
		t.Fatalf("dismiss: %d", c)
	}
}
