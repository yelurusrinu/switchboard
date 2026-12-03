package insights

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func paths(files []ProjectFile) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.Path)
	}
	return out
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

// The composer offers a project's own files, not the machine's.
func TestFilesListsProjectFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "main.go"), "package main")
	writeFile(t, filepath.Join(dir, "web", "src", "App.tsx"), "export {}")

	got := paths((Root{}).Files(dir, "", 50))
	if !contains(got, "main.go") || !contains(got, "web/src/App.tsx") {
		t.Fatalf("expected project files, got %v", got)
	}
}

// A dependency tree is not what anyone means by `@`. Walking it would also make
// the picker wait on a hundred thousand files it will never show.
func TestFilesSkipsNoiseDirectories(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "keep.ts"), "")
	writeFile(t, filepath.Join(dir, "node_modules", "left-pad", "index.js"), "")
	writeFile(t, filepath.Join(dir, ".git", "config"), "")
	writeFile(t, filepath.Join(dir, "dist", "bundle.js"), "")

	got := paths((Root{}).Files(dir, "", 50))
	for _, unwanted := range []string{
		"node_modules/left-pad/index.js", ".git/config", "dist/bundle.js",
	} {
		if contains(got, unwanted) {
			t.Fatalf("%s should not be offered: %v", unwanted, got)
		}
	}
	if !contains(got, "keep.ts") {
		t.Fatalf("real project file missing: %v", got)
	}
}

// Typing part of a path must find the file: `insights` should reach
// backend/internal/insights.go without typing the directories.
func TestFilesRanksBaseNameMatchesFirst(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "backend", "internal", "insights.go"), "")
	writeFile(t, filepath.Join(dir, "docs", "insights-notes.md"), "")
	writeFile(t, filepath.Join(dir, "insights", "unrelated.txt"), "")

	got := paths((Root{}).Files(dir, "insights", 50))
	if len(got) == 0 {
		t.Fatal("expected matches")
	}
	// A base-name prefix beats a path-only match.
	if got[0] != "backend/internal/insights.go" && got[0] != "docs/insights-notes.md" {
		t.Fatalf("unexpected ranking: %v", got)
	}
	if !contains(got, "insights/unrelated.txt") {
		t.Fatalf("path matches should still be offered: %v", got)
	}
}

// A picker with no directory is not an error, only an empty list.
func TestFilesWithoutWorkingDirIsEmpty(t *testing.T) {
	if got := (Root{}).Files("", "", 10); len(got) != 0 {
		t.Fatalf("expected no files, got %v", paths(got))
	}
	if got := (Root{}).Files("/definitely/not/here", "", 10); len(got) != 0 {
		t.Fatalf("expected no files for a missing directory, got %v", paths(got))
	}
}

func TestFilesRespectsLimit(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.go", "b.go", "c.go", "d.go"} {
		writeFile(t, filepath.Join(dir, name), "")
	}
	if got := (Root{}).Files(dir, "", 2); len(got) != 2 {
		t.Fatalf("limit not applied: %v", paths(got))
	}
}
