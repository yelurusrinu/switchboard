package codex

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

/*
 * Reading a thread back from the CLI's own files.
 *
 * The fixture below is the shape a real rollout has, copied from one the
 * installed CLI wrote rather than invented: `response_item` lines carrying a
 * message with a role and a content array, interleaved with reasoning items
 * that hold no readable text, developer messages that are the harness talking
 * to the model, and context blocks the CLI injects with role "user".
 *
 * That last kind is the one that matters. They are indistinguishable from a
 * real prompt by role alone, and left in they put
 * "<environment_context><cwd>/private/tmp</cwd>..." in the transcript where a
 * person's own words belong.
 */

func writeRollout(t *testing.T, threadID string, lines ...string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)

	dir := filepath.Join(home, "sessions", "2026", "09", "07")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rollout-2026-09-07T00-28-33-"+threadID+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func message(ts, role, text string) string {
	return `{"timestamp":"` + ts + `","type":"response_item","payload":` +
		`{"type":"message","role":"` + role + `","content":[{"type":"input_text","text":` +
		quote(text) + `}]}}`
}

func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func TestHistoryReadsTheConversation(t *testing.T) {
	writeRollout(t, "thread-1",
		`{"timestamp":"2026-09-07T00:00:00.000Z","type":"session_meta","payload":{"id":"thread-1"}}`,
		message("2026-09-07T00:00:01.000Z", "user", "TEST CODEX"),
		message("2026-09-07T00:00:02.000Z", "assistant", "Codex is working. How can I help?"),
	)

	entries, err := History("thread-1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries: %+v", len(entries), entries)
	}
	if entries[0].Role != "user" || entries[0].Text != "TEST CODEX" {
		t.Fatalf("first entry = %+v", entries[0])
	}
	if entries[1].Role != "assistant" {
		t.Fatalf("second entry = %+v", entries[1])
	}
	// Oldest first: a transcript is read downwards.
	if !entries[0].At.Before(entries[1].At) {
		t.Fatal("entries are not in the order they were said")
	}
}

/*
 * The harness talks to the model in the same file.
 *
 * Sandbox rules, skill instructions and plugin lists arrive as `developer`
 * messages. Showing them buries the conversation in machinery nobody wrote.
 */
func TestHistoryDropsWhatTheHarnessSaid(t *testing.T) {
	writeRollout(t, "thread-2",
		message("2026-09-07T00:00:01.000Z", "developer", "<permissions instructions>Filesystem sandboxing..."),
		message("2026-09-07T00:00:02.000Z", "user", "the real question"),
	)

	entries, _ := History("thread-2", 0)
	if len(entries) != 1 || entries[0].Text != "the real question" {
		t.Fatalf("entries = %+v", entries)
	}
}

/*
 * Context blocks injected with role "user".
 *
 * These cannot be told from a real prompt by role, and the CLI concatenates
 * several into one turn: a real thread had "<recommended_plugins>...</...>"
 * followed by an entire "<environment_context>". A first version required the
 * message to END with its own closing tag, so that one was shown as something
 * the user had apparently typed.
 */
func TestHistoryDropsInjectedContext(t *testing.T) {
	writeRollout(t, "thread-3",
		message("2026-09-07T00:00:01.000Z", "user", "<environment_context>\n<cwd>/private/tmp</cwd>\n</environment_context>"),
		message("2026-09-07T00:00:02.000Z", "user",
			"<recommended_plugins>\nsome plugins\n</recommended_plugins>\n<environment_context>\n<cwd>/tmp</cwd>\n</environment_context>"),
		message("2026-09-07T00:00:03.000Z", "user", "what a person actually typed"),
	)

	entries, _ := History("thread-3", 0)
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want only the real prompt: %+v", len(entries), entries)
	}
	if entries[0].Text != "what a person actually typed" {
		t.Fatalf("entry = %+v", entries[0])
	}
}

/*
 * A prompt that merely starts with a bracket is not an injection.
 *
 * "<3 attempts left" opens with "<" and is something a person could type.
 * Requiring a tag-shaped name is what separates the two.
 */
func TestHistoryKeepsAPromptThatStartsWithABracket(t *testing.T) {
	writeRollout(t, "thread-4",
		message("2026-09-07T00:00:01.000Z", "user", "<3 attempts left, please hurry"),
		message("2026-09-07T00:00:02.000Z", "user", "a < b and b > c"),
	)

	entries, _ := History("thread-4", 0)
	if len(entries) != 2 {
		t.Fatalf("a real prompt was filtered: %+v", entries)
	}
}

/*
 * Only `message` items are conversation.
 *
 * Reasoning items usually carry encrypted content and no readable text, so
 * dropping them falls out of the empty-text check. That is not enough to rely
 * on: a reasoning item with a summary would otherwise appear as though the
 * assistant had said it, and the CLI's schema is not a contract. The type is
 * checked explicitly, and this fixture has text to prove the type is what
 * excludes it.
 */
func TestHistorySkipsAnythingThatIsNotAMessage(t *testing.T) {
	writeRollout(t, "thread-5",
		`{"timestamp":"2026-09-07T00:00:01.000Z","type":"response_item","payload":{"type":"reasoning","role":"assistant","content":[{"type":"text","text":"a private chain of thought"}]}}`,
		`{"timestamp":"2026-09-07T00:00:02.000Z","type":"response_item","payload":{"type":"function_call","role":"assistant","content":[{"type":"text","text":"shell(ls)"}]}}`,
		message("2026-09-07T00:00:03.000Z", "assistant", "the answer"),
	)

	entries, _ := History("thread-5", 0)
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want only the message: %+v", len(entries), entries)
	}
	if entries[0].Text != "the answer" {
		t.Fatalf("entry = %+v", entries[0])
	}
}

/*
 * A CLI release that adds a frame must not empty the transcript.
 *
 * Unknown line types and unparseable payloads are skipped rather than treated
 * as failures, because most of this file's schema is not a contract.
 */
func TestHistorySurvivesUnknownAndBrokenLines(t *testing.T) {
	writeRollout(t, "thread-6",
		`{"timestamp":"2026-09-07T00:00:01.000Z","type":"world_state","payload":{"anything":true}}`,
		`not json at all`,
		`{"timestamp":"2026-09-07T00:00:02.000Z","type":"response_item","payload":"a string, not an object"}`,
		message("2026-09-07T00:00:03.000Z", "user", "still here"),
	)

	entries, err := History("thread-6", 0)
	if err != nil {
		t.Fatalf("a broken line failed the whole read: %v", err)
	}
	if len(entries) != 1 || entries[0].Text != "still here" {
		t.Fatalf("entries = %+v", entries)
	}
}

/*
 * A session created but never run has no file yet, which is a normal state
 * rather than an error: the transcript shows nothing where the conversation
 * will go.
 */
func TestHistoryOnAThreadWithNoFile(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())

	entries, err := History("never-ran", 0)
	if err != nil {
		t.Fatalf("a missing thread was an error: %v", err)
	}
	if entries == nil {
		t.Fatal("entries must be an empty slice, never nil: the UI maps over it")
	}
	if len(entries) != 0 {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestHistoryOnAnEmptyThreadID(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	if entries, err := History("", 0); err != nil || len(entries) != 0 {
		t.Fatalf("History(\"\") = %+v, %v", entries, err)
	}
}

/*
 * A long thread returns its tail.
 *
 * The recent turns are the ones being read, and a thread can run to thousands
 * of messages.
 */
func TestHistoryReturnsTheMostRecentTurns(t *testing.T) {
	lines := []string{}
	for i := 0; i < 10; i++ {
		lines = append(lines, message(
			"2026-09-07T00:00:0"+string(rune('0'+i))+".000Z", "user", "message "+string(rune('0'+i))))
	}
	writeRollout(t, "thread-7", lines...)

	entries, _ := History("thread-7", 3)
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want the last 3", len(entries))
	}
	// The tail, not the head: the newest turns are what a reader wants.
	if entries[2].Text != "message 9" {
		t.Fatalf("last entry = %+v, want the newest", entries[2])
	}
}

/*
 * The rollout is found by walking rather than by computing a path.
 *
 * The file name carries the timestamp of the thread's first turn, which this
 * package does not know, and the date directories are the CLI's business.
 */
func TestFindRolloutLocatesAThreadInAnyDateDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)

	deep := filepath.Join(home, "sessions", "2027", "01", "15")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(deep, "rollout-2027-01-15T09-00-00-buried.jsonl")
	if err := os.WriteFile(want, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := FindRollout("buried"); got != want {
		t.Fatalf("FindRollout = %q, want %q", got, want)
	}
	if got := FindRollout("nothing-like-this"); got != "" {
		t.Fatalf("FindRollout for an unknown thread = %q, want empty", got)
	}
}

/*
 * Long lines must not truncate the read.
 *
 * These carry whole tool outputs and base instructions; a default scanner
 * buffer would stop partway through and look exactly like a short thread.
 */
func TestHistoryReadsVeryLongLines(t *testing.T) {
	huge := strings.Repeat("x", 300*1024)
	writeRollout(t, "thread-8",
		message("2026-09-07T00:00:01.000Z", "assistant", huge),
		message("2026-09-07T00:00:02.000Z", "user", "after the big one"),
	)

	entries, _ := History("thread-8", 0)
	if len(entries) != 2 {
		t.Fatalf("a long line stopped the read: got %d entries", len(entries))
	}
	if entries[1].Text != "after the big one" {
		t.Fatalf("the line after a long one was lost: %+v", entries[1])
	}
}

/*
 * Transcript sizes.
 *
 * The sidebar shows a size beside every session, and every Codex row read 0 B
 * however long the conversation had grown: measured against the real store,
 * 35 of 35 Codex sessions reported zero while jcode and Claude Code rows
 * reported real figures. A comment in the API layer had asserted the CLI kept
 * its thread somewhere unreadable, which was never true.
 */

// A real thread id: a uuid, whose own dashes are the trap here. Splitting the
// file name on "-" and taking the last field yields "84824cb42c14", not the id.
const realThread = "01a07acc-9a5f-7961-a5b3-84824cb42c14"

func TestTranscriptBytesMeasuresAThread(t *testing.T) {
	path := writeRollout(t, realThread, message("2026-09-07T00:28:33Z", "user", "hello"))

	want, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	sizes := TranscriptBytes()
	if got := sizes[realThread]; got != want.Size() {
		t.Fatalf("thread size = %d, want %d (keys: %v)", got, want.Size(), keysOf(sizes))
	}
}

func TestTranscriptBytesKeepsTheWholeUUID(t *testing.T) {
	writeRollout(t, realThread, message("2026-09-07T00:28:33Z", "user", "hello"))

	sizes := TranscriptBytes()
	if _, ok := sizes[realThread]; !ok {
		t.Fatalf("full uuid missing from %v", keysOf(sizes))
	}
	// The trailing field alone must not be mistaken for a thread id: a lookup
	// by the real id would then miss and the row would read 0 B again.
	if _, ok := sizes["84824cb42c14"]; ok {
		t.Fatal("indexed by the last dash-separated field rather than the uuid")
	}
}

// Absent, not zero: a caller can then tell "never run" from "ran and wrote
// nothing", which are different things to show a person.
func TestTranscriptBytesOmitsAThreadWithNoFile(t *testing.T) {
	writeRollout(t, realThread, message("2026-09-07T00:28:33Z", "user", "hello"))

	sizes := TranscriptBytes()
	if _, ok := sizes["01a07acc-0000-0000-0000-000000000000"]; ok {
		t.Fatal("a thread with no rollout was reported as present")
	}
}

func TestTranscriptBytesMeasuresEveryThread(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	dir := filepath.Join(home, "sessions", "2026", "09", "07")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	ids := []string{
		"01a07acc-9a5f-7961-a5b3-84824cb42c14",
		"01a07ae1-9736-7d40-9f23-b04136bcdd50",
	}
	for i, id := range ids {
		body := strings.Repeat("x", 100*(i+1))
		name := filepath.Join(dir, "rollout-2026-09-07T00-28-3"+string(rune('0'+i))+"-"+id+".jsonl")
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	sizes := TranscriptBytes()
	if len(sizes) != 2 {
		t.Fatalf("measured %d threads, want 2: %v", len(sizes), keysOf(sizes))
	}
	if sizes[ids[0]] != 100 || sizes[ids[1]] != 200 {
		t.Fatalf("sizes = %d/%d, want 100/200", sizes[ids[0]], sizes[ids[1]])
	}
}

// A stray file is skipped rather than counted under a nonsense id.
func TestTranscriptBytesIgnoresUnrelatedFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	dir := filepath.Join(home, "sessions", "2026", "09", "07")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// The last two matter most: a crash can leave a partial write beside the
	// real rollout, and both names carry the thread's uuid. Counted, one would
	// overwrite the genuine size in the map and the row would show the size of
	// a fragment as if it were the conversation.
	for _, name := range []string{
		"notes.txt",
		"rollout-broken.jsonl",
		"history.jsonl",
		"rollout-2026-09-07T00-28-33-" + realThread + ".jsonl.tmp",
		"backup-" + realThread + ".jsonl",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if sizes := TranscriptBytes(); len(sizes) != 0 {
		t.Fatalf("unrelated files were measured: %v", keysOf(sizes))
	}
}

func TestTranscriptBytesSurvivesAMissingRoot(t *testing.T) {
	t.Setenv("CODEX_HOME", filepath.Join(t.TempDir(), "does-not-exist"))

	if sizes := TranscriptBytes(); len(sizes) != 0 {
		t.Fatalf("want no sizes, got %v", keysOf(sizes))
	}
}

func keysOf(m map[string]int64) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
