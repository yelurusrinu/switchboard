package insights

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writePanel lays out a session's side panel the way jcode does, so these tests
// exercise the real shape rather than one invented to match the reader.
func writePanel(t *testing.T, root, sessionID, focused string, pages []map[string]any) {
	t.Helper()
	dir := filepath.Join(root, "side_panel", sessionID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	index := map[string]any{"focused_page_id": focused, "pages": pages}
	data, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func page(dir, id, title, body string) map[string]any {
	return map[string]any{
		"id": id, "title": title,
		"file_path": filepath.Join(dir, id+".md"),
		"format":    "markdown", "source": "managed",
	}
}

/**
 * The shape jcode actually writes.
 *
 * Taken from a real session's index.json rather than from the reader's own
 * expectations: `{"focused_page_id":"pending","pages":[{"id":"pending",
 * "title":"Pending — HDFC","file_path":"...","format":"markdown",
 * "source":"managed","updated_at_ms":...}]}`.
 */
func TestSidePanelReadsPagesAndFocus(t *testing.T) {
	root := t.TempDir()
	const id = "session_turkey_1786552523134_af811bcc9e8be001"
	dir := filepath.Join(root, "side_panel", id)

	writePanel(t, root, id, "pending", []map[string]any{
		page(dir, "notes", "Scratch notes", ""),
		page(dir, "pending", "Pending — HDFC", ""),
	})
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# Notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	body := "# Pending Tracker — HDFC\n\n| # | Item |\n|---|---|\n| 1 | Prod DRY RUN |\n"
	if err := os.WriteFile(filepath.Join(dir, "pending.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	panel, err := Root{Dir: root}.SidePanel(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(panel.Pages) != 2 {
		t.Fatalf("read %d pages, want 2", len(panel.Pages))
	}

	// Focused first: it is the page the user was last looking at, so guessing
	// that the first in the file is the interesting one would often be wrong.
	if panel.Pages[0].ID != "pending" {
		t.Errorf("first page = %q, want the focused one", panel.Pages[0].ID)
	}
	if !panel.Pages[0].Focused {
		t.Error("the focused page is not marked as focused")
	}
	if panel.Pages[1].Focused {
		t.Error("a second page must not claim focus")
	}
	// The markdown as written, because the client renders it.
	if !strings.Contains(panel.Pages[0].Content, "| 1 | Prod DRY RUN |") {
		t.Errorf("the page's table is missing: %q", panel.Pages[0].Content)
	}
	if panel.Pages[0].Title != "Pending — HDFC" {
		t.Errorf("title = %q", panel.Pages[0].Title)
	}
	// The file is the fact: a page edited outside jcode leaves the index stale.
	if panel.Pages[0].UpdatedAt == nil {
		t.Error("a page read from disk should report when it changed")
	}
}

// Most sessions never open a side panel, and that is not a failure.
func TestSidePanelIsSilentWithoutOne(t *testing.T) {
	root := t.TempDir()
	panel, err := Root{Dir: root}.SidePanel("session_quiet_1_abcdef")
	if err != nil {
		t.Fatalf("a session with no panel should not error: %v", err)
	}
	if len(panel.Pages) != 0 {
		t.Errorf("read %d pages for a session with no panel", len(panel.Pages))
	}
}

/**
 * A file_path outside the session's own directory is ignored.
 *
 * The index is jcode's, not user input, so this is not defence against an
 * attacker so much as against a stale or hand-edited index: reading an
 * arbitrary path off disk and serving it over HTTP is not a thing to do on
 * trust.
 */
func TestSidePanelRefusesPathsOutsideTheSession(t *testing.T) {
	root := t.TempDir()
	const id = "session_escape_1_abcdef"
	dir := filepath.Join(root, "side_panel", id)

	secret := filepath.Join(root, "secret.md")
	if err := os.WriteFile(secret, []byte("private"), 0o644); err != nil {
		t.Fatal(err)
	}
	writePanel(t, root, id, "escape", []map[string]any{
		{"id": "escape", "title": "Escape", "file_path": secret},
		{"id": "traversal", "title": "Traversal",
			"file_path": filepath.Join(dir, "..", "..", "secret.md")},
	})

	panel, err := Root{Dir: root}.SidePanel(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(panel.Pages) != 0 {
		t.Errorf("read a page from outside the session directory: %+v", panel.Pages)
	}
}

// A session id becomes a path segment, so anything that is not a plain id is
// refused before it can be joined onto a path.
func TestSidePanelRejectsAnUnsafeSessionID(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"../etc", "a/b", "", strings.Repeat("x", 300)} {
		panel, err := Root{Dir: root}.SidePanel(id)
		if err != nil {
			t.Errorf("SidePanel(%q) errored rather than declining: %v", id, err)
		}
		if len(panel.Pages) != 0 {
			t.Errorf("SidePanel(%q) returned pages", id)
		}
	}
}

/**
 * A page longer than the limit is cut and says so.
 *
 * These are hand-maintained notes of a few kilobytes, so the limit is a
 * safeguard rather than an expectation. It is reported because a tracker
 * silently cut mid-table would look complete and be acted on.
 */
func TestSidePanelTruncatesAnOversizePage(t *testing.T) {
	root := t.TempDir()
	const id = "session_big_1_abcdef"
	dir := filepath.Join(root, "side_panel", id)

	writePanel(t, root, id, "huge", []map[string]any{page(dir, "huge", "Huge", "")})
	big := strings.Repeat("x", maxSidePanelBytes+500)
	if err := os.WriteFile(filepath.Join(dir, "huge.md"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}

	panel, err := Root{Dir: root}.SidePanel(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(panel.Pages) != 1 {
		t.Fatalf("read %d pages", len(panel.Pages))
	}
	if !panel.Pages[0].Truncated {
		t.Error("an oversize page must say it was cut")
	}
	if int64(len(panel.Pages[0].Content)) != maxSidePanelBytes {
		t.Errorf("content = %d bytes, want the limit", len(panel.Pages[0].Content))
	}
}

// A page exactly at the limit is complete, not truncated: the off-by-one here
// decides whether a valid page is reported as cut.
func TestSidePanelDoesNotClaimTruncationAtExactlyTheLimit(t *testing.T) {
	root := t.TempDir()
	const id = "session_exact_1_abcdef"
	dir := filepath.Join(root, "side_panel", id)

	writePanel(t, root, id, "exact", []map[string]any{page(dir, "exact", "Exact", "")})
	body := strings.Repeat("y", maxSidePanelBytes)
	if err := os.WriteFile(filepath.Join(dir, "exact.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	panel, err := Root{Dir: root}.SidePanel(id)
	if err != nil {
		t.Fatal(err)
	}
	if panel.Pages[0].Truncated {
		t.Error("a page exactly at the limit was reported as cut")
	}
	if len(panel.Pages[0].Content) != maxSidePanelBytes {
		t.Errorf("content = %d bytes, want all of it", len(panel.Pages[0].Content))
	}
}

// jcode owns the index format and may extend it. An index this version cannot
// parse means "no pages", not a broken session pane.
func TestSidePanelSurvivesAnUnreadableIndex(t *testing.T) {
	root := t.TempDir()
	const id = "session_odd_1_abcdef"
	dir := filepath.Join(root, "side_panel", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}

	panel, err := Root{Dir: root}.SidePanel(id)
	if err != nil {
		t.Errorf("a malformed index should degrade quietly: %v", err)
	}
	if len(panel.Pages) != 0 {
		t.Errorf("read pages from a malformed index")
	}
}

// One page whose file has gone must not lose the others.
func TestSidePanelSkipsAMissingFile(t *testing.T) {
	root := t.TempDir()
	const id = "session_gap_1_abcdef"
	dir := filepath.Join(root, "side_panel", id)

	writePanel(t, root, id, "gone", []map[string]any{
		page(dir, "gone", "Gone", ""),
		page(dir, "here", "Here", ""),
	})
	if err := os.WriteFile(filepath.Join(dir, "here.md"), []byte("still here"), 0o644); err != nil {
		t.Fatal(err)
	}

	panel, err := Root{Dir: root}.SidePanel(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(panel.Pages) != 1 || panel.Pages[0].ID != "here" {
		t.Errorf("a missing file lost the readable page: %+v", panel.Pages)
	}
}
