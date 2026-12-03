package insights

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

/*
 * Editing and deleting a memory in jcode's own store.
 *
 * The behaviour these tests pin down was established by experiment against the
 * installed CLI, not by reading its source, because the Manager writes into a
 * file another program owns:
 *
 *   - editing `content` in place works; jcode reads the new text
 *   - clearing the embedding is tolerated
 *   - `active: false` does NOT hide a memory from `jcode memory list/search`
 *
 * The last one is why delete removes the key. A soft delete would hide the
 * memory here while the agent went on being steered by it.
 */

// A store with one memory, carrying the fields jcode really writes.
func writeStore(t *testing.T, dir, file string, ids ...string) string {
	t.Helper()
	memories := map[string]any{}
	for _, id := range ids {
		memories[id] = map[string]any{
			"id":       id,
			"category": "fact",
			"content":  "The old wording, which was wrong.",
			// Present so the round trip can be shown to preserve them.
			"search_text":     "the old wording which was wrong",
			"embedding":       []float64{0.1, 0.2, 0.3},
			"embedding_model": "minilm-l6-v2",
			"tags":            []string{"keep-me"},
			"reinforcements":  []any{},
			"access_count":    4,
			"trust":           "high",
			"active":          true,
			"created_at":      "2026-08-28T03:00:12.281767Z",
		}
	}
	path := filepath.Join(dir, "memory", file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{
		"graph_version": 2,
		"memories":      memories,
		// Sibling keys that must survive a save.
		"tags":     map[string]any{"keep-me": []string{ids[0]}},
		"clusters": map[string]any{},
		"edges":    []any{},
		"metadata": map[string]any{"retrieval_count": 7},
	}
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readStore(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("the store no longer parses: %v", err)
	}
	return out
}

func TestUpdateMemoryRewritesContent(t *testing.T) {
	dir := t.TempDir()
	path := writeStore(t, dir, filepath.Join("projects", "abc.json"), "mem_1")
	root := Root{Dir: dir}

	updated, err := root.UpdateMemory("mem_1", "  The corrected wording.  ")
	if err != nil {
		t.Fatalf("UpdateMemory: %v", err)
	}
	if updated.Content != "The corrected wording." {
		t.Fatalf("content = %q, want it trimmed", updated.Content)
	}
	// The category comes back so the caller can redraw the row it edited.
	if updated.Category != "fact" {
		t.Fatalf("category = %q, want fact", updated.Category)
	}

	stored := readStore(t, path)["memories"].(map[string]any)["mem_1"].(map[string]any)
	if stored["content"] != "The corrected wording." {
		t.Fatalf("stored content = %v", stored["content"])
	}
}

/*
 * A stale vector means semantic search keeps matching the words that were just
 * removed, which is the exact failure someone edits a memory to fix.
 */
func TestUpdateMemoryClearsTheStaleEmbedding(t *testing.T) {
	dir := t.TempDir()
	path := writeStore(t, dir, filepath.Join("projects", "abc.json"), "mem_1")

	if _, err := (Root{Dir: dir}).UpdateMemory("mem_1", "Something else entirely."); err != nil {
		t.Fatal(err)
	}

	stored := readStore(t, path)["memories"].(map[string]any)["mem_1"].(map[string]any)
	embedding, ok := stored["embedding"].([]any)
	if !ok {
		t.Fatalf("embedding = %#v, want a list", stored["embedding"])
	}
	if len(embedding) != 0 {
		t.Fatalf("embedding kept %d values; the old meaning would still match", len(embedding))
	}
	// Keyword search would otherwise keep hitting the old words too.
	if text, _ := stored["search_text"].(string); text != "something else entirely" {
		t.Fatalf("search_text = %q, want it rebuilt from the new content", text)
	}
}

/*
 * The Manager writes into a file another program owns, and knows only some of
 * its fields. Anything it does not understand has to survive untouched.
 */
func TestUpdateMemoryPreservesEverythingElse(t *testing.T) {
	dir := t.TempDir()
	path := writeStore(t, dir, filepath.Join("projects", "abc.json"), "mem_1")

	if _, err := (Root{Dir: dir}).UpdateMemory("mem_1", "New."); err != nil {
		t.Fatal(err)
	}

	saved := readStore(t, path)
	if saved["metadata"].(map[string]any)["retrieval_count"].(float64) != 7 {
		t.Fatal("sibling metadata was dropped")
	}
	if _, ok := saved["clusters"]; !ok {
		t.Fatal("clusters was dropped")
	}
	if saved["graph_version"].(float64) != 2 {
		t.Fatal("graph_version was dropped")
	}

	stored := saved["memories"].(map[string]any)["mem_1"].(map[string]any)
	if stored["embedding_model"] != "minilm-l6-v2" {
		t.Fatal("embedding_model was dropped")
	}
	if stored["access_count"].(float64) != 4 {
		t.Fatal("access_count was dropped")
	}
	if stored["trust"] != "high" {
		t.Fatal("trust was dropped")
	}
	if stored["created_at"] != "2026-08-28T03:00:12.281767Z" {
		t.Fatal("created_at was rewritten; only updated_at should move")
	}
	if _, ok := stored["updated_at"]; !ok {
		t.Fatal("updated_at was not set, but something did change")
	}
}

func TestUpdateMemoryRefusesToEmptyOne(t *testing.T) {
	dir := t.TempDir()
	writeStore(t, dir, filepath.Join("projects", "abc.json"), "mem_1")

	// An empty memory is not a deleted one: it would still be retrieved, and
	// would say nothing when it was.
	if _, err := (Root{Dir: dir}).UpdateMemory("mem_1", "   "); err == nil {
		t.Fatal("an empty memory was accepted")
	}
}

/*
 * Delete removes the key.
 *
 * `active: false` is the obvious gentler alternative and it does not work:
 * jcode's own CLI still lists and searches an inactive memory, so the Manager
 * would hide it while the agent kept using it.
 */
func TestDeleteMemoryRemovesItOutright(t *testing.T) {
	dir := t.TempDir()
	path := writeStore(t, dir, filepath.Join("projects", "abc.json"), "mem_1", "mem_2")

	if err := (Root{Dir: dir}).DeleteMemory("mem_1"); err != nil {
		t.Fatalf("DeleteMemory: %v", err)
	}

	memories := readStore(t, path)["memories"].(map[string]any)
	if _, present := memories["mem_1"]; present {
		t.Fatal("the memory is still in the store; jcode would go on using it")
	}
	if _, present := memories["mem_2"]; !present {
		t.Fatal("deleting one memory removed another")
	}
}

/*
 * Writes are resolved by searching every store, not by hashing the directory.
 *
 * The ids the UI shows come from MemoriesWithHints, which scans every project
 * file precisely because a session's recorded cwd is often not its project. A
 * write keyed on the directory would fail on exactly those memories.
 */
func TestMemoryWritesFindTheFileWhereverItIs(t *testing.T) {
	dir := t.TempDir()
	writeStore(t, dir, filepath.Join("projects", "first.json"), "mem_a")
	second := writeStore(t, dir, filepath.Join("projects", "second.json"), "mem_b")
	global := writeStore(t, dir, "global.json", "mem_g")
	root := Root{Dir: dir}

	if _, err := root.UpdateMemory("mem_b", "found in the second file"); err != nil {
		t.Fatalf("a memory in another project file was not found: %v", err)
	}
	stored := readStore(t, second)["memories"].(map[string]any)["mem_b"].(map[string]any)
	if stored["content"] != "found in the second file" {
		t.Fatal("the wrong file was written")
	}

	// Global memories are shown in the same list, so they must be editable too.
	if _, err := root.UpdateMemory("mem_g", "found in global"); err != nil {
		t.Fatalf("a global memory was not found: %v", err)
	}
	if readStore(t, global)["memories"].(map[string]any)["mem_g"].(map[string]any)["content"] != "found in global" {
		t.Fatal("the global store was not written")
	}
}

func TestMemoryWritesReportAnUnknownID(t *testing.T) {
	dir := t.TempDir()
	writeStore(t, dir, filepath.Join("projects", "abc.json"), "mem_1")
	root := Root{Dir: dir}

	if _, err := root.UpdateMemory("mem_nope", "x"); err != ErrMemoryNotFound {
		t.Fatalf("update error = %v, want ErrMemoryNotFound", err)
	}
	if err := root.DeleteMemory("mem_nope"); err != ErrMemoryNotFound {
		t.Fatalf("delete error = %v, want ErrMemoryNotFound", err)
	}
}

/*
 * One unreadable store must not block a write to another.
 *
 * These files are on a real user's machine and one of them being corrupt,
 * half-written by another tool, or simply newer than this code is a normal
 * state, not a reason to refuse every edit.
 */
func TestMemoryWritesSkipAnUnreadableStore(t *testing.T) {
	dir := t.TempDir()
	broken := filepath.Join(dir, "memory", "projects", "broken.json")
	if err := os.MkdirAll(filepath.Dir(broken), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	good := writeStore(t, dir, filepath.Join("projects", "good.json"), "mem_1")

	if _, err := (Root{Dir: dir}).UpdateMemory("mem_1", "still works"); err != nil {
		t.Fatalf("a corrupt neighbour blocked the edit: %v", err)
	}
	if readStore(t, good)["memories"].(map[string]any)["mem_1"].(map[string]any)["content"] != "still works" {
		t.Fatal("the good store was not written")
	}
}

/*
 * A save must never leave a partial file.
 *
 * This is the user's memory store: a half-written file does not parse, and
 * jcode would lose every memory for that project at once.
 *
 * Provoked rather than inspected. The file is made read-only, so the write
 * fails; an atomic save fails while building its temporary file and leaves the
 * original intact, while a truncate-in-place would already have destroyed it.
 * An earlier version of this test only looked for leftover temp files, which a
 * plain os.WriteFile passes too -- it proved nothing.
 */
func TestMemorySaveNeverDestroysTheStoreOnFailure(t *testing.T) {
	dir := t.TempDir()
	path := writeStore(t, dir, filepath.Join("projects", "abc.json"), "mem_1")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// Read-only directory: nothing can be created or renamed inside it.
	memDir := filepath.Join(dir, "memory", "projects")
	if err := os.Chmod(memDir, 0o500); err != nil {
		t.Skipf("cannot make the directory read-only here: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(memDir, 0o755) })

	/*
	 * Deliberately not skipped when the write reports success.
	 *
	 * A read-only directory still permits overwriting a file that already
	 * exists, so a truncate-in-place save returns nil here and has already
	 * destroyed the store. An earlier version skipped on nil and therefore
	 * passed against exactly the implementation it was written to reject.
	 */
	_, _ = (Root{Dir: dir}).UpdateMemory("mem_1", "this write cannot land")

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the store is gone after a failed write: %v", err)
	}
	if string(after) != string(before) {
		t.Fatalf("the store changed under a write that could not complete;\nit must be all or nothing, got %.80s", after)
	}
	// And it still parses, which is the thing jcode actually needs.
	readStore(t, path)
}

/* No stray temp files either: jcode globs this directory. */
func TestMemorySaveLeavesNoTemporaryFilesBehind(t *testing.T) {
	dir := t.TempDir()
	writeStore(t, dir, filepath.Join("projects", "abc.json"), "mem_1")

	if _, err := (Root{Dir: dir}).UpdateMemory("mem_1", "written atomically"); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(filepath.Join(dir, "memory", "projects"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != "abc.json" {
			t.Fatalf("left %q behind; a stray temp file is a store jcode may try to read", entry.Name())
		}
	}
}
