package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func petFile(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(os.Getenv("DISPATCH_HOME"), "pet", "MEMORY.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPetMemoryIsMirroredToAReadableFile(t *testing.T) {
	srv, _, _ := localServer(t)
	agentHome(t)
	srv.MirrorPetMemory()
	ctx := context.Background()
	owner := petOwner(localUser())

	m, _, err := srv.Store.AddPetMemory(ctx, owner, store.PetFact, "Venkat handles HDFC", "told")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(petFile(t), "Venkat handles HDFC") {
		t.Fatalf("an added line is not in the file:\n%s", petFile(t))
	}
	// Edit and pin.
	nt, pin := "Venkat owns HDFC onboarding", true
	if err := srv.Store.UpdatePetMemory(ctx, owner, m.ID, &nt, &pin); err != nil {
		t.Fatal(err)
	}
	got := petFile(t)
	if !strings.Contains(got, "Venkat owns HDFC onboarding (pinned)") || strings.Contains(got, "Venkat handles HDFC\n") {
		t.Fatalf("an edit is not reflected:\n%s", got)
	}
	// Forget.
	if _, err := srv.Store.DeletePetMemory(ctx, owner, m.ID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(petFile(t), "Venkat") {
		t.Fatalf("a forgotten line is still in the file:\n%s", petFile(t))
	}
	// Start over.
	_, _, _ = srv.Store.AddPetMemory(ctx, owner, store.PetFact, "Likes short replies", "told")
	if _, err := srv.Store.ClearPetMemory(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(petFile(t), "short replies") {
		t.Fatal("start over left lines in the file")
	}
	if fi, _ := os.Stat(filepath.Join(os.Getenv("DISPATCH_HOME"), "pet", "MEMORY.md")); fi.Mode().Perm() != 0o600 {
		t.Fatalf("the file is %v, want 0600", fi.Mode().Perm())
	}
}

func TestAnotherAccountsMemoryIsNeverWrittenToTheFile(t *testing.T) {
	srv, _, _ := localServer(t)
	agentHome(t)
	srv.MirrorPetMemory()
	if _, _, err := srv.Store.AddPetMemory(context.Background(), "someone-else", store.PetFact, "Secret-ish personal note", "told"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(os.Getenv("DISPATCH_HOME"), "pet", "MEMORY.md")); err == nil && strings.Contains(string(b), "personal note") {
		t.Fatal("another account's memory reached the Mac owner's file")
	}
}

func TestRenderPetMemoryEmptyAndGrouped(t *testing.T) {
	if !strings.Contains(renderPetMemory(nil, time.Now()), "not learned anything") {
		t.Fatal("empty case")
	}
	out := renderPetMemory([]store.PetMemory{{Kind: "voice", Text: "short"}, {Kind: "fact", Text: "a"}, {Kind: "fact", Text: "b"}}, time.Now())
	if strings.Index(out, "## Fact") > strings.Index(out, "## Voice") || strings.Count(out, "## Fact") != 1 {
		t.Fatalf("grouping:\n%s", out)
	}
}
