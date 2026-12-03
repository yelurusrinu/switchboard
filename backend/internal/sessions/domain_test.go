package sessions

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/harness"
)

func TestNormalizeStatus(t *testing.T) {
	cases := map[string]State{
		"idle":    StateIdle,
		"IDLE":    StateIdle,
		" idle ":  StateIdle,
		"running": StateRunning,
		"busy":    StateRunning,
		"waiting": StateWaiting,
		"error":   StateError,
		"":        StateUnknown,
		// "attached" describes this connection, not agent activity, so treating
		// it as RUNNING would show every opened session as busy.
		"attached": StateIdle,
		// An unrecognized upstream value must not be guessed into a real state.
		"some_new_jcode_status": StateUnknown,
	}
	for input, want := range cases {
		if got := NormalizeStatus(input); got != want {
			t.Errorf("NormalizeStatus(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestMapHarnessError(t *testing.T) {
	cases := []struct {
		err  error
		want ManagerErrorCode
	}{
		{&harness.Error{Code: harness.ErrUnknownSession}, CodeSessionNotFound},
		{&harness.Error{Code: harness.ErrInvalidRequest}, CodeInvalidInput},
		{&harness.Error{Code: harness.ErrUnknownRequest}, CodeHarnessAPIUnsupported},
		{&harness.Error{Code: harness.ErrUnsupportedVersion}, CodeHarnessAPIUnsupported},
		{&harness.Error{Code: harness.ErrInternal}, CodeUnknown},
		{errors.New("dial harness socket /x: no such file"), CodeServerNotFound},
		{errors.New("harness request list_sessions timed out after 30s"), CodeTimeout},
		{harness.ErrClosed, CodeServerConnectionFailed},
		{nil, CodeUnknown},
	}
	for _, tc := range cases {
		if got := MapHarnessError(tc.err); got != tc.want {
			t.Errorf("MapHarnessError(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

// A wrapped harness error must still map correctly: the service layer wraps with
// fmt.Errorf, and losing the code there would surface everything as UNKNOWN.
func TestMapHarnessErrorUnwrapsWrappedErrors(t *testing.T) {
	wrapped := fmt.Errorf("attach %s: %w", "abc", &harness.Error{Code: harness.ErrUnknownSession})
	if got := MapHarnessError(wrapped); got != CodeSessionNotFound {
		t.Errorf("wrapped error mapped to %q, want %q", got, CodeSessionNotFound)
	}
}

// friendlyError must never surface a raw provider JSON blob as the message the
// user reads; the stable code carries the meaning instead.
func TestFriendlyErrorHidesRawProviderPayloads(t *testing.T) {
	raw := `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`
	got := friendlyError(CodeUnknown, raw)
	if got == raw {
		t.Error("raw provider JSON must not be the primary message")
	}
	if got == "" {
		t.Error("a message is still required")
	}

	// A short, human message is worth showing verbatim.
	if got := friendlyError(CodeUnknown, "the file was not found"); got != "the file was not found" {
		t.Errorf("short message = %q", got)
	}

	if got := friendlyError(CodeSessionNotFound, raw); got == raw {
		t.Error("a known code must produce its own message")
	}
}

// A session open in a jcode terminal window is refused with an "internal" code
// and a message that is the only distinguishing signal. Mapping it to UNKNOWN
// told the user their running session was broken, when nothing was wrong with it.
func TestSessionHeldByAnotherClientIsNotAnUnknownFailure(t *testing.T) {
	cases := []error{
		&harness.Error{
			Code:    harness.ErrInternal,
			Message: "Session 'session_x' is already live but could not be shared safely with this connection.",
		},
		// The same condition can also arrive as a plain wrapped error, because
		// the bridge closes the connection and the request fails with EOF.
		errors.New("attach session_x: already live but could not be shared safely"),
	}
	for _, err := range cases {
		if got := MapHarnessError(err); got != CodeSessionInUse {
			t.Errorf("MapHarnessError(%v) = %s, want %s", err, got, CodeSessionInUse)
		}
	}

	// The message must say what to do, not just that something failed.
	message := friendlyError(CodeSessionInUse, "")
	if !strings.Contains(message, "jcode window") {
		t.Errorf("friendlyError = %q, want it to name the jcode window", message)
	}
}

// Other internal errors keep their existing meaning: the message match must not
// swallow unrelated failures.
func TestOtherInternalErrorsStayUnknown(t *testing.T) {
	err := &harness.Error{Code: harness.ErrInternal, Message: "something else went wrong"}
	if got := MapHarnessError(err); got != CodeUnknown {
		t.Errorf("MapHarnessError = %s, want %s", got, CodeUnknown)
	}
}

// The list frame's status cannot be trusted: the bridge reports "idle" for every
// session it has ever seen, so recency of writes is the only liveness signal.
func TestInferRunning(t *testing.T) {
	now := time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)
	ms := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }

	cases := []struct {
		name    string
		updated int64
		want    bool
	}{
		{"writing right now", ms(0), true},
		{"mid tool call", ms(30 * time.Second), true},
		{"just inside the window", ms(RunningWindow - time.Second), true},
		{"just outside the window", ms(RunningWindow + time.Second), false},
		{"abandoned this morning", ms(6 * time.Hour), false},
		// An older bridge does not send the field at all. Absent means unknown,
		// and unknown must not be dressed up as running.
		{"field absent", 0, false},
		{"nonsense negative", -1, false},
		// Clocks drift. A slightly future timestamp is "just now", not a session
		// that has been dead since before the epoch.
		{"clock skew into the future", now.Add(2 * time.Second).UnixMilli(), true},
	}
	for _, tc := range cases {
		if got := InferRunning(tc.updated, now); got != tc.want {
			t.Errorf("%s: InferRunning = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// "attached" describes the connection, not the agent, and the bridge sends one
// immediately after every attach. Acting on it overwrote a running state that
// had just been established from write recency, so a session opened mid-turn
// reported Idle about a millisecond later.
func TestIsAttachAcknowledgement(t *testing.T) {
	for _, status := range []string{"attached", "ATTACHED", " attached ", "detached"} {
		if !isAttachAcknowledgement(status) {
			t.Errorf("%q should be recognised as a connection fact", status)
		}
	}
	// Real states must still be acted on, or the watcher would stop tracking.
	for _, status := range []string{"idle", "running", "waiting", "error", ""} {
		if isAttachAcknowledgement(status) {
			t.Errorf("%q is a real status and must not be skipped", status)
		}
	}
}
