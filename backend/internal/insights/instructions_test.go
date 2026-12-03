package insights

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeInstr(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInstructionsWalksToRepoRootNearestFirst(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "code", "repo")
	work := filepath.Join(repo, "services", "api")
	writeInstr(t, filepath.Join(repo, ".git", "HEAD"), "ref")
	writeInstr(t, filepath.Join(repo, "AGENTS.md"), "repo rules")
	writeInstr(t, filepath.Join(work, "CLAUDE.md"), "api rules")
	// Above the repository root: an agent does not read this, so neither do we.
	writeInstr(t, filepath.Join(home, "code", "AGENTS.md"), "outside")
	writeInstr(t, filepath.Join(home, ".claude", "CLAUDE.md"), "user rules")

	got := Root{Dir: filepath.Join(home, ".jcode"), Home: home}.Instructions(work)

	var summary []string
	for _, item := range got {
		summary = append(summary, item.Scope+":"+item.Content)
	}
	want := "project:api rules,parent:repo rules,user:user rules"
	if strings.Join(summary, ",") != want {
		t.Fatalf("got %v, want %s", summary, want)
	}
}

func TestInstructionsTruncatesHugeFiles(t *testing.T) {
	home := t.TempDir()
	work := filepath.Join(home, "w")
	writeInstr(t, filepath.Join(work, ".git", "HEAD"), "ref")
	writeInstr(t, filepath.Join(work, "AGENTS.md"), strings.Repeat("x", maxInstructionBytes+10))

	got := Root{Dir: filepath.Join(home, ".jcode"), Home: home}.Instructions(work)
	if len(got) != 1 || !got[0].Truncated || len(got[0].Content) != maxInstructionBytes {
		t.Fatalf("expected one truncated file of %d bytes, got %+v", maxInstructionBytes, len(got))
	}
}

func TestInstructionsWithNoWorkingDirStillFindsUserFiles(t *testing.T) {
	home := t.TempDir()
	writeInstr(t, filepath.Join(home, ".codex", "AGENTS.md"), "codex rules")
	got := Root{Dir: filepath.Join(home, ".jcode"), Home: home}.Instructions("")
	if len(got) != 1 || got[0].Scope != "user" {
		t.Fatalf("got %+v", got)
	}
}
