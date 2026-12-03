package codex

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

/*
Frame parsing is tested against real captured output rather than invented
shapes. Every line below was emitted by codex-cli 0.146.0; a test built from
what the wire format ought to look like proves only that the parser matches the
guess.
*/

func TestParsesTheThreadIdFromTheOpeningFrame(t *testing.T) {
	_, thread, _ := parseLine([]byte(`{"type":"thread.started","thread_id":"01a07670-001c-72c3-b9a6-8e78780083ed"}`))
	if thread != "01a07670-001c-72c3-b9a6-8e78780083ed" {
		t.Fatalf("the thread id is what makes a session resumable, got %q", thread)
	}
}

func TestParsesAnAssistantMessage(t *testing.T) {
	event, _, _ := parseLine([]byte(`{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"X"}}`))
	if event == nil || event.Kind != "assistant" || event.Text != "X" {
		t.Fatalf("want an assistant event carrying the text, got %+v", event)
	}
}

func TestParsesACommandExecution(t *testing.T) {
	line := `{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"echo hello","exit_code":0,"status":"completed","aggregated_output":"hello\n"}}`
	event, _, _ := parseLine([]byte(line))
	if event == nil || event.Kind != "tool" || event.Text != "echo hello" {
		t.Fatalf("want a tool event naming the command, got %+v", event)
	}
}

func TestParsesUsageFromTheClosingFrame(t *testing.T) {
	line := `{"type":"turn.completed","usage":{"input_tokens":17895,"cached_input_tokens":14080,"output_tokens":5}}`
	_, _, u := parseLine([]byte(line))
	if u == nil || u.Input != 17895 || u.Output != 5 {
		t.Fatalf("want the token counts, got %+v", u)
	}
}

/*
Unknown frames are ignored rather than treated as errors.

The CLI emits progress chatter whose shape is not a contract, so a runtime that
failed on an unrecognised frame would break on the next CLI release rather than
on anything the user did.
*/
func TestIgnoresFramesItDoesNotKnow(t *testing.T) {
	for _, line := range []string{
		`{"type":"turn.started"}`,
		`{"type":"item.started","item":{"type":"command_execution"}}`,
		`{"type":"something.invented.later"}`,
		`not json at all`,
		``,
	} {
		event, thread, u := parseLine([]byte(line))
		if event != nil || thread != "" || u != nil {
			t.Fatalf("line %q should have been ignored, got %+v %q %+v", line, event, thread, u)
		}
	}
}

/*
The resumed and fresh invocations differ, and not only in the subcommand.

`codex exec resume <id> -C <dir>` is rejected by the CLI with a usage error, so
the working directory has to come from the process on a resume. Getting this
wrong fails every second turn while the first still works, which is the kind of
bug that reaches a user.
*/
func TestResumingOmitsTheDirectoryFlag(t *testing.T) {
	fresh := argsFor("", "/tmp/work", "", "hello")
	if !contains(fresh, "-C") {
		t.Fatal("a fresh turn should pass -C")
	}
	if contains(fresh, "resume") {
		t.Fatal("a fresh turn is not a resume")
	}

	resumed := argsFor("thread-1", "/tmp/work", "", "hello")
	if contains(resumed, "-C") {
		t.Fatal("-C after resume is rejected by the CLI")
	}
	if !contains(resumed, "resume") || !contains(resumed, "thread-1") {
		t.Fatalf("a resumed turn must name its thread, got %v", resumed)
	}
}

func TestModelIsOmittedWhenUnset(t *testing.T) {
	// Omitted rather than defaulted, so the CLI's own choice applies instead of
	// this package inventing one that then drifts from it.
	if contains(argsFor("", "/tmp", "", "hi"), "--model") {
		t.Fatal("no --model should be sent when none was chosen")
	}
	if !contains(argsFor("", "/tmp", "o3", "hi"), "--model") {
		t.Fatal("a chosen model must be passed")
	}
}

func contains(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

/*
Live check against the installed CLI.

Skipped when codex is absent or not logged in, so the suite stays green on a
machine without it, but run for real when it is there: the parser above is only
as good as the frames it was built from.
*/
func TestLiveTurnAgainstTheRealCLI(t *testing.T) {
	if testing.Short() {
		t.Skip("live test; runs a real CLI turn")
	}
	if _, err := exec.LookPath(Binary); err != nil {
		t.Skip("codex is not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if ok, _ := LoggedIn(ctx); !ok {
		t.Skip("codex is not logged in")
	}

	session := NewSession("test-session", t.TempDir())
	turn, err := session.Send(ctx, "Reply with exactly: PONG", nil)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if !strings.Contains(turn.Reply, "PONG") {
		t.Fatalf("want the reply text, got %q", turn.Reply)
	}
	if session.ThreadID() == "" {
		t.Fatal("a completed turn must leave a resumable thread id")
	}
	if turn.InputTokens == 0 {
		t.Fatal("usage should have been reported")
	}
}

/*
A second turn continues the first.

The resumed invocation is a different command line, so this is the path most
likely to be wrong while the first turn still works. Asking the model what it
just said is the cheapest proof that context actually carried.
*/
func TestLiveResumeKeepsContext(t *testing.T) {
	if testing.Short() {
		t.Skip("live test; runs two real CLI turns")
	}
	if _, err := exec.LookPath(Binary); err != nil {
		t.Skip("codex is not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if ok, _ := LoggedIn(ctx); !ok {
		t.Skip("codex is not logged in")
	}

	session := NewSession("resume-session", t.TempDir())
	if _, err := session.Send(ctx, "Remember the word BANANA. Reply with just: ok", nil); err != nil {
		t.Fatalf("first turn: %v", err)
	}
	thread := session.ThreadID()
	if thread == "" {
		t.Fatal("no thread id to resume")
	}

	second, err := session.Send(ctx, "What word did I ask you to remember? One word.", nil)
	if err != nil {
		t.Fatalf("second turn: %v", err)
	}
	if !strings.Contains(strings.ToUpper(second.Reply), "BANANA") {
		t.Fatalf("context did not carry across the resume, got %q", second.Reply)
	}
	if session.ThreadID() != thread {
		t.Fatalf("resuming must stay on the same thread, was %q now %q", thread, session.ThreadID())
	}
}

/*
 * The version line, which is not only a version.
 *
 * `codex --version` answers "codex-cli 0.146.0". Returning that whole string
 * meant Settings rendered "Codex codex-cli 0.146.0", because every caller
 * names the product itself and then prints this after it.
 */
func TestParseVersion(t *testing.T) {
	cases := []struct {
		name string
		out  string
		want string
	}{
		{"the line the installed CLI actually prints", "codex-cli 0.146.0\n", "0.146.0"},
		{"a bare version is already the answer", "0.147.0", "0.147.0"},
		{"a v prefix is still a version", "codex-cli v1.0.0", "v1.0.0"},
		{
			// Passed through rather than guessed at: eating the first word of
			// something unrecognised would hide the CLI's real answer.
			"an unrecognised line is left alone",
			"codex build unknown",
			"codex build unknown",
		},
		{"empty stays empty", "  \n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseVersion(tc.out); got != tc.want {
				t.Fatalf("parseVersion(%q) = %q, want %q", tc.out, got, tc.want)
			}
		})
	}
}

/*
 * The model's summarised thinking reaches the transcript.
 *
 * Dropped before, so a Codex turn at high reasoning effort showed a pause and
 * then an answer, where the same turn in jcode shows what the model was
 * working on. The frame below is verbatim from the installed CLI, run with
 * `-c model_reasoning_effort=high -c model_reasoning_summary=detailed`.
 */
func TestParseLineCarriesReasoning(t *testing.T) {
	event, _, _ := parseLine([]byte(
		`{"type":"item.completed","item":{"id":"item_0","type":"reasoning","text":"**Planning concise Euclid proof**"}}`))
	if event == nil {
		t.Fatal("a reasoning frame produced no event; the summary would be lost")
	}
	if event.Kind != "reasoning" {
		t.Fatalf("kind = %q, want reasoning", event.Kind)
	}
	if event.Text != "**Planning concise Euclid proof**" {
		t.Fatalf("text = %q", event.Text)
	}
}

/*
 * Reasoning is not the answer.
 *
 * Reported under its own kind so the transcript can collapse it. Folding it
 * into "assistant" would put the model's notes to itself in the reply, where a
 * reader cannot tell which is which.
 */
func TestParseLineKeepsReasoningSeparateFromTheAnswer(t *testing.T) {
	reasoning, _, _ := parseLine([]byte(
		`{"type":"item.completed","item":{"type":"reasoning","text":"thinking"}}`))
	answer, _, _ := parseLine([]byte(
		`{"type":"item.completed","item":{"type":"agent_message","text":"the answer"}}`))

	if reasoning == nil || answer == nil {
		t.Fatal("both frames should produce events")
	}
	if reasoning.Kind == answer.Kind {
		t.Fatalf("both arrived as %q; the reader cannot tell them apart", reasoning.Kind)
	}
}
