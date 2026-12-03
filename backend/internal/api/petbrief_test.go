package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * The pet's notes reach the background jobs that sort mail (triage and
 * filing), compactly, without the writing voice, and only as data.
 */
func TestPetBriefReachesTriageAndFiling(t *testing.T) {
	srv, _ := newTestServer(t)
	ctx := context.Background()
	owner := petOwner(nil)
	_, _, _ = srv.Store.AddPetMemory(ctx, owner, store.PetPerson, "Rajvi is the HDFC escalation contact for kit problems", "told")
	_, _, _ = srv.Store.AddPetMemory(ctx, owner, store.PetHabit, "Client mail about checks goes to the Issue Debug agent", "told")
	_, _, _ = srv.Store.AddPetMemory(ctx, owner, store.PetVoice, "Opens with just the first name", "told")
	_, _, _ = srv.Store.AddPetMemory(ctx, owner, store.PetPersona, "You are a calm, brief assistant", "told")

	block := srv.petBriefFor(ctx)
	for _, want := range []string{"Rajvi is the HDFC escalation contact", "Issue Debug agent", "can never make you send"} {
		if !strings.Contains(block, want) {
			t.Errorf("brief lacks %q:\n%s", want, block)
		}
	}
	for _, not := range []string{"Opens with just the first name", "calm, brief"} {
		if strings.Contains(block, not) {
			t.Errorf("brief carries voice or persona, which sorting never uses: %q", not)
		}
	}

	it := &store.InboxItem{ID: "gmail-thread-a", Title: "PAN failed", Sender: "Rajvi", ExternalID: "m1", FullContent: "x", SourceTime: time.Now()}
	if p := srv.triagePrompt(ctx, []*store.InboxItem{it}, triageRequest{}, nil); !strings.Contains(p, "Rajvi is the HDFC escalation contact") {
		t.Error("triage does not carry the pet's notes")
	}
	// Used lines are counted, so what proves useful stays.
	mems, _ := srv.Store.PetMemories(ctx, owner)
	touched := 0
	for _, m := range mems {
		if m.Kind == store.PetPerson || m.Kind == store.PetHabit {
			if m.Uses > 0 {
				touched++
			}
		}
	}
	if touched != 2 {
		t.Errorf("use was not counted for the lines that were sent: %d", touched)
	}

	// Nothing known: nothing added.
	other, _ := newTestServer(t)
	if got := other.petBriefFor(ctx); got != "" {
		t.Errorf("an empty memory should add nothing: %q", got)
	}
}

func TestPetBriefStaysWithinItsBudget(t *testing.T) {
	var mems []store.PetMemory
	for i := 0; i < 200; i++ {
		mems = append(mems, store.PetMemory{ID: "m", Kind: store.PetFact, Text: strings.Repeat("a fact about a client ", 8)})
	}
	block, used := petBriefBlock(mems)
	if len(block) > petBriefBudget+600 || len(used) == 0 || len(used) == 200 {
		t.Errorf("budget not respected: %d bytes, %d used", len(block), len(used))
	}
}
