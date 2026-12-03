package insights

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The side panel reads jcode's own files. These tests pin the shapes actually
// observed on disk, so a jcode format change fails here rather than silently
// emptying a panel.

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTodosReadsListAndPlan(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}
	id := "session_ant_123_abc"

	writeJSON(t, filepath.Join(dir, "todos", id+".json"), []map[string]any{
		{"id": "1", "content": "Ship the panel", "status": "completed", "priority": "high", "confidence": "verified"},
		{"id": "2", "content": "Write the tests", "status": "in_progress", "priority": "high", "confidence": "plausible"},
	})
	writeJSON(t, filepath.Join(dir, "todos", id+"-plan.json"), map[string]any{
		"user_intention":          "Add a right panel",
		"understands_user_intent": "clear",
	})

	got, err := root.Todos(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 2 || got.Completed != 1 {
		t.Fatalf("counts: total=%d completed=%d", got.Total, got.Completed)
	}
	if got.Items[0].Content != "Ship the panel" {
		t.Fatalf("content: %q", got.Items[0].Content)
	}
	if got.Plan == nil || got.Plan.UserIntention != "Add a right panel" {
		t.Fatalf("plan: %+v", got.Plan)
	}
	// The UI says how current the list is, so the timestamp must be present.
	if got.UpdatedAt == nil {
		t.Fatal("expected UpdatedAt from the file's mtime")
	}
}

// A session that never used the todo tool is the common case, and it must read
// as an empty list rather than an error that hides the rest of the panel.
func TestTodosMissingFileIsEmptyNotAnError(t *testing.T) {
	root := Root{Dir: t.TempDir()}
	got, err := root.Todos("session_ant_123_abc")
	if err != nil {
		t.Fatalf("missing todo file must not error: %v", err)
	}
	if len(got.Items) != 0 || got.Total != 0 {
		t.Fatalf("expected empty list, got %+v", got)
	}
}

// The session id becomes a filename, so a traversal attempt must not read
// outside the todos directory.
func TestTodosRejectsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}
	writeJSON(t, filepath.Join(dir, "secret.json"), []map[string]any{{"id": "1", "content": "leak"}})

	for _, id := range []string{"../secret", "..", "a/b", "a\\b", ""} {
		got, err := root.Todos(id)
		if err != nil {
			t.Fatalf("id %q: %v", id, err)
		}
		if len(got.Items) != 0 {
			t.Fatalf("id %q escaped the todos directory: %+v", id, got.Items)
		}
	}
}

func TestMemoriesForProject(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}
	workDir := "/Users/someone/Projects/thing"

	writeJSON(t, filepath.Join(dir, "memory", "projects", "aaa.json"), map[string]any{
		"memories": map[string]any{
			"m1": map[string]any{
				"id": "m1", "category": "fact", "content": "Lives in " + workDir,
				"created_at": "2026-08-01T10:00:00Z", "active": true, "trust": "high",
				"access_count": 3,
			},
			"m2": map[string]any{
				"id": "m2", "category": "preference", "content": "Prefers tabs",
				"created_at": "2026-08-20T10:00:00Z", "active": true,
			},
			// Inactive memories are retired and must not be shown.
			"m3": map[string]any{
				"id": "m3", "category": "fact", "content": "Old news",
				"created_at": "2026-08-21T10:00:00Z", "active": false,
			},
		},
	})
	// A different project's file must not be selected.
	writeJSON(t, filepath.Join(dir, "memory", "projects", "bbb.json"), map[string]any{
		"memories": map[string]any{
			"x1": map[string]any{
				"id": "x1", "category": "fact", "content": "Other project entirely",
				"created_at": "2026-08-25T10:00:00Z", "active": true,
			},
		},
	})

	got, err := root.Memories(workDir, 50)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 2 {
		t.Fatalf("expected 2 active memories, got %d (%+v)", got.Total, got.Items)
	}
	// Newest first: recent memories explain current behaviour.
	if got.Items[0].ID != "m2" {
		t.Fatalf("expected newest first, got %s", got.Items[0].ID)
	}
	if got.ByCategory["fact"] != 1 || got.ByCategory["preference"] != 1 {
		t.Fatalf("category counts: %+v", got.ByCategory)
	}
	for _, m := range got.Items {
		if m.ID == "x1" {
			t.Fatal("selected another project's memory file")
		}
	}
}

// Without a match the panel shows nothing rather than another project's notes,
// which would be actively misleading.
func TestMemoriesUnknownProjectReturnsEmpty(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}
	writeJSON(t, filepath.Join(dir, "memory", "projects", "aaa.json"), map[string]any{
		"memories": map[string]any{
			"m1": map[string]any{"id": "m1", "content": "Unrelated", "active": true},
		},
	})
	got, err := root.Memories("/somewhere/never/seen", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 0 {
		t.Fatalf("expected no memories, got %+v", got.Items)
	}
}

func TestMemoriesRespectsLimit(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}
	workDir := "/w/proj"
	mem := map[string]any{}
	for i := range 10 {
		id := string(rune('a' + i))
		mem[id] = map[string]any{
			"id": id, "category": "fact", "content": "in " + workDir,
			"created_at": "2026-08-0" + string(rune('1'+i%9)) + "T10:00:00Z", "active": true,
		}
	}
	writeJSON(t, filepath.Join(dir, "memory", "projects", "a.json"), map[string]any{"memories": mem})

	got, err := root.Memories(workDir, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 3 {
		t.Fatalf("limit not applied: %d items", len(got.Items))
	}
	// Total reports the whole store so the UI can say "3 of 10".
	if got.Total != 10 {
		t.Fatalf("expected total 10, got %d", got.Total)
	}
}

// An empty root is what a machine without ~/.jcode looks like. It must be inert.
func TestEmptyRootIsInert(t *testing.T) {
	var root Root
	todos, err := root.Todos("session_a_1_b")
	if err != nil || len(todos.Items) != 0 {
		t.Fatalf("todos: %v %+v", err, todos)
	}
	mem, err := root.Memories("/x", 10)
	if err != nil || len(mem.Items) != 0 {
		t.Fatalf("memories: %v %+v", err, mem)
	}
}

// Token usage is the panel's headline number, and the harness only emits it
// during a live turn. Reading jcode's session file is what makes it real for a
// session that has already finished, which is most of the ones a user opens.
func TestUsageReadsRecordedTokenCounts(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}
	id := "session_ant_1_a"

	// Shaped exactly like a real file: usage rides on assistant messages, and
	// most of a long session's context arrives as cache reads.
	writeJSON(t, filepath.Join(dir, "sessions", id+".json"), map[string]any{
		"model": "claude-opus-5",
		"messages": []map[string]any{
			{"role": "user", "content": "hi"},
			{"role": "assistant", "token_usage": map[string]any{
				"input_tokens": 100, "output_tokens": 50,
				"cache_read_input_tokens": 1000, "cache_creation_input_tokens": 200,
			}},
			{"role": "assistant", "token_usage": map[string]any{
				"input_tokens": 300, "output_tokens": 70,
				"cache_read_input_tokens": 5000, "cache_creation_input_tokens": 100,
			}},
		},
	})

	got, err := root.Usage(id)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("expected recorded usage")
	}
	// The latest turn describes the context as it stands, so counts replace
	// rather than accumulate: 300 + 5000 + 100.
	if got.ContextTokens != 5400 {
		t.Errorf("ContextTokens = %d, want 5400", got.ContextTokens)
	}
	// Cache reads are most of a long session's context and cannot be omitted.
	if got.CacheReadTokens != 5000 {
		t.Errorf("CacheReadTokens = %d, want 5000", got.CacheReadTokens)
	}
	if got.PeakContextTokens != 5400 {
		t.Errorf("PeakContextTokens = %d, want 5400", got.PeakContextTokens)
	}
	// Output accumulates: it is a cost signal, not an occupancy one.
	if got.TotalOutputTokens != 120 {
		t.Errorf("TotalOutputTokens = %d, want 120", got.TotalOutputTokens)
	}
	if got.Turns != 2 || got.Model != "claude-opus-5" {
		t.Errorf("turns=%d model=%q", got.Turns, got.Model)
	}
}

// The peak is the only honest scale available, so it must survive a later turn
// that compacted the context down.
func TestUsageKeepsThePeakAfterContextShrinks(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}
	id := "session_ant_2_b"

	writeJSON(t, filepath.Join(dir, "sessions", id+".json"), map[string]any{
		"messages": []map[string]any{
			{"role": "assistant", "token_usage": map[string]any{
				"input_tokens": 0, "cache_read_input_tokens": 90000, "output_tokens": 10,
			}},
			// A /compact drops the context sharply.
			{"role": "assistant", "token_usage": map[string]any{
				"input_tokens": 0, "cache_read_input_tokens": 4000, "output_tokens": 10,
			}},
		},
	})

	got, err := root.Usage(id)
	if err != nil || got == nil {
		t.Fatalf("usage: %v %+v", err, got)
	}
	if got.ContextTokens != 4000 {
		t.Errorf("ContextTokens = %d, want the current 4000", got.ContextTokens)
	}
	if got.PeakContextTokens != 90000 {
		t.Errorf("PeakContextTokens = %d, want 90000", got.PeakContextTokens)
	}
}

func TestUsageAbsentForSessionsThatNeverRan(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}

	// No file at all.
	got, err := root.Usage("session_ant_3_c")
	if err != nil || got != nil {
		t.Fatalf("missing file: %v %+v", err, got)
	}

	// A file whose messages carry no usage: created but never used.
	writeJSON(t, filepath.Join(dir, "sessions", "session_ant_4_d.json"), map[string]any{
		"messages": []map[string]any{{"role": "user", "content": "hi"}},
	})
	got, err = root.Usage("session_ant_4_d")
	if err != nil || got != nil {
		t.Fatalf("no usage recorded: %v %+v", err, got)
	}
}

func TestUsageRejectsPathTraversal(t *testing.T) {
	root := Root{Dir: t.TempDir()}
	for _, id := range []string{"../etc/passwd", "a/b", ""} {
		got, err := root.Usage(id)
		if err != nil || got != nil {
			t.Errorf("id %q escaped: %v %+v", id, err, got)
		}
	}
}

// A model name does not determine the context window: this machine has
// `model[1m]` variants, and real sessions on claude-sonnet-5 reached 804,324
// tokens against a table that claimed 200,000. Guessing produced percentages
// over 100, so no window may be claimed from the name alone.
func TestWindowIsNeverGuessedFromTheModelName(t *testing.T) {
	for _, model := range []string{
		"claude-opus-5", "claude-sonnet-5", "claude-sonnet-4-6[1m]",
		"gpt-5.5", "gemini-2.5-pro", "", "anything-else",
	} {
		if got := WindowFor(model); got.Tokens != 0 || got.Source != "" {
			t.Errorf("WindowFor(%q) = %+v, want an unknown window", model, got)
		}
	}
}

// Telling an artefact from real work.
//
// jcode creates a session on the first attach of every connection, and 1,179 of
// those were on this machine. They cannot be told from real sessions by their
// metadata: same status, same directory, no title. Size does not separate them
// either, since the smallest genuine session here is 1,358 bytes and the largest
// artefact is 4,577. Only the transcript's shape does.

func writeSession(t *testing.T, dir, id string, messages string) {
	t.Helper()
	writeRaw(t, filepath.Join(dir, "sessions", id+".json"),
		`{"id":"`+id+`","messages":[`+messages+`]}`)
}

func writeRaw(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSessionStartedRecognisesRealWork(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}

	// The artefact: one injected reminder, carrying role "user" but marked as a
	// system message, and nothing else.
	writeSession(t, dir, "session_a_1_a",
		`{"role":"user","display_role":"system","content":"<system-reminder>context</system-reminder>"}`)
	if got := root.SessionStarted("session_a_1_a"); !got.Known || got.Started {
		t.Errorf("an attach artefact = %+v, want a known, unstarted session", got)
	}

	// A real prompt, even with no reply yet.
	writeSession(t, dir, "session_b_1_b",
		`{"role":"user","display_role":"system","content":"<system-reminder>x</system-reminder>"},`+
			`{"role":"user","content":"please do the thing"}`)
	if got := root.SessionStarted("session_b_1_b"); !got.Started {
		t.Errorf("a real prompt = %+v, want started", got)
	}

	// A reply is unambiguous.
	writeSession(t, dir, "session_c_1_c",
		`{"role":"user","display_role":"system","content":"x"},{"role":"assistant","content":"done"}`)
	if got := root.SessionStarted("session_c_1_c"); !got.Started {
		t.Errorf("an assistant reply = %+v, want started", got)
	}
}

// An unreadable or missing file must not be reported as an artefact: hiding a
// session the user has is worse than showing one they do not want.
func TestSessionStartedIsUnknownRatherThanFalse(t *testing.T) {
	root := Root{Dir: t.TempDir()}
	if got := root.SessionStarted("session_missing_1_a"); got.Known {
		t.Errorf("a missing file = %+v, want unknown", got)
	}
	for _, id := range []string{"../escape", "a/b", ""} {
		if got := root.SessionStarted(id); got.Known || got.Started {
			t.Errorf("id %q = %+v, want unknown", id, got)
		}
	}
}

// A long transcript must never be judged by its opening bytes alone.
func TestSessionStartedDoesNotHideALongTranscript(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}

	// A reminder large enough to fill the head, with the real exchange past it.
	padding := strings.Repeat("x", transcriptHeadBytes*2)
	writeSession(t, dir, "session_long_1_a",
		`{"role":"user","display_role":"system","content":"`+padding+`"},`+
			`{"role":"assistant","content":"the actual reply"}`)

	if got := root.SessionStarted("session_long_1_a"); !got.Started {
		t.Errorf("a long transcript = %+v, want started rather than hidden", got)
	}
}

// The verdict is cached by modification time, so a session that gains its first
// real turn must be reclassified rather than staying hidden.
func TestSessionStartedNoticesASessionComingToLife(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}
	id := "session_wake_1_a"

	writeSession(t, dir, id, `{"role":"user","display_role":"system","content":"reminder"}`)
	if got := root.SessionStarted(id); got.Started {
		t.Fatalf("before use = %+v, want unstarted", got)
	}

	// Rewrite with a real exchange. The size changes, which is part of the key.
	writeSession(t, dir, id,
		`{"role":"user","display_role":"system","content":"reminder"},`+
			`{"role":"assistant","content":"now it has run"}`)
	if got := root.SessionStarted(id); !got.Started {
		t.Errorf("after use = %+v, want started", got)
	}
}

// writeMemoryLog writes a jcode memory event log: the record that ties a set of
// memory ids to the session, and so the directory, that produced them.
func writeMemoryLog(t *testing.T, path string, events []map[string]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, e := range events {
		data, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeSessionMeta writes jcode's session metadata database, which is how a
// session id resolves to a working directory.
func writeSessionMeta(t *testing.T, dir string, sessions map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "session-metadata-v1.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE recent_sessions (
		session_id TEXT PRIMARY KEY NOT NULL,
		working_dir TEXT,
		generated_title TEXT,
		custom_title TEXT,
		todo_title TEXT,
		updated_at_ms INTEGER NOT NULL,
		last_active_at_ms INTEGER,
		saved INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	for id, wd := range sessions {
		if _, err := db.Exec(
			`INSERT INTO recent_sessions (session_id, working_dir, updated_at_ms) VALUES (?, ?, 0)`,
			id, wd); err != nil {
			t.Fatal(err)
		}
	}
}

// A memory file is one project's store. When jcode's log shows that most of a
// file's memories came from one directory, a second directory that merely
// touched it must not also receive it: that is how one project came to display
// another's memories.
func TestMemoriesFileBelongsToItsDominantProject(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}
	const owner = "/Users/someone/Projects/owner"
	const tourist = "/Users/someone/Projects/tourist"

	writeSessionMeta(t, dir, map[string]string{
		"s-owner":   owner,
		"s-tourist": tourist,
	})
	writeJSON(t, filepath.Join(dir, "memory", "projects", "shared.json"), map[string]any{
		"memories": map[string]any{
			"m1": map[string]any{"id": "m1", "category": "fact", "content": "one", "active": true},
			"m2": map[string]any{"id": "m2", "category": "fact", "content": "two", "active": true},
			"m3": map[string]any{"id": "m3", "category": "fact", "content": "three", "active": true},
		},
	})
	writeMemoryLog(t, filepath.Join(dir, "logs", "memory-events-2026-08-01.jsonl"), []map[string]any{
		{"event": "marked_known", "detail": map[string]any{
			"target_session": "s-owner", "memory_ids": []string{"m1", "m2"}}},
		// The tourist's single stray write must not win the file. A session's
		// recorded working directory can drift, so one hit is not ownership.
		{"event": "marked_known", "detail": map[string]any{
			"target_session": "s-tourist", "memory_ids": []string{"m3"}}},
	})

	got, err := root.Memories(owner, 50)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 3 {
		t.Fatalf("owner should see its store, got %d", got.Total)
	}

	got, err = root.Memories(tourist, 50)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 0 {
		t.Fatalf("tourist leaked %d of another project's memories: %+v", got.Total, got.Items)
	}
}

// A parent directory must not inherit a child's memories. Matching a path by
// substring made /Users/someone/Projects match every project beneath it.
func TestMemoriesParentDirectoryDoesNotInheritChild(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}
	const parent = "/Users/someone/Projects"
	const child = parent + "/thing"

	writeJSON(t, filepath.Join(dir, "memory", "projects", "child.json"), map[string]any{
		"memories": map[string]any{
			"m1": map[string]any{
				"id": "m1", "category": "fact", "content": "Built in " + child, "active": true,
			},
		},
	})

	got, err := root.Memories(child, 50)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 1 {
		t.Fatalf("child should see its own memory, got %d", got.Total)
	}

	got, err = root.Memories(parent, 50)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 0 {
		t.Fatalf("parent inherited %d of the child's memories: %+v", got.Total, got.Items)
	}
}

// A memory that names two projects is evidence about neither. Counting a bare
// mention let whichever directory was asked about first claim the file.
func TestMemoriesAmbiguousMentionClaimsNothing(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}
	const a = "/Users/someone/Projects/alpha"
	const b = "/Users/someone/Projects/beta"

	writeJSON(t, filepath.Join(dir, "memory", "projects", "both.json"), map[string]any{
		"memories": map[string]any{
			"m1": map[string]any{
				"id": "m1", "category": "fact", "active": true,
				"content": "The shell moved from " + a + " to " + b,
			},
		},
	})

	for _, d := range []string{a, b} {
		got, err := root.Memories(d, 50)
		if err != nil {
			t.Fatal(err)
		}
		if got.Total != 0 {
			t.Fatalf("%s claimed an ambiguous file: %+v", d, got.Items)
		}
	}
}

func TestMemoriesWithHintsFindsActualProjectAcrossPollutedStores(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}
	const manager = "/Users/someone/Projects/jcode-manager"
	const idg = "/Users/someone/Projects/idg-integration-hub"

	writeSessionMeta(t, dir, map[string]string{
		"s-manager": manager,
		"s-idg":     idg,
	})
	writeJSON(t, filepath.Join(dir, "memory", "projects", "polluted.json"), map[string]any{
		"memories": map[string]any{
			"m1": map[string]any{
				"id": "m1", "category": "fact", "source": "s-manager", "active": true,
				"content": "The robot should stay visible in the Jcode Manager panel.",
			},
			"m2": map[string]any{
				"id": "m2", "category": "fact", "source": "s-manager", "active": true,
				"content": "HDFC BGV pushes must verify RippleHire custom-field writes after the update.",
			},
			"m3": map[string]any{
				"id": "m3", "category": "fact", "source": "s-idg", "active": true,
				"content": "Manual override should re-read RH fields before reporting success.",
			},
		},
	})

	got, err := root.MemoriesWithHints(manager, []string{"Daily Cron - HDFC"}, 50)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, item := range got.Items {
		ids[item.ID] = true
	}
	if !ids["m2"] || !ids["m3"] || ids["m1"] {
		t.Fatalf("expected only idg memories from polluted store, got %+v", got.Items)
	}
}

func TestMemoriesWithHintsTreatsJcodeCWDAsWeakEvidence(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}
	const manager = "/Users/someone/Projects/jcode-manager"

	writeSessionMeta(t, dir, map[string]string{"s-manager": manager})
	writeJSON(t, filepath.Join(dir, "memory", "projects", "jcode.json"), map[string]any{
		"memories": map[string]any{
			"m1": map[string]any{
				"id": "m1", "category": "fact", "source": "s-manager", "active": true,
				"content": "The force open button belongs to Jcode Manager.",
			},
			"m2": map[string]any{
				"id": "m2", "category": "fact", "source": "s-manager", "active": true,
				"content": "RH12345 exposed an EPFO classification gap.",
			},
		},
	})

	got, err := root.MemoriesWithHints(manager, []string{"JM"}, 50)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 1 || got.Items[0].ID != "m1" {
		t.Fatalf("jcode panel should exclude RHID memory despite jcode cwd: %+v", got.Items)
	}
}

/**
 * A path mention must not override the hinted project.
 *
 * When the Manager group says "Console" and jcode recorded the cwd as
 * jcode-manager, the recorded path is the unreliable half: it is the pollution
 * the hint exists to correct. Admitting a memory because it names that path put
 * jcode-manager notes into the Console and Work-Platform panels, which the real
 * /insights endpoint showed as 3 and 4 leaked entries.
 */
func TestMemoriesWithHintsIgnorePathMentionsOfADisagreeingCWD(t *testing.T) {
	dir := t.TempDir()
	root := Root{Dir: dir}
	const manager = "/Users/someone/Projects/jcode-manager"

	writeSessionMeta(t, dir, map[string]string{"s-manager": manager})
	writeJSON(t, filepath.Join(dir, "memory", "projects", "polluted.json"), map[string]any{
		"memories": map[string]any{
			"m1": map[string]any{
				"id": "m1", "category": "fact", "source": "s-manager", "active": true,
				"content": "jcode-manager is located at " + manager + " and holds a Go backend.",
			},
			"m2": map[string]any{
				"id": "m2", "category": "fact", "source": "s-manager", "active": true,
				"content": "The console-app workflow proxy needs an authenticated browser session.",
			},
		},
	})

	got, err := root.MemoriesWithHints(manager, []string{"Console"}, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range got.Items {
		if item.ID == "m1" {
			t.Fatalf("a jcode-manager memory leaked into the Console panel: %+v", got.Items)
		}
	}
	if got.Total != 1 || got.Items[0].ID != "m2" {
		t.Fatalf("expected only the console memory, got %+v", got.Items)
	}
}
