package harness

import "encoding/json"

// Protocol v1. Request tags live under "req", event tags under "ev", and every
// frame carries "v". Mirrors the upstream Rust enums.
const (
	APIVersionMajor = 1
	APIVersionMinor = 0
)

// Error codes the server can return in an "error" frame.
const (
	ErrUnsupportedVersion = "unsupported_version"
	ErrUnknownRequest     = "unknown_request"
	ErrUnknownSession     = "unknown_session"
	ErrInvalidRequest     = "invalid_request"
	ErrInternal           = "internal"
)

// SessionInfo is the harness view of a session.
type SessionInfo struct {
	SessionID       string `json:"session_id"`
	WorkingDir      string `json:"working_dir,omitempty"`
	Title           string `json:"title,omitempty"`
	Status          string `json:"status"`
	TranscriptBytes int64  `json:"transcript_bytes,omitempty"`
	Archived        bool   `json:"archived,omitempty"`
	ArchivedAtMS    int64  `json:"archived_at_ms,omitempty"`

	// UpdatedAtMS is the last time jcode wrote anything for this session. It
	// ticks continuously while a session generates, which makes it the only
	// liveness signal `list_sessions` carries: `Status` is a stub that reads
	// "idle" for every session ever created. See docs/RUNNING_STATE.md.
	UpdatedAtMS int64 `json:"updated_at_ms,omitempty"`

	// LastActiveAtMS moves only when a user takes a turn, so it is a "when did
	// a human last speak" timestamp and emphatically not a liveness signal: it
	// read 47 minutes stale on a session that was mid-turn at the time.
	//
	// Decoded and deliberately unread. Nothing in the Manager consumes it, and
	// it is kept only so the next person to reach for a timestamp finds this
	// warning attached to the tempting one rather than rediscovering it.
	LastActiveAtMS int64 `json:"last_active_at_ms,omitempty"`
}

// HistoryMessage is one persisted transcript entry. Role is "user",
// "assistant", or "tool".
type HistoryMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ModelRouteInfo describes one provider/model route's availability.
type ModelRouteInfo struct {
	Model     string `json:"model"`
	Provider  string `json:"provider"`
	APIMethod string `json:"api_method"`
	Available bool   `json:"available"`
	Detail    string `json:"detail"`
}

// TextMatch is one hit from search_text.
type TextMatch struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Preview string `json:"preview"`
}

// Frame is any decoded frame off the wire. Known fields are promoted; the
// whole frame is retained in Raw so unknown events survive round-tripping into
// diagnostics without the Manager needing to understand them.
type Frame struct {
	V       int    `json:"v"`
	ReplyTo *int64 `json:"reply_to,omitempty"`
	Ev      string `json:"ev"`

	// hello_ok
	Version      int      `json:"version,omitempty"`
	Server       string   `json:"server,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`

	// error
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`

	SessionID string `json:"session_id,omitempty"`

	// sessions / attached / history
	Sessions []SessionInfo    `json:"sessions,omitempty"`
	Session  *SessionInfo     `json:"session,omitempty"`
	Messages []HistoryMessage `json:"messages,omitempty"`

	// text_delta / reasoning_delta
	Text string `json:"text,omitempty"`

	// reasoning_done
	DurationSecs float64 `json:"duration_secs,omitempty"`

	// tool_*
	CallID string `json:"call_id,omitempty"`
	Name   string `json:"name,omitempty"`
	Delta  string `json:"delta,omitempty"`
	Error  string `json:"error,omitempty"`

	// OutputRaw carries the "output" field, whose type depends on the event: a
	// string in tool_done, a token count in token_usage. One Go field cannot
	// hold both, so it stays raw and is read via Output() / OutputTokens().
	OutputRaw json.RawMessage `json:"output,omitempty"`

	// token_usage
	Input          int64 `json:"input,omitempty"`
	CacheReadInput int64 `json:"cache_read_input,omitempty"`

	// background_progress
	TaskID  string   `json:"task_id,omitempty"`
	Label   string   `json:"label,omitempty"`
	Percent *float64 `json:"percent,omitempty"`
	Summary string   `json:"summary,omitempty"`
	Done    bool     `json:"done,omitempty"`

	// permission_request
	RequestID   string `json:"request_id,omitempty"`
	ToolName    string `json:"tool_name,omitempty"`
	Description string `json:"description,omitempty"`

	// session_status / model_info / models / runtime_info
	Status   string           `json:"status,omitempty"`
	Provider string           `json:"provider,omitempty"`
	Model    string           `json:"model,omitempty"`
	Models   []string         `json:"models,omitempty"`
	Current  string           `json:"current,omitempty"`
	Routes   []ModelRouteInfo `json:"routes,omitempty"`

	// credential_updated
	Configured bool `json:"configured,omitempty"`

	// file_content / file_status / files / text_matches
	Path       string      `json:"path,omitempty"`
	Content    string      `json:"content,omitempty"`
	Size       int64       `json:"size,omitempty"`
	Truncated  bool        `json:"truncated,omitempty"`
	Exists     bool        `json:"exists,omitempty"`
	Kind       string      `json:"kind,omitempty"`
	ModifiedMS int64       `json:"modified_ms,omitempty"`
	Paths      []string    `json:"paths,omitempty"`
	Matches    []TextMatch `json:"matches,omitempty"`

	// connection_phase (undocumented upstream, but emitted by the live bridge)
	Phase string `json:"phase,omitempty"`

	// session_renamed
	Title        string `json:"title,omitempty"`
	DisplayTitle string `json:"display_title,omitempty"`

	// Raw is the undecoded frame, for diagnostics and unknown events.
	Raw json.RawMessage `json:"-"`
}

// Output is the tool_done output string. Empty for other event kinds.
func (f *Frame) Output() string {
	if len(f.OutputRaw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(f.OutputRaw, &s); err != nil {
		return ""
	}
	return s
}

// OutputTokens is the token_usage output count. Zero for other event kinds.
func (f *Frame) OutputTokens() int64 {
	if len(f.OutputRaw) == 0 {
		return 0
	}
	var n int64
	if err := json.Unmarshal(f.OutputRaw, &n); err != nil {
		return 0
	}
	return n
}

// Event kinds. The harness may add events at any time within protocol v1, so
// unknown kinds must be tolerated rather than treated as protocol errors.
const (
	EvHelloOK            = "hello_ok"
	EvOK                 = "ok"
	EvError              = "error"
	EvSessions           = "sessions"
	EvAttached           = "attached"
	EvHistory            = "history"
	EvPong               = "pong"
	EvTextDelta          = "text_delta"
	EvReasoningDelta     = "reasoning_delta"
	EvReasoningDone      = "reasoning_done"
	EvToolStart          = "tool_start"
	EvToolInputDelta     = "tool_input_delta"
	EvToolExec           = "tool_exec"
	EvToolDone           = "tool_done"
	EvTokenUsage         = "token_usage"
	EvTurnDone           = "turn_done"
	EvBackgroundProgress = "background_progress"
	EvMessageAccepted    = "message_accepted"
	EvPermissionRequest  = "permission_request"
	EvSessionStatus      = "session_status"
	EvModelInfo          = "model_info"
	EvModels             = "models"
	EvRuntimeInfo        = "runtime_info"
	EvCredentialUpdated  = "credential_updated"
	EvFileContent        = "file_content"
	EvFiles              = "files"
	EvTextMatches        = "text_matches"
	EvFileStatus         = "file_status"
	EvCompacted          = "compacted"
	EvSessionRenamed     = "session_renamed"
	// EvSessionForked answers fork_session with the new session.
	EvSessionForked = "session_forked"

	// EvConnectionPhase is emitted by the live bridge but is absent from the
	// published SDK's known-event list. It reports provider-level progress such
	// as "sending request", "waiting for response", and "retrying (2/3)", which
	// is the only way to distinguish a retrying provider from a thinking agent.
	EvConnectionPhase = "connection_phase"
)

// KnownEventKinds is every event tag this client understands. Anything else is
// logged at debug level and ignored, per the forward-compatibility rule.
var KnownEventKinds = []string{
	EvHelloOK, EvOK, EvError, EvSessions, EvAttached, EvHistory, EvPong,
	EvTextDelta, EvReasoningDelta, EvReasoningDone, EvToolStart,
	EvToolInputDelta, EvToolExec, EvToolDone, EvTokenUsage, EvTurnDone,
	EvBackgroundProgress, EvMessageAccepted, EvPermissionRequest,
	EvSessionStatus, EvModelInfo, EvModels, EvRuntimeInfo,
	EvCredentialUpdated, EvFileContent, EvFiles, EvTextMatches, EvFileStatus,
	EvCompacted, EvSessionRenamed, EvConnectionPhase, EvSessionForked,
}

// IsKnownEvent reports whether kind is an event this client decodes.
func IsKnownEvent(kind string) bool {
	for _, k := range KnownEventKinds {
		if k == kind {
			return true
		}
	}
	return false
}
