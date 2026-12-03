// Package sessions is the Manager's session domain: it owns normalization of
// harness state into Manager states, one harness connection per watched
// session, and fan-out of normalized events.
//
// jcode remains authoritative for everything runtime. Nothing here persists a
// transcript: history is always re-read from the harness.
package sessions

import (
	"errors"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/harness"
)

// State is a Manager-normalized session state.
type State string

const (
	StateIdle         State = "IDLE"
	StateRunning      State = "RUNNING"
	StateWaiting      State = "WAITING"
	StateCompleted    State = "COMPLETED"
	StateError        State = "ERROR"
	StateStopping     State = "STOPPING"
	StateDisconnected State = "DISCONNECTED"
	StateReconnecting State = "RECONNECTING"
	StateUnknown      State = "UNKNOWN"
)

// NormalizeStatus maps a harness status string to a Manager state.
//
// The upstream vocabulary is not enumerated, so unrecognized values become
// UNKNOWN rather than being guessed into a state the UI would then present as
// fact. "attached" is a connection fact, not activity, so it maps to IDLE.
func NormalizeStatus(status string) State {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "idle", "ready", "attached", "detached":
		return StateIdle
	case "running", "busy", "streaming", "thinking", "working", "generating":
		return StateRunning
	case "waiting", "waiting_for_input", "awaiting_input", "blocked":
		return StateWaiting
	case "completed", "done", "finished":
		return StateCompleted
	case "error", "failed", "failure":
		return StateError
	case "stopping", "cancelling", "canceling":
		return StateStopping
	case "disconnected", "closed":
		return StateDisconnected
	case "":
		return StateUnknown
	default:
		return StateUnknown
	}
}

// RunningWindow is how recently jcode must have written to a session for the
// Manager to call it running.
//
// The harness gives us no better instrument. `list_sessions` reports
// `"status": "idle"` for every session it has ever seen (1,406 of 1,406 on the
// machine where this was measured) because the bridge's own store has no status
// column at all. The bridge also pushes nothing unsolicited and answers
// `unknown_request` to subscribe, watch, session_status and get_status, so
// polling this list is the only channel there is.
//
// Ninety seconds is chosen against measured behaviour rather than taste. A
// generating session's `updated_at_ms` advanced every few seconds throughout a
// 57-second poll, so the window is wide enough to survive a long tool call
// without flickering; and across 891 sessions only three were under 300 seconds
// old, so it is nowhere near wide enough to light up the history.
//
// The cost is real and is stated rather than hidden: a session that stops
// generating keeps an inferred RUNNING for up to this long. That is why the
// state carries StateSourceInferred to the UI.
const RunningWindow = 90 * time.Second

// isAttachAcknowledgement reports whether a status frame is describing this
// connection rather than the agent.
//
// The bridge sends `session_status: "attached"` immediately after every attach.
// It carries no information about whether the agent is working, but it maps to
// IDLE like anything else unrecognised, so acting on it silently overwrote a
// state that had just been established from better evidence.
func isAttachAcknowledgement(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "attached", "detached":
		return true
	default:
		return false
	}
}

// StateSource says how a state was arrived at, so the UI can be honest about
// the difference between something observed and something deduced.
type StateSource string

const (
	// StateSourceObserved means a watcher saw the frames that produced it.
	StateSourceObserved StateSource = "OBSERVED"
	// StateSourceInferred means it was deduced from write recency alone.
	StateSourceInferred StateSource = "INFERRED"
)

// InferRunning reports whether a write this recent means the agent is working.
//
// updatedAtMS is jcode's `updated_at_ms`. Zero means the field was absent, which
// is the honest answer for an older bridge, and produces false rather than a
// guess. A timestamp in the future is treated as "just now": clocks are a shared
// resource and a small skew should not read as a session dead for decades.
func InferRunning(updatedAtMS int64, now time.Time) bool {
	if updatedAtMS <= 0 {
		return false
	}
	age := now.Sub(time.UnixMilli(updatedAtMS))
	if age < 0 {
		age = 0
	}
	return age < RunningWindow
}

// Freshness records whether a value came from the live harness, a cache, or
// Manager-local metadata. The UI must never present stale data as live.
type Freshness string

const (
	FreshnessLive          Freshness = "LIVE"
	FreshnessCached        Freshness = "CACHED"
	FreshnessStale         Freshness = "STALE"
	FreshnessLocalMetadata Freshness = "LOCAL_METADATA"
	FreshnessUnknown       Freshness = "UNKNOWN"
)

// AttentionReason explains why a session needs the user. It persists until
// acknowledged or resolved.
type AttentionReason string

const (
	AttentionError       AttentionReason = "error"
	AttentionWaiting     AttentionReason = "waiting"
	AttentionToolFailure AttentionReason = "tool_failure"
	AttentionCompleted   AttentionReason = "completed"
	// AttentionNoReply: the turn ended with no words and no steps (the model returned nothing, as in a refusal).
	AttentionNoReply AttentionReason = "no_reply"
	// AttentionTasks: at least one open task for the user (ROADMAP X1). Set by
	// the Manager from its task list, not by the runtime.
	AttentionTasks AttentionReason = "tasks"
)

// ErrSessionNotStarted is returned when a session this Manager created cannot be
// attached yet because it holds no content.
//
// jcode does not persist or attach a session until its first turn has run, and
// answers attach_session for an empty one by creating a *different* session
// rather than failing. So a session created without a first prompt is real,
// owned by this Manager, and unreachable until something is sent to it.
//
// Distinct from "not found" on purpose: one means gone, the other means not yet.
// A UI that cannot tell them apart offers a retry that can never succeed, or a
// composer for a session that no longer exists.
var ErrSessionNotStarted = errors.New("session has not started yet")

// ErrQueuedMessageNotFound means the caller named a queued-message id this
// watcher no longer holds: already sent (the turn ended, or it was forced
// through), already deleted, or never queued at all. All three look the
// same to the caller and get the same answer, so a client's stale queue
// view from before a refresh does not need special-casing.
var ErrQueuedMessageNotFound = errors.New("queued message not found")

// ErrEmptyPrompt means the caller tried to rewrite a queued prompt to nothing.
// Refused rather than treated as a delete: deleting is its own action with its
// own button, and a prompt that disappeared because a text box was cleared is a
// surprising way to lose work.
var ErrEmptyPrompt = errors.New("prompt is empty")

// ManagerErrorCode is a stable code the frontend can depend on. Raw harness and
// provider strings must never reach the UI as the primary message.
type ManagerErrorCode string

const (
	CodeJcodeNotInstalled      ManagerErrorCode = "JCODE_NOT_INSTALLED"
	CodeHarnessAPIUnsupported  ManagerErrorCode = "HARNESS_API_UNSUPPORTED"
	CodeServerNotFound         ManagerErrorCode = "SERVER_NOT_FOUND"
	CodeServerConnectionFailed ManagerErrorCode = "SERVER_CONNECTION_FAILED"
	CodeSessionNotFound        ManagerErrorCode = "SESSION_NOT_FOUND"
	// CodeSessionNotStarted marks a session this Manager created that jcode will
	// not attach yet, because it holds no content. It is deliberately distinct
	// from SESSION_NOT_FOUND: one means "gone", the other means "not yet", and a
	// UI that cannot tell them apart either offers a retry for something that
	// will never succeed, or a composer for a session that no longer exists.
	CodeSessionNotStarted     ManagerErrorCode = "SESSION_NOT_STARTED"
	CodeSessionBusy           ManagerErrorCode = "SESSION_BUSY"
	CodeOperationRejected     ManagerErrorCode = "OPERATION_REJECTED"
	CodePermissionDenied      ManagerErrorCode = "PERMISSION_DENIED"
	CodeInvalidInput          ManagerErrorCode = "INVALID_INPUT"
	CodeTimeout               ManagerErrorCode = "TIMEOUT"
	CodeProtocolError         ManagerErrorCode = "PROTOCOL_ERROR"
	CodeFilesystemError       ManagerErrorCode = "FILESYSTEM_ERROR"
	CodeDatabaseError         ManagerErrorCode = "DATABASE_ERROR"
	CodeUnsupportedCapability ManagerErrorCode = "UNSUPPORTED_CAPABILITY"
	// CodeSessionInUse means another jcode client, usually a terminal window,
	// holds this session. It is not a failure of the session or of the Manager,
	// and it resolves the moment that window is closed.
	CodeSessionInUse ManagerErrorCode = "SESSION_IN_USE"
	CodeUnknown      ManagerErrorCode = "UNKNOWN"
)

// sessionInUseMarker matches the bridge's refusal to share a live session.
//
// The bridge answers `internal: Session '...' is already live but could not be
// shared safely with this connection.` and then closes the connection. There is
// no distinct error code for it, so the message is the only signal, and the
// alternative is telling the user their running session is broken.
const sessionInUseMarker = "already live"

// MapHarnessError converts a harness error code to a stable Manager code.
func MapHarnessError(err error) ManagerErrorCode {
	var he *harness.Error
	if !asHarnessError(err, &he) {
		switch {
		case err == nil:
			return CodeUnknown
		case strings.Contains(err.Error(), sessionInUseMarker):
			return CodeSessionInUse
		case strings.Contains(err.Error(), "timed out"):
			return CodeTimeout
		case strings.Contains(err.Error(), "dial harness socket"):
			return CodeServerNotFound
		case strings.Contains(err.Error(), "connection closed"):
			return CodeServerConnectionFailed
		default:
			return CodeUnknown
		}
	}
	switch he.Code {
	case harness.ErrUnsupportedVersion, harness.ErrUnknownRequest:
		return CodeHarnessAPIUnsupported
	case harness.ErrUnknownSession:
		return CodeSessionNotFound
	case harness.ErrInvalidRequest:
		return CodeInvalidInput
	case harness.ErrInternal:
		// "internal" covers several unrelated conditions upstream, so the
		// message decides. A session held by a terminal window is the common one.
		if strings.Contains(he.Message, sessionInUseMarker) {
			return CodeSessionInUse
		}
		return CodeUnknown
	default:
		return CodeUnknown
	}
}

func asHarnessError(err error, target **harness.Error) bool {
	for err != nil {
		if he, ok := err.(*harness.Error); ok {
			*target = he
			return true
		}
		unwrapper, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = unwrapper.Unwrap()
	}
	return false
}
