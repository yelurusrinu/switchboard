package sessions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/harness"
	"github.com/bhargava/equal-work-manager/backend/internal/insights"
)

// Service is the Manager's session application layer.
//
// It keeps one long-lived control connection for connection-independent
// operations (list, archive, peek) and one Watcher per opened session, because
// the bridge attaches a single session per connection.
type Service struct {
	socket string
	sup    *harness.Supervisor
	bus    *events.Bus
	log    *slog.Logger

	mu       sync.RWMutex
	control  *harness.Client
	watchers map[string]*Watcher

	// startErr is the last failure from Start or Reconnect. The Manager serves
	// without jcode so onboarding can explain the situation, and this is what
	// separates "not installed" from a socket that merely dropped.
	startErr error

	// creators holds the connection that created each session. create_session is
	// per-connection, so releasing that connection early would be wrong.
	creators map[string]*harness.Client
	// createdDirs remembers where each created session runs, because a session
	// that has not started yet is absent from list_sessions and nothing else can
	// answer for it.
	createdDirs map[string]string

	// pool recycles watcher connections. jcode creates a session on the first
	// attach of every new connection, so dialling per watcher quietly filled this
	// machine with 262 unwanted sessions in a day.
	pool *connPool

	// insights reads jcode's state directory, which is how a session that was
	// never really used is told apart from one that was.
	insights insights.Root

	// refused remembers sessions another jcode client holds. Retrying one costs
	// a connection, and a connection costs an unwanted session.
	refused *refusals

	cache     []harness.SessionInfo
	cachedAt  time.Time
	serverID  string
	jcodeVer  string
	caps      []string
	serverStr string

	// commandGuard prevents duplicate submission from double-clicks, browser
	// retries, and refreshes during a pending command. Protocol v1 offers no
	// idempotency keys, so the guard is Manager-side and conservative.
	commandGuard map[string]time.Time

	// touched records when the Manager itself last wrote to a session.
	//
	// Attaching writes: jcode moves updated_at_ms to now on every attach_session.
	// Since running state is inferred from that timestamp, simply opening a
	// session in the Manager made it report RUNNING for the length of the window
	// afterwards, which is the Manager reading its own footprints and calling
	// them an agent.
	touched map[string]time.Time
}

// NewService constructs the service. Start must be called before use.
func NewService(sup *harness.Supervisor, bus *events.Bus, log *slog.Logger) *Service {
	svc := &Service{
		socket:       sup.SocketPath(),
		sup:          sup,
		bus:          bus,
		log:          log,
		watchers:     map[string]*Watcher{},
		creators:     map[string]*harness.Client{},
		createdDirs:  map[string]string{},
		commandGuard: map[string]time.Time{},
		touched:      map[string]time.Time{},
		pool:         newConnPool(sup.SocketPath(), log),
		insights:     insights.DefaultRoot(),
		refused:      newRefusals(),
	}
	/**
	 * Let the pool restart the bridge when it finds one missing.
	 *
	 * Set after construction rather than passed in, because the hook needs the
	 * Service that is being built. Reconnect is deliberately the whole of
	 * connect — Ensure, the version read and openControl — since a bridge that
	 * has just been started has no control connection either, and a pool that
	 * revived the process but left the Service thinking it was still attached
	 * would fix one symptom and keep the other.
	 */
	svc.pool.revive = svc.Reconnect
	return svc
}

// Start ensures the bridge is running and opens the control connection.
//
// Failing is not fatal to the Manager. The process keeps serving so the UI can
// explain a missing jcode and offer to look again, which is why the error is
// remembered as well as returned: see StartError and Reconnect.
func (s *Service) Start(ctx context.Context) error {
	return s.Reconnect(ctx)
}

// Reconnect re-runs Start's steps and records the outcome.
//
// Safe to call repeatedly: it is what an onboarding "Recheck" drives once jcode
// has been installed, and Ensure and openControl are both idempotent.
func (s *Service) Reconnect(ctx context.Context) error {
	err := s.connect(ctx)

	s.mu.Lock()
	s.startErr = err
	if errors.Is(err, harness.ErrJcodeNotInstalled) {
		// The binary is gone, so a version read earlier in this process is no
		// longer a fact about the machine.
		s.jcodeVer = ""
	}
	s.mu.Unlock()
	return err
}

// StartError is the last failure from Start or Reconnect, or nil when the most
// recent attempt succeeded. Onboarding reads it to tell "jcode is not
// installed" from every other reason the harness is unreachable.
func (s *Service) StartError() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.startErr
}

func (s *Service) connect(ctx context.Context) error {
	if err := s.sup.Ensure(ctx); err != nil {
		return err
	}
	if version, err := s.sup.Version(ctx); err == nil {
		s.mu.Lock()
		s.jcodeVer = version
		s.mu.Unlock()
	} else {
		s.log.Warn("could not read jcode version", "error", err)
	}
	return s.openControl(ctx)
}

func (s *Service) openControl(ctx context.Context) error {
	client, err := harness.Dial(ctx, harness.DialOptions{
		SocketPath: s.socket,
		ClientName: "jcode-manager-control/0.1.0",
	})
	if err != nil {
		return fmt.Errorf("open control connection: %w", err)
	}

	s.mu.Lock()
	old := s.control
	s.control = client
	s.caps = client.Capabilities
	s.serverStr = client.Server
	s.serverID = "local"
	s.mu.Unlock()

	if old != nil {
		_ = old.Close()
	}
	s.bus.Emit(events.TypeServerConnected, "", map[string]any{
		"server":       client.Server,
		"capabilities": client.Capabilities,
	})

	// The control connection must never be left attached: a stray attachment
	// would make its session-scoped requests answer for the wrong session.
	go s.drain(client)
	return nil
}

// drain discards control-connection events and reopens on loss. The control
// connection is never attached, so its only events are server-level.
func (s *Service) drain(client *harness.Client) {
	for range client.Events() {
	}
	s.mu.Lock()
	current := s.control == client
	if current {
		s.control = nil
	}
	s.mu.Unlock()
	if current {
		s.log.Warn("control connection lost")
		s.bus.Emit(events.TypeServerDisconnected, "", nil)
	}
}

// control returns a usable control client, reopening it if the link dropped.
func (s *Service) controlClient(ctx context.Context) (*harness.Client, error) {
	s.mu.RLock()
	c := s.control
	s.mu.RUnlock()
	if c != nil {
		return c, nil
	}
	if err := s.openControl(ctx); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.control == nil {
		return nil, fmt.Errorf("jcode control connection unavailable")
	}
	return s.control, nil
}

// Capabilities are the harness capabilities advertised by the server. Features
// are gated on these rather than assumed.
func (s *Service) Capabilities() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string(nil), s.caps...)
}

// Supports reports whether the server advertised a capability.
func (s *Service) Supports(capability string) bool {
	for _, c := range s.Capabilities() {
		if c == capability {
			return true
		}
	}
	return false
}

// ServerInfo describes the connected jcode for diagnostics and onboarding.
type ServerInfo struct {
	ID              string    `json:"id"`
	Server          string    `json:"server"`
	JcodeVersion    string    `json:"jcodeVersion,omitempty"`
	SocketPath      string    `json:"socketPath"`
	ProtocolVersion int       `json:"protocolVersion"`
	Capabilities    []string  `json:"capabilities"`
	ConnectionState string    `json:"connectionState"`
	BridgeOwned     bool      `json:"bridgeOwned"`
	SessionCount    int       `json:"sessionCount"`
	LastListedAt    time.Time `json:"lastListedAt,omitempty"`
}

// ServerInfo returns the current server view.
func (s *Service) ServerInfo() ServerInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	state := "CONNECTED"
	if s.control == nil {
		state = "DISCONNECTED"
	}
	return ServerInfo{
		ID:              "local",
		Server:          s.serverStr,
		JcodeVersion:    s.jcodeVer,
		SocketPath:      s.socket,
		ProtocolVersion: harness.APIVersionMajor,
		Capabilities:    append([]string(nil), s.caps...),
		ConnectionState: state,
		BridgeOwned:     s.sup.Owned(),
		SessionCount:    len(s.cache),
		LastListedAt:    s.cachedAt,
	}
}

// Summary is a session as shown in the Manager's list.
type Summary struct {
	SessionID   string `json:"sessionId"`
	ServerID    string `json:"serverId"`
	Title       string `json:"title,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	WorkingDir  string `json:"workingDir,omitempty"`
	Project     string `json:"project,omitempty"`
	GroupID     string `json:"groupId,omitempty"`
	State       State  `json:"state"`
	RawStatus   string `json:"rawStatus"`
	// StateSource distinguishes a state a watcher observed from one deduced
	// from write recency, so the UI never presents a guess as a fact.
	StateSource     StateSource `json:"stateSource,omitempty"`
	TranscriptBytes int64       `json:"transcriptBytes"`
	CreatedAt       *time.Time  `json:"createdAt,omitempty"`
	// UpdatedAt is when jcode last wrote to this session. Unlike CreatedAt,
	// which is recovered from the id, this is reported by the harness.
	UpdatedAt  *time.Time `json:"updatedAt,omitempty"`
	Archived   bool       `json:"archived"`
	ArchivedAt *time.Time `json:"archivedAt,omitempty"`
	/**
	 * CreatedBy is the account that created this session, when one is known.
	 *
	 * Empty for sessions made before ownership was recorded, and for anything
	 * started from a terminal rather than through the Manager. That is a real
	 * state rather than a gap: those sessions belong to the bridge, and
	 * attributing them to whoever happens to be looking would invent a fact.
	 */
	CreatedBy string `json:"createdBy,omitempty"`
	Watched   bool   `json:"watched"`
	// Coordinator is the session that spawned this one, when jcode's swarm state
	// says it is a sub-agent. Empty for ordinary sessions, including
	// coordinators: delegating work does not make a session someone's child.
	Coordinator string `json:"coordinator,omitempty"`
	// AgentLabel is the task label the coordinator gave this agent, e.g.
	// "api reviewer". Sub-agents rarely have titles, so this is usually the only
	// readable thing about one.
	AgentLabel      string            `json:"agentLabel,omitempty"`
	Provider        string            `json:"provider,omitempty"`
	Model           string            `json:"model,omitempty"`
	CurrentActivity string            `json:"currentActivity,omitempty"`
	Attention       []AttentionReason `json:"attention,omitempty"`
	// OpenTasks is the number of tasks making this session "Needs you".
	OpenTasks int       `json:"openTasks,omitempty"`
	Usage     *Usage    `json:"usage,omitempty"`
	Freshness Freshness `json:"freshness"`
	/**
	 * Which agent runtime this session belongs to.
	 *
	 * Empty means jcode, so every existing caller and every stored row keeps
	 * its meaning without a migration. Set to "claude-code" for sessions the
	 * Manager runs through the Claude Code CLI, which the UI needs in order to
	 * hide controls that runtime cannot honour.
	 */
	Runtime string `json:"runtime,omitempty"`
}

// MaxPageSize is the largest page the API will return. A request above it is
// clamped rather than rejected, so a client asking for "as much as possible" gets
// the maximum instead of a surprise.
const MaxPageSize = 500

// ListOptions filters and pages the session list. Filtering happens in the
// Manager because the harness returns every session in one frame.
type ListOptions struct {
	IncludeArchived bool
	// OnlyActive hides sessions that were never really used. See isSubstantive.
	OnlyActive bool
	// SinceHours, when above zero, keeps only sessions created within that many
	// hours. Creation time comes from the session id, so sessions whose id carries
	// no time are kept rather than silently dropped.
	SinceHours int
	Status     string
	Project    string
	Query      string
	Sort       string
	Limit      int
	Cursor     int
	// Unpaged returns every match in one page. The API handler filters
	// further after merging other runtimes, so it pages itself; paging here
	// first made the total disagree with the rows ("-65 more").
	Unpaged bool
	// OpenTasks is the Manager's open-task count per session (ROADMAP X1),
	// folded into attention before filtering so the Needs-you tab and the
	// age filter see it.
	OpenTasks map[string]int
}

// ListResult is a page of sessions.
type ListResult struct {
	Items      []Summary `json:"items"`
	NextCursor *int      `json:"nextCursor"`
	HasMore    bool      `json:"hasMore"`
	Total      int       `json:"total"`
}

// SummaryFor returns one session by id, or false when the harness has never
// heard of it.
//
// Deliberately not "List and search the page". The caller that wants a single
// session is answering a deep link, and paging is a property of the sidebar,
// not of identity: with 1,500 sessions on this machine and MaxPageSize at 500,
// asking the list for an id was a coin flip on sort position. A session past
// the cap returned 404 while the harness knew about it perfectly well, so
// pasting a URL for anything but a recent session failed.
//
// Filters are not applied either, for the same reason. isSubstantive and the
// recency window exist to keep the sidebar readable; a user who has named a
// session in a URL has already said which one they mean.
func (s *Service) SummaryFor(ctx context.Context, sessionID string) (Summary, bool, error) {
	c, err := s.controlClient(ctx)
	if err != nil {
		return Summary{}, false, err
	}
	// include_archived, so restoring an archived session from its own URL works.
	infos, err := c.ListSessions(ctx, true)
	if err != nil {
		return Summary{}, false, err
	}
	for _, info := range infos {
		if info.SessionID == sessionID {
			return s.summarize(info), true, nil
		}
	}
	return Summary{}, false, nil
}

// AllSummaries is every session the harness knows, archived included,
// unfiltered and unpaged. For callers that need facts about sessions by id
// (the task list asks which are archived or running): List is capped at
// MaxPageSize, and on a machine with 1,300 sessions an archived session past
// the cap looked unarchived and its tasks stayed listed.
func (s *Service) AllSummaries(ctx context.Context) ([]Summary, error) {
	c, err := s.controlClient(ctx)
	if err != nil {
		return nil, err
	}
	infos, err := c.ListSessions(ctx, true)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(infos))
	for _, info := range infos {
		out = append(out, s.summarize(info))
	}
	return out, nil
}

// List returns sessions from the harness, enriched with live watcher state.
func (s *Service) List(ctx context.Context, opts ListOptions) (*ListResult, error) {
	c, err := s.controlClient(ctx)
	if err != nil {
		return nil, err
	}
	infos, err := c.ListSessions(ctx, opts.IncludeArchived)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	s.cache = infos
	s.cachedAt = time.Now().UTC()
	s.mu.Unlock()

	items := make([]Summary, 0, len(infos))
	for _, info := range infos {
		sum := s.summarize(info)
		if n := opts.OpenTasks[sum.SessionID]; n > 0 {
			sum.OpenTasks = n
			sum.Attention = append(sum.Attention, AttentionTasks)
		}
		items = append(items, sum)
	}

	// Who spawned whom. Read once per list rather than per session: it is a
	// handful of small files, and doing it inside summarize would re-read them
	// 1,500 times for one page.
	if swarm := s.insights.SwarmMembership(); len(swarm) > 0 {
		for i := range items {
			if member, ok := swarm[items[i].SessionID]; ok {
				items[i].Coordinator = member.Coordinator
				items[i].AgentLabel = member.TaskLabel
			}
		}
	}

	items = filterSessions(items, opts, s.transcriptUse)
	sortSessions(items, opts.Sort)

	total := len(items)
	limit := opts.Limit
	// A request above the cap is clamped to the cap rather than silently reset to
	// the default. The previous form treated limit=200 (the documented maximum) as
	// out of range and quietly returned 50, so a caller asking for the largest
	// allowed page got the smallest.
	switch {
	case opts.Unpaged:
		limit = total
	case limit <= 0:
		limit = 50
	case limit > MaxPageSize:
		limit = MaxPageSize
	}
	start := opts.Cursor
	if opts.Unpaged || start < 0 || start > total {
		start = 0
	}
	end := start + limit
	if end > total {
		end = total
	}
	page := items[start:end]

	result := &ListResult{Items: page, HasMore: end < total, Total: total}
	if result.HasMore {
		next := end
		result.NextCursor = &next
	}
	return result, nil
}

// markTouched records that the Manager itself has just written to a session.
//
// Called around attach, which moves jcode's updated_at_ms to now.
func (s *Service) markTouched(sessionID string) {
	s.mu.Lock()
	if s.touched == nil {
		s.touched = map[string]time.Time{}
	}
	s.touched[sessionID] = time.Now()
	// Cheap bound: entries older than the window can never suppress anything
	// again, and this map would otherwise grow for the life of the process.
	for id, at := range s.touched {
		if time.Since(at) > 2*RunningWindow {
			delete(s.touched, id)
		}
	}
	s.mu.Unlock()
}

// touchedRecently reports whether a session's latest write looks like one the
// Manager caused rather than the agent working.
//
// Compares the two timestamps rather than just asking "did we touch it lately",
// so a session that really did start generating after we attached is still
// recognised: its updated_at_ms moves past our footprint and the suppression
// stops applying.
func (s *Service) touchedRecently(sessionID string, updatedAtMS int64) bool {
	if updatedAtMS <= 0 {
		return false
	}
	s.mu.RLock()
	at, ok := s.touched[sessionID]
	s.mu.RUnlock()
	if !ok {
		return false
	}
	updated := time.UnixMilli(updatedAtMS)
	// A write within a couple of seconds either side of our attach is ours. The
	// slack covers the round trip and any clock granularity; real generation
	// keeps writing, so it moves well past this.
	return updated.Sub(at) < 2*time.Second && at.Sub(updated) < 2*time.Second
}

// finishedBefore reports whether the transcript shows the agent's last turn
// ended well before the write that jcode is reporting.
//
// This is the durable version of touchedRecently. `updated_at_ms` moves on any
// write, including our own attach, and a restarted process has no memory of the
// attaches it made previously. A message is written only when a turn actually
// happens, so a transcript whose last message is old, against an updated_at of
// "just now", means the recent write was somebody's bookkeeping and not the
// agent working.
//
// False whenever the transcript cannot answer, so an unreadable or unusual file
// leaves the existing behaviour exactly as it was.
func (s *Service) finishedBefore(sessionID string, updatedAtMS int64) bool {
	if updatedAtMS <= 0 {
		return false
	}
	lastTurn, ok := s.insights.LastTurnAt(sessionID)
	if !ok {
		return false
	}
	// The gap has to be wide enough that no real turn ever falls inside it.
	//
	// RunningWindow (90s) was the first attempt and it was too tight: this very
	// session, mid-tool-call, had written no message for 115 seconds while its
	// updated_at kept advancing, and the rule suppressed it. A long tool call
	// legitimately produces writes with no message behind them.
	//
	// Measured instead of guessed. Of the sessions jcode reported as written to
	// in the last fifteen minutes, the ones doing real work sat at 115 and 263
	// seconds, while the ones whose only recent write was bookkeeping sat at
	// 2,124, 4,843 and 24,068. Fifteen minutes is inside that gap with an order
	// of magnitude of headroom on the side that matters: being too slow to call
	// a finished session idle is a cosmetic fault, and calling a working session
	// idle hides the thing the state exists to show.
	return time.UnixMilli(updatedAtMS).Sub(lastTurn) > finishedGap
}

// finishedGap is how far a write can sit behind the last real message before it
// is treated as bookkeeping rather than the agent working. See finishedBefore
// for the measurements behind it.
const finishedGap = 15 * time.Minute

func (s *Service) summarize(info harness.SessionInfo) Summary {
	// Where the work happened, not where the session was launched.
	//
	// jcode records the launch directory and never revises it, so a session
	// started from jcode-manager/backend that spent its life in console-app was
	// filed under "backend": true, and useless for finding it again. The
	// transcript's own shell commands say where it really ran.
	//
	// Only when the transcript is unambiguous. WorkedIn returns "" for a session
	// that stayed put, moved around too little to judge, or split its time
	// between repos, and jcode's record stands in every one of those cases.
	workingDir := info.WorkingDir
	if workingDir == "" {
		// jcode did not report one (a session that has not had its first turn). This Manager knows where it asked for it.
		s.mu.RLock()
		workingDir = s.createdDirs[info.SessionID]
		s.mu.RUnlock()
	}
	if worked := s.insights.WorkedIn(info.SessionID); worked != "" {
		workingDir = worked
	}

	sum := Summary{
		SessionID:       info.SessionID,
		ServerID:        "local",
		Title:           info.Title,
		WorkingDir:      workingDir,
		Project:         projectName(workingDir),
		State:           NormalizeStatus(info.Status),
		RawStatus:       info.Status,
		TranscriptBytes: info.TranscriptBytes,
		Archived:        info.Archived,
		Freshness:       FreshnessLive,
		StateSource:     StateSourceObserved,
	}
	if info.ArchivedAtMS > 0 {
		t := time.UnixMilli(info.ArchivedAtMS).UTC()
		sum.ArchivedAt = &t
	}
	if created, ok := createdFromID(info.SessionID); ok {
		sum.CreatedAt = &created
	}
	if info.UpdatedAtMS > 0 {
		t := time.UnixMilli(info.UpdatedAtMS).UTC()
		sum.UpdatedAt = &t
	}

	// Every session in the list claims to be idle, because the bridge hardcodes
	// it, so a session generating in a terminal window looked exactly like one
	// abandoned in April. Recent writes are the only evidence available that an
	// agent is working; the state is marked INFERRED so the UI can say so.
	//
	// Writes the Manager caused itself do not count. Attaching moves the
	// timestamp, so without this, opening a session marked it RUNNING for the
	// whole window afterwards. finishedBefore covers the same case across a
	// restart, when the record of our own attaches is gone but the transcript
	// still shows the agent's last turn was long ago.
	if !sum.Archived && !s.touchedRecently(info.SessionID, info.UpdatedAtMS) &&
		!s.finishedBefore(info.SessionID, info.UpdatedAtMS) &&
		InferRunning(info.UpdatedAtMS, time.Now()) {
		sum.State = StateRunning
		sum.StateSource = StateSourceInferred
	}

	// A watched session has richer, event-driven state than the list frame.
	s.mu.RLock()
	w := s.watchers[info.SessionID]
	s.mu.RUnlock()
	if w != nil {
		snap := w.Snapshot()
		sum.Watched = true
		sum.Provider = snap.Provider
		sum.Model = snap.Model
		sum.CurrentActivity = snap.CurrentActivity
		sum.Attention = snap.Attention
		sum.Freshness = snap.Freshness
		// A watcher sees real frames, so its state wins over an inference drawn
		// from a timestamp. The exception is the case this whole rule exists
		// for: a watcher only learns a turn began from `message_accepted`, which
		// the bridge sends to the connection that submitted it. A turn started
		// in a terminal window produces tool and usage frames here but no
		// acceptance, so the watcher sits at IDLE while plainly streaming. When
		// the timestamp says the session is being written to right now, that
		// observation is the better one.
		watcherKnowsNothing := snap.State == StateIdle || snap.State == StateUnknown
		if !(watcherKnowsNothing && sum.State == StateRunning) {
			sum.State = snap.State
			/*
			 * The snapshot's own source, not a blanket "observed".
			 *
			 * This said `StateSourceObserved` unconditionally, which was a lie
			 * in the two cases where a watcher deduces rather than sees: an
			 * attach-time guess that has not yet expired, and a stream that
			 * went silent without a `turn_done`. Both are reported by
			 * `Snapshot` as INFERRED precisely so the UI can hedge, and both
			 * were relabelled as fact on the way through here.
			 */
			sum.StateSource = snap.StateSource
			if sum.StateSource == "" {
				sum.StateSource = StateSourceObserved
			}
		}
		usage := snap.Usage
		sum.Usage = &usage
		if snap.Title != "" {
			sum.Title = snap.Title
		}
		// The snapshot's directory is the same launch-time value the list
		// entry carried, so letting it win here undid the inference above and
		// made an open session revert to "backend" the moment it was watched.
		// Only fill a gap the harness left.
		if snap.WorkingDir != "" && sum.WorkingDir == "" {
			sum.WorkingDir = snap.WorkingDir
			sum.Project = projectName(snap.WorkingDir)
		}
	}
	return sum
}

// sessionIDTime matches the millisecond timestamp jcode embeds in the ids it
// generates, e.g. session_turkey_1786552523134_af811bcc9e8.
var sessionIDTime = regexp.MustCompile(`^session_[a-z]+_(\d{13})_`)

// createdFromID recovers a creation time from the session id.
//
// list_sessions carries no timestamp of any kind: the frame has only session_id,
// working_dir, status, and transcript_bytes (verified on the wire, see
// cmd/count/probe-raw.py). Without this, the Manager cannot tell a session started
// minutes ago from one abandoned weeks ago, and transcript size was standing in for
// recency, which ranks one long conversation above everything started today.
//
// The id format is jcode's, not part of the protocol contract, so a failure to
// parse is normal and simply leaves the time unknown rather than guessing.
func createdFromID(sessionID string) (time.Time, bool) {
	match := sessionIDTime.FindStringSubmatch(sessionID)
	if match == nil {
		return time.Time{}, false
	}
	ms, err := strconv.ParseInt(match[1], 10, 64)
	if err != nil || ms <= 0 {
		return time.Time{}, false
	}
	created := time.UnixMilli(ms).UTC()
	// Guard against an id whose digits happen to parse but are not a plausible
	// time, which would sort everything else out of the way.
	if created.Before(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)) || created.After(time.Now().Add(48*time.Hour)) {
		return time.Time{}, false
	}
	return created, true
}

// EmptyTranscriptBytes is a fallback size threshold, used only when a session's
// transcript cannot be read.
//
// Size was the original test and it does not actually separate the two
// populations. Measured across 1,358 files on this machine: the smallest genuine
// session is 1,358 bytes and the largest artefact is 4,577, because an artefact
// still carries one system-reminder message whose size depends on how much
// context jcode injected that day. Any threshold in that range either hides real
// work or shows artefacts. It survives only for the case where the file is
// unreadable and something has to be decided.
const EmptyTranscriptBytes = 2000

// isSubstantive reports whether a session looks like real work rather than a
// shell created by a connection that only ever attached.
//
// Anything running, needing attention, watched, or carrying a name the user gave
// it counts regardless, so the filter can never hide a session that is doing
// something or that someone has deliberately labelled.
func (s Summary) isSubstantive(started insights.SessionUse) bool {
	if s.State == StateRunning || len(s.Attention) > 0 || s.Watched {
		return true
	}
	if s.Title != "" || s.DisplayName != "" || s.GroupID != "" {
		return true
	}
	// The transcript's shape is the real answer: an artefact holds one
	// system-role reminder and no exchange at all.
	if started.Known {
		return started.Started
	}
	// Unreadable. Fall back to size and err towards showing it: an unreadable
	// file is not evidence that a session was never used.
	return s.TranscriptBytes >= EmptyTranscriptBytes
}

// ProjectName is the folder a session belongs to, as the sidebar groups it.
// Exported so the runtimes merged outside this package (Claude Code, Codex,
// Terminal) group the same way jcode's sessions do.
func ProjectName(dir string) string { return projectName(dir) }

func projectName(dir string) string {
	if dir == "" {
		return ""
	}
	if runtime.GOOS == "windows" {
		// C:\Users\you\proj: the name is after the last backslash (or slash).
		dir = strings.TrimRight(dir, `\/`)
		if idx := strings.LastIndexAny(dir, `\/`); idx >= 0 && idx+1 < len(dir) {
			return dir[idx+1:]
		}
		return dir
	}
	dir = strings.TrimRight(dir, "/")
	if idx := strings.LastIndex(dir, "/"); idx >= 0 && idx+1 < len(dir) {
		return dir[idx+1:]
	}
	return dir
}

// transcriptReader answers whether a session was ever really used. Injected so
// filterSessions stays testable without a jcode state directory.
type transcriptReader func(sessionID string) insights.SessionUse

func filterSessions(items []Summary, opts ListOptions, started transcriptReader) []Summary {
	needle := strings.ToLower(strings.TrimSpace(opts.Query))
	status := strings.ToUpper(strings.TrimSpace(opts.Status))
	project := strings.TrimSpace(opts.Project)
	if started == nil {
		// No reader: every session is treated as unknown, so the size fallback
		// decides and nothing is hidden on the strength of a missing answer.
		started = func(string) insights.SessionUse { return insights.SessionUse{} }
	}

	out := make([]Summary, 0, len(items))
	for _, it := range items {
		// An explicit request for archived sessions wins over both hiding filters:
		// otherwise a small archived session is unreachable and the Restore action
		// on its row can never be used.
		if opts.OnlyActive && !it.isSubstantive(started(it.SessionID)) &&
			!(opts.IncludeArchived && it.Archived) {
			continue
		}
		if opts.SinceHours > 0 && !(opts.IncludeArchived && it.Archived) {
			// Age is measured from the last time the session was touched, not from
			// when it was created.
			//
			// "Last 3 days" is asking "what have I been working on", and those are
			// not the same question for a session you return to. A session created
			// three weeks ago and worked in this morning was being hidden by its
			// own birthday, which is the opposite of what the filter is for.
			//
			// UpdatedAt comes from the harness. CreatedAt is recovered from the id
			// and is the fallback for a session whose id carries no time, so such a
			// session is still judged on something rather than silently dropped.
			age := it.UpdatedAt
			if age == nil {
				age = it.CreatedAt
			}
			// Running or attention-worthy sessions are never hidden by age: a long
			// task started yesterday is exactly what the user is looking for.
			if age != nil && it.State != StateRunning && len(it.Attention) == 0 {
				if time.Since(*age) > time.Duration(opts.SinceHours)*time.Hour {
					continue
				}
			}
		}
		// One shared rule, in status_filter.go, so this cannot drift from the
		// copy the API handler applies to the merged runtimes.
		if !MatchesStatus(status, it.State, it.Attention) {
			continue
		}
		if project != "" && it.Project != project {
			continue
		}
		if needle != "" {
			hay := strings.ToLower(strings.Join([]string{
				it.SessionID, it.Title, it.DisplayName, it.WorkingDir, it.Project, it.Model, it.Provider,
			}, " "))
			if !strings.Contains(hay, needle) {
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

// SortSessions orders a merged list the same way List orders its own.
func SortSessions(items []Summary, mode string) { sortSessions(items, mode) }

func sortSessions(items []Summary, mode string) {
	switch mode {
	case "name":
		sort.SliceStable(items, func(i, j int) bool { return items[i].displayLabel() < items[j].displayLabel() })
	case "project":
		sort.SliceStable(items, func(i, j int) bool { return items[i].Project < items[j].Project })
	case "status":
		sort.SliceStable(items, func(i, j int) bool { return items[i].State < items[j].State })
	case "size":
		sort.SliceStable(items, func(i, j int) bool { return items[i].TranscriptBytes > items[j].TranscriptBytes })
	default:
		/*
		 * Attention first, then newest first.
		 *
		 * "Watched" used to sit between them, and it made the list move under
		 * the pointer: opening a session attaches a watcher, which promoted
		 * that row above every unwatched one, so clicking a session in the
		 * middle of the sidebar sent it jumping to the top and pushed its
		 * neighbours down. The next click then landed on a different session
		 * than the one aimed at.
		 *
		 * Watched is a fact about the Manager's own connection rather than
		 * about the work, so it was never a property worth ordering by. The
		 * row already shows live state; it does not need to be first as well.
		 *
		 * Attention stays on top, because that is about the work and is the
		 * one thing worth interrupting a stable order for.
		 */
		sort.SliceStable(items, func(i, j int) bool {
			ai, aj := len(items[i].Attention) > 0, len(items[j].Attention) > 0
			if ai != aj {
				return ai
			}
			ci, cj := items[i].CreatedAt, items[j].CreatedAt
			if ci != nil && cj != nil && !ci.Equal(*cj) {
				return ci.After(*cj)
			}
			if (ci == nil) != (cj == nil) {
				return ci != nil
			}
			return items[i].TranscriptBytes > items[j].TranscriptBytes
		})
	}
}

func (s Summary) displayLabel() string {
	if s.DisplayName != "" {
		return s.DisplayName
	}
	if s.Title != "" {
		return s.Title
	}
	return s.SessionID
}

// Open attaches a watcher to a session, or returns the existing one.
func (s *Service) Open(ctx context.Context, sessionID string) (*Watcher, error) {
	return s.open(ctx, sessionID, false)
}

// ForceOpen attaches to a session while asking jcode to detach the current owner.
// It is an explicit takeover path only: ordinary opens must not steal a terminal's
// session, and cached refusals must not prevent this fresh attempt from reaching
// the harness.
func (s *Service) ForceOpen(ctx context.Context, sessionID string) (*Watcher, error) {
	return s.open(ctx, sessionID, true)
}

func (s *Service) open(ctx context.Context, sessionID string, forceTakeover bool) (*Watcher, error) {
	s.mu.RLock()
	if w, ok := s.watchers[sessionID]; ok {
		s.mu.RUnlock()
		return w, nil
	}
	s.mu.RUnlock()

	// A session held by a jcode window refuses to attach and takes the
	// connection down with it, so each retry costs a fresh connection and jcode
	// charges a session for that. Answering from memory gives the caller the same
	// error without touching the harness. Measured: five refused opens created
	// four unwanted sessions before this.
	if s.refused != nil && !forceTakeover {
		if err := s.refused.recent(sessionID); err != nil {
			return nil, err
		}
	} else if s.refused != nil && forceTakeover {
		s.refused.forget(sessionID)
	}

	// Confirm the session exists before attaching.
	//
	// attach_session with an unknown id does not fail: jcode creates a session
	// and returns that instead. The Watcher already refuses the mismatched reply,
	// so the Manager never drives the wrong session, but the damage is done by
	// then because the new session exists on disk. A stale link or an old
	// bookmark therefore created one unwanted session per click: measured at five
	// opens, five sessions.
	//
	// Asking first is cheap because list_sessions is one frame and its result is
	// already cached for the session list.
	known, before, err := s.sessionExists(ctx, sessionID)
	if err == nil && !known {
		// A session this Manager created is a different situation from one that
		// is gone, even though jcode reports both the same way. jcode does not
		// list or attach a session until it holds content, so a session created
		// without a first prompt is unattachable but perfectly real: sending to
		// it over the creator connection is what brings it into being.
		//
		// Saying so lets the UI offer a composer for "not yet" and a retry for
		// "gone", instead of one message that is wrong half the time.
		s.mu.RLock()
		_, ours := s.creators[sessionID]
		s.mu.RUnlock()
		if ours {
			return nil, ErrSessionNotStarted
		}
		return nil, &harness.Error{
			Code:    harness.ErrUnknownSession,
			Message: "session " + sessionID + " does not exist",
		}
	}

	w := newPooledWatcher(sessionID, s.socket, s.bus, s.log, s.pool)
	w.forceTakeover = forceTakeover
	// Carry the transcript-inferred directory into the watcher, so the session
	// page agrees with the sidebar instead of reverting to the launch dir.
	w.pinWorkingDir(s.insights.WorkedIn(sessionID))
	// A session this Manager created and jcode has not reported a folder for yet: start from the one it was created in.
	s.mu.RLock()
	created := s.createdDirs[sessionID]
	s.mu.RUnlock()
	w.seedWorkingDir(created)
	// What the harness said before this attach.
	//
	// The attach reply reports the same stubbed "idle" as every other frame, so
	// opening a session that was already mid-turn showed Idle on its page while
	// the sidebar showed it running, and it stayed wrong until the next event
	// happened to arrive, which for a long tool call is minutes.
	//
	// It has to be the reading from *before* the attach: attaching writes to the
	// session, so the attach reply always carries a timestamp of now. Probed
	// directly, a session untouched for a day answered with an age of 11
	// seconds, which would have marked every opened session as running.
	//
	// And the reading has to be one the *agent* caused. Every attach moves
	// updated_at_ms, so re-opening a finished session found its own previous
	// footprint sitting there, freshly dated, and seeded RUNNING from it. A
	// probe session that answered "ok" and stopped showed as running for a
	// minute and a half after every reconnect. touchedRecently is exactly the
	// test the list already applies for the same reason.
	//
	// touchedRecently only knows about attaches made by this process, and that
	// memory dies with it: after a restart the first open of a long-finished
	// session saw a fresh timestamp it had no reason to distrust. The transcript
	// is the durable record, since a message is written only when a turn
	// happens, so it settles the case our own memory cannot.
	if err == nil && known && !s.touchedRecently(sessionID, before.UpdatedAtMS) &&
		!s.finishedBefore(sessionID, before.UpdatedAtMS) {
		w.seedRunningFrom(before.UpdatedAtMS)
	}
	// Attaching writes to the session, so every attach is recorded, reconnects
	// included. Without this the next list mistakes our own footprint for the
	// agent and reports the session running for the length of the window.
	w.onAttach = s.markTouched
	if err := w.Start(ctx); err != nil {
		// Only a refusal is remembered. A timeout or a dropped socket is
		// transient, and suppressing those would make the Manager look broken
		// after a blip.
		if s.refused != nil && !forceTakeover && MapHarnessError(err) == CodeSessionInUse {
			s.refused.remember(sessionID, err)
		}
		return nil, err
	}
	// It opened, so any memory of it being unavailable is wrong.
	if s.refused != nil {
		s.refused.forget(sessionID)
	}

	s.mu.Lock()
	// Another request may have opened it while we were connecting.
	if existing, ok := s.watchers[sessionID]; ok {
		s.mu.Unlock()
		/**
		 * Discard the loser without detaching the session.
		 *
		 * Stop() detaches and parks the connection for reuse, which is right for a
		 * watcher that owns its session and wrong here: the winner is attached to
		 * this same session on another connection, and `detach_session` is
		 * session-scoped rather than connection-scoped, so the loser's detach
		 * revokes the *winner's* attachment. The winner then answers from whatever
		 * that connection attaches to next.
		 *
		 * Measured: two opens of one session 193ms apart, then the parked
		 * connection was handed to another session sixteen seconds later. From that
		 * point the first session's page served the second session's transcript,
		 * permanently and through reopens, which is exactly what a user reported as
		 * a URL showing a random session.
		 *
		 * Discard closes this watcher's own connection and leaves the session
		 * alone. It costs one connection rather than corrupting a live session.
		 */
		w.Discard()
		return existing, nil
	}
	s.watchers[sessionID] = w
	s.mu.Unlock()
	return w, nil
}

// WorkingDir resolves a session's working directory.
//
// Prefers an open watcher, whose attach reply is the most current answer, and
// falls back to the listing. Needed because a pasted image has to be written next
// to the session it belongs to: the harness will not accept one in a message.
func (s *Service) WorkingDir(ctx context.Context, sessionID string) (string, error) {
	s.mu.RLock()
	watcher := s.watchers[sessionID]
	s.mu.RUnlock()
	if watcher != nil {
		if dir := watcher.Snapshot().WorkingDir; dir != "" {
			return dir, nil
		}
	}

	client, err := s.controlClient(ctx)
	if err != nil {
		return "", err
	}
	infos, err := client.ListSessions(ctx, true)
	if err != nil {
		return "", err
	}
	for _, info := range infos {
		if info.SessionID == sessionID {
			if info.WorkingDir == "" {
				return "", fmt.Errorf("session %s reports no working directory", sessionID)
			}
			return info.WorkingDir, nil
		}
	}

	// Not listed. If this Manager created it, the session is real but has not
	// started yet, and the directory it was created in is still known.
	s.mu.RLock()
	dir, ok := s.createdDirs[sessionID]
	s.mu.RUnlock()
	if ok && dir != "" {
		return dir, nil
	}
	return "", fmt.Errorf("unknown session %s", sessionID)
}

// Watcher returns an open watcher, if any.
func (s *Service) Watcher(sessionID string) (*Watcher, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	w, ok := s.watchers[sessionID]
	return w, ok
}

// SendViaCreator delivers a message over the connection that created a session.
//
// This exists because of a deadlock in the create path. jcode does not list, and
// will not attach, a session that holds no content: attach_session answers with a
// *different*, newly created id rather than an error. So the watcher a new
// session needs cannot exist until the session has content, and the first prompt
// that would give it content was being routed through that missing watcher. The
// result was a session created and then immediately unreachable: the UI opened an
// empty pane, `open` returned 404 forever, and nothing was ever written to disk.
//
// The creator connection is already attached to exactly this session, because
// create_session attached it. Sending the first prompt there breaks the cycle:
// the turn runs, the session gains content, and every later open resolves
// normally through the watcher.
//
// Only for the first message. Once a watcher exists it owns the session, and two
// connections sending to one session is how ordering stops being defined.
func (s *Service) SendViaCreator(sessionID, content string) error {
	s.mu.RLock()
	client, ok := s.creators[sessionID]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("no creator connection for %s", sessionID)
	}
	return client.SendMessage(sessionID, content, false)
}

/**
 * AppendContextViaCreator seeds a just-created session with context, on the
 * connection that created it (the only one attached before a first turn; see
 * SendViaCreator). No turn runs.
 */
func (s *Service) AppendContextViaCreator(ctx context.Context, sessionID, content string) error {
	s.mu.RLock()
	client, ok := s.creators[sessionID]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("no creator connection for %s", sessionID)
	}
	return client.AppendContext(ctx, sessionID, content)
}

// Close releases a watcher. The jcode session keeps running.
func (s *Service) Close(sessionID string) {
	s.mu.Lock()
	w := s.watchers[sessionID]
	delete(s.watchers, sessionID)
	s.mu.Unlock()
	if w != nil {
		w.Stop()
	}
}

// Create makes a new session in workingDir.
//
// create_session is per-connection: a second call on the same connection
// re-homes that connection's session instead of creating another. So each
// creation gets a dedicated connection, retained for the session's lifetime.
func (s *Service) Create(ctx context.Context, workingDir string) (*Summary, error) {
	client, err := harness.Dial(ctx, harness.DialOptions{
		SocketPath: s.socket,
		ClientName: "jcode-manager-create/0.1.0",
	})
	if err != nil {
		return nil, fmt.Errorf("connect for create: %w", err)
	}

	info, err := client.CreateSession(ctx, workingDir)
	if err != nil {
		_ = client.Close()
		return nil, err
	}
	if info == nil {
		_ = client.Close()
		return nil, fmt.Errorf("jcode returned no session")
	}

	// The create reply leaves working_dir empty, so it is read back from
	// list_sessions rather than reported as the caller's request.
	resolved := *info
	if resolved.WorkingDir == "" {
		if list, listErr := client.ListSessions(ctx, true); listErr == nil {
			for _, candidate := range list {
				if candidate.SessionID == resolved.SessionID {
					resolved = candidate
					break
				}
			}
		}
	}

	s.log.Info("session created", "session", resolved.SessionID, "asked", workingDir, "jcode reports", resolved.WorkingDir)
	s.mu.Lock()
	s.creators[resolved.SessionID] = client
	// Remember where it runs. A session that has not started yet is not in
	// list_sessions, so this is the only record of its directory, and pasting an
	// image into it needs one before the first turn has run.
	//
	// Falls back to the requested path because the create reply leaves
	// working_dir empty and the read-back above can only find a session jcode
	// already lists, which a new one is not. The Manager validated this path
	// before calling create, so it is a real directory.
	if dir := resolved.WorkingDir; dir != "" {
		s.createdDirs[resolved.SessionID] = dir
	} else if workingDir != "" {
		s.createdDirs[resolved.SessionID] = workingDir
	}
	s.mu.Unlock()

	// Drain the creator connection so it does not block; the watcher owns
	// streaming on its own connection.
	go func() {
		for range client.Events() {
		}
	}()

	summary := s.summarize(resolved)
	s.bus.Emit(events.TypeSessionCreated, resolved.SessionID, summary)

	if _, err := s.Open(ctx, resolved.SessionID); err != nil {
		if errors.Is(err, ErrSessionNotStarted) {
			// jcode cannot be watched until its first turn has content, which
			// is exactly the turn whose end should notify. Keep trying for a
			// minute, so "finished" and "needs you" are not missed on every
			// session started from the app.
			go s.watchWhenStarted(resolved.SessionID)
		} else {
			s.log.Warn("created session but could not watch it", "session", resolved.SessionID, "error", err)
		}
	}
	return &summary, nil
}

// Peek returns the tail of a transcript without attaching, which is what makes
// list previews cheap.
func (s *Service) Peek(ctx context.Context, sessionID string, limit int) ([]harness.HistoryMessage, error) {
	c, err := s.controlClient(ctx)
	if err != nil {
		return nil, err
	}
	return c.PeekSession(ctx, sessionID, limit)
}

// Archive hides a session from the default view. No transcript is deleted, and
// protocol v1 has no session deletion at all.
func (s *Service) Archive(ctx context.Context, sessionID string) error {
	c, err := s.controlClient(ctx)
	if err != nil {
		return err
	}
	if err := c.ArchiveSession(ctx, sessionID); err != nil {
		return err
	}
	s.Close(sessionID)
	s.bus.Emit(events.TypeSessionUpdated, sessionID, map[string]any{"archived": true})
	return nil
}

// Restore undoes Archive.
func (s *Service) Restore(ctx context.Context, sessionID string) error {
	c, err := s.controlClient(ctx)
	if err != nil {
		return err
	}
	if err := c.RestoreSession(ctx, sessionID); err != nil {
		return err
	}
	s.bus.Emit(events.TypeSessionUpdated, sessionID, map[string]any{"archived": false})
	return nil
}

// Rename sets the jcode-side title.
//
// rename_session is session-scoped, so it must go over a connection attached to
// that session: the control connection is deliberately never attached and answers
// with unknown_session. Opening a watcher is therefore part of renaming.
func (s *Service) Rename(ctx context.Context, sessionID, title string) error {
	watcher, err := s.Open(ctx, sessionID)
	if err != nil {
		return err
	}
	return watcher.Rename(ctx, title)
}

// SetAPIKey hands a provider credential to jcode, which persists it. The
// Manager never stores a key: it forwards one and forgets it.
//
// The provider is the bridge's own id, not the one `jcode auth status --json`
// reports. The bridge accepts six (claude-api, openai-api, openrouter, cursor,
// gemini, jcode) and refuses anything else with invalid_request, so an
// unsupported provider surfaces as a 400 rather than being silently ignored.
func (s *Service) SetAPIKey(ctx context.Context, provider, key string) error {
	return s.withCredentialConn(ctx, func(c *harness.Client) error {
		configured, err := c.SetAPIKey(ctx, provider, key)
		if err != nil {
			return err
		}
		if !configured {
			// The bridge answered credential_updated but says the provider is
			// still unconfigured, which is a refusal wearing a success frame.
			return fmt.Errorf("jcode did not store the key for %s", provider)
		}
		return nil
	})
}

// ClearAPIKey removes a provider credential from jcode.
func (s *Service) ClearAPIKey(ctx context.Context, provider string) error {
	return s.withCredentialConn(ctx, func(c *harness.Client) error {
		_, err := c.ClearAPIKey(ctx, provider)
		return err
	})
}

// withCredentialConn runs fn on a connection the bridge will accept credential
// requests over.
//
// set_api_key and clear_api_key are not session-scoped -- they ignore
// session_id entirely -- but the bridge still refuses them on a connection that
// has never subscribed, with `internal: Client must Subscribe with a
// working_dir before sending stateful requests`. There is no standalone
// subscribe request (both `subscribe` and `set_working_dir` answer
// unknown_request), so create_session is the only way into that state, and the
// long-lived control connection is deliberately never attached.
//
// Hence a connection of its own, dropped afterwards. Ordinarily that would be
// the mistake connPool exists to prevent, but it costs nothing here: jcode does
// not persist a session that never received content, verified by creating one
// and finding it absent from both list_sessions and ~/.jcode. Changing a
// credential is also a once-per-onboarding action rather than anything on a
// request path.
func (s *Service) withCredentialConn(ctx context.Context, fn func(*harness.Client) error) error {
	client, err := harness.Dial(ctx, harness.DialOptions{
		SocketPath: s.socket,
		ClientName: "jcode-manager-credentials/0.1.0",
	})
	if err != nil {
		return err
	}
	defer client.Close()
	// Nothing here reads the stream, so it has to be drained or the read loop
	// blocks once the buffer fills.
	go func() {
		for range client.Events() {
		}
	}()

	if _, err := client.CreateSession(ctx, os.TempDir()); err != nil {
		return err
	}
	return fn(client)
}

// GuardCommand rejects a repeat of the same command within window. Protocol v1
// has no idempotency keys, so this is the conservative Manager-side guard the
// PRD requires.
func (s *Service) GuardCommand(key string, window time.Duration) error {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, t := range s.commandGuard {
		if now.Sub(t) > 5*time.Minute {
			delete(s.commandGuard, k)
		}
	}
	if last, ok := s.commandGuard[key]; ok && now.Sub(last) < window {
		return fmt.Errorf("duplicate command ignored")
	}
	s.commandGuard[key] = now
	return nil
}

// Shutdown releases every watcher and connection. It never stops jcode sessions
// and stops the bridge only if the Manager started it.
func (s *Service) Shutdown() {
	s.mu.Lock()
	watchers := make([]*Watcher, 0, len(s.watchers))
	for _, w := range s.watchers {
		watchers = append(watchers, w)
	}
	s.watchers = map[string]*Watcher{}
	creators := s.creators
	s.creators = map[string]*harness.Client{}
	control := s.control
	s.control = nil
	s.mu.Unlock()

	var wg sync.WaitGroup
	for _, w := range watchers {
		wg.Add(1)
		go func(w *Watcher) { defer wg.Done(); w.Stop() }(w)
	}
	wg.Wait()

	for _, c := range creators {
		_ = c.Close()
	}
	if control != nil {
		_ = control.Close()
	}
	// Watchers returned their connections to the pool as they stopped, so this
	// must come after they have all finished or the sockets would leak.
	if s.pool != nil {
		s.pool.closeAll()
	}
	s.sup.Shutdown()
}

// WatchedCount is exposed for local metrics.
func (s *Service) WatchedCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.watchers)
}

// transcriptUse reports whether a session's transcript holds a real exchange.
//
// The session list cannot tell an artefact from real work by its metadata: both
// are idle, untitled, and in the same directory. The transcript's shape is the
// only thing that separates them, so it is read, and cached by modification
// time so a list of 1,358 sessions costs a few milliseconds rather than a
// second.
func (s *Service) transcriptUse(sessionID string) insights.SessionUse {
	return s.insights.SessionStarted(sessionID)
}

// sessionExists reports whether jcode knows a session id.
//
// Needed because attach_session invents a session for an unknown id instead of
// failing, so asking is the only way to avoid creating one. Archived sessions
// count: they are real, and opening one from a link should reach it rather than
// look like a typo.
//
// An error is returned only when the harness could not be asked. The caller then
// proceeds, because refusing to open a session on the strength of a failed
// lookup would be worse than the stray it avoids.
// sessionExists reports whether the harness knows this id, and returns what it
// said about it.
//
// The SessionInfo matters as much as the bool: this is the last look at the
// session *before* attaching, and attaching rewrites updated_at_ms to now.
// After that the only honest answer to "was it already running" is gone.
func (s *Service) sessionExists(ctx context.Context, sessionID string) (bool, harness.SessionInfo, error) {
	// The cached listing is refreshed on every session list, which is the same
	// request the UI makes just before opening anything.
	s.mu.RLock()
	cached, cachedAt := s.cache, s.cachedAt
	s.mu.RUnlock()
	if time.Since(cachedAt) < 30*time.Second {
		for _, info := range cached {
			if info.SessionID == sessionID {
				return true, info, nil
			}
		}
	}

	client, err := s.controlClient(ctx)
	if err != nil {
		return false, harness.SessionInfo{}, err
	}
	infos, err := client.ListSessions(ctx, true)
	if err != nil {
		return false, harness.SessionInfo{}, err
	}
	s.mu.Lock()
	s.cache = infos
	s.cachedAt = time.Now().UTC()
	s.mu.Unlock()

	for _, info := range infos {
		if info.SessionID == sessionID {
			return true, info, nil
		}
	}
	return false, harness.SessionInfo{}, nil
}

// watchWhenStarted opens a just-created session as soon as jcode lets it be
// attached (after the first prompt has given it content).
func (s *Service) watchWhenStarted(sessionID string) {
	for i := 0; i < 40; i++ {
		time.Sleep(1500 * time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, err := s.Open(ctx, sessionID)
		cancel()
		if err == nil {
			return
		}
		if !errors.Is(err, ErrSessionNotStarted) {
			return
		}
	}
	s.log.Warn("created session never became watchable", "session", sessionID)
}
