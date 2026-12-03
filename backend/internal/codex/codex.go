// Package codex runs agent sessions on the OpenAI Codex CLI.
//
// The third runtime, and shaped like the second rather than the first: a
// process per turn driven with `codex exec --json`, not a long-lived bridge
// like jcode's. See internal/claudecode for the same pattern and the reasoning
// behind modelling each runtime honestly instead of pretending they are one.
//
// One difference from Claude Code matters throughout. Claude Code accepts a
// caller-assigned `--session-id`, so the Manager owns the mapping from the
// start. Codex assigns its own thread id and reports it in the first frame, so
// a Codex session has a Manager id immediately and a thread id only once its
// first turn has run. Everything about resuming follows from that.
//
// Verified against codex-cli 0.146.0; see docs/CODEX_RUNTIME.md.
package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"

	"github.com/bhargava/equal-work-manager/backend/internal/sandbox"
)

// Binary is the CLI this package drives. Overridable for tests.
var Binary = "codex"

// ExtraArgs, when set, adds arguments after the subcommand (the Dispatch MCP
// server for agent sessions, MCP Phase 0). Nil means none.
var ExtraArgs func() []string

// MCPAllowed, when set, decides per session whether ExtraArgs (the MCP wiring) applies.
var MCPAllowed func(sessionID string) bool

func mcpOn(sessionID string) bool {
	return ExtraArgs != nil && (MCPAllowed == nil || MCPAllowed(sessionID))
}

// Available reports whether the CLI is installed, so the UI can offer the
// runtime only when choosing it would actually work.
func Available() bool {
	_, err := exec.LookPath(Binary)
	return err == nil
}

// Version returns the CLI's reported version, for diagnostics.
func Version(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, Binary, "--version").Output()
	if err != nil {
		return "", err
	}
	return parseVersion(string(out)), nil
}

/*
 * parseVersion takes the version out of the CLI's version line.
 *
 * `codex --version` answers "codex-cli 0.146.0", the whole of which used to be
 * returned as the version. Every caller then puts a name in front of it, so
 * Settings read "Codex codex-cli 0.146.0" — the product named twice with a
 * build artefact's name between.
 *
 * The rule is narrow on purpose: drop a leading token only when a later token
 * looks like a version. A CLI that one day answers with a bare "0.147.0", or
 * with something this does not recognise, is passed through unchanged rather
 * than silently having its first word eaten.
 */
func parseVersion(out string) string {
	text := strings.TrimSpace(out)
	fields := strings.Fields(text)
	if len(fields) < 2 {
		return text
	}
	for _, field := range fields[1:] {
		if versionish.MatchString(field) {
			return field
		}
	}
	return text
}

// A leading digit and at least one dot: enough to tell "0.146.0" from a name,
// without pretending to parse semver the CLI never promised.
var versionish = regexp.MustCompile(`^v?\d+\.\d`)

/**
 * LoggedIn reports whether the CLI has credentials.
 *
 * Separate from Available because they fail differently and the fix differs:
 * a missing binary needs an install, a missing login needs `codex login`. A
 * session started without credentials fails on its first turn, which is a
 * worse way to learn either.
 */
func LoggedIn(ctx context.Context) (bool, string) {
	out, err := exec.CommandContext(ctx, Binary, "login", "status").CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return false, text
	}
	// The CLI answers in one line, e.g. "Logged in using ChatGPT". Matching on
	// the phrase rather than the exit code alone, because a status command that
	// succeeds at reporting "not logged in" also exits zero.
	return strings.Contains(strings.ToLower(text), "logged in"), text
}

// Event is one thing that happened during a turn, normalised away from the
// CLI's wire shape so the Manager's event bus does not learn it.
type Event struct {
	// Kind is "assistant", "reasoning", "tool", or "error".
	Kind string
	// Text is the assistant's words, a command that ran, or an error message.
	Text string
}

// Turn is a completed exchange.
type Turn struct {
	Reply string
	// Tokens is what the turn cost, as the CLI reports it. Codex reports tokens
	// rather than currency, so this package does not invent a price.
	InputTokens  int
	OutputTokens int
}

/**
 * Session is one Codex conversation.
 *
 * ID is the Manager's own, assigned before anything runs so the session is
 * addressable immediately. ThreadID is the CLI's, learned from the first
 * turn's opening frame and needed to resume.
 */
type Session struct {
	ID         string
	WorkingDir string

	mu       sync.Mutex
	threadID string
	// running is the process of the turn in flight, so it can be interrupted.
	running *exec.Cmd
	model   string
}

// NewSession prepares a session. Nothing runs until the first Send.
func NewSession(id, workingDir string) *Session {
	return &Session{ID: id, WorkingDir: workingDir}
}

// Running reports whether a turn is in flight.
func (s *Session) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running != nil
}

// ThreadID is the CLI's own id for this conversation, empty until a turn has
// run. Exposed so the Manager can persist it and resume across a restart.
func (s *Session) ThreadID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.threadID
}

// SetThreadID restores a thread learned in a previous process.
func (s *Session) SetThreadID(id string) {
	s.mu.Lock()
	s.threadID = id
	s.mu.Unlock()
}

// SetModel chooses the model for later turns. Empty means the CLI's default.
func (s *Session) SetModel(model string) {
	s.mu.Lock()
	s.model = model
	s.mu.Unlock()
}

/*
 * Model reports the model this session's next turn will use.
 *
 * Empty means nothing was chosen here, and the CLI's own configured default
 * applies. The caller reports that rather than guessing at a name, because a
 * picker showing the wrong model is worse than one showing none.
 */
func (s *Session) Model() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.model
}

/**
 * Send runs one turn and streams its events.
 *
 * onEvent is called as lines arrive, so the caller sees the reply while it is
 * being written rather than after the turn ends.
 */
func (s *Session) Send(ctx context.Context, prompt string, onEvent func(Event)) (*Turn, error) {
	s.mu.Lock()
	if s.running != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("a turn is already running for %s", s.ID)
	}
	thread := s.threadID
	model := s.model
	s.mu.Unlock()

	/**
	 * A note about the sandbox, on the first turn only.
	 *
	 * `thread` is empty exactly when this session has not run before, which is
	 * the same condition argsFor uses to decide between `exec` and
	 * `exec resume`. Documentation for the model, never the restriction; see
	 * internal/sandbox/orientation.go.
	 */
	if thread == "" {
		prompt = sandbox.WithOrientation(prompt, s.WorkingDir)
		prompt = sandbox.WithTerse(prompt)
		if mcpOn(s.ID) {
			prompt = sandbox.WithDocsHint(prompt, s.ID)
			prompt = sandbox.WithMailHint(prompt)
		}
	}

	args := argsForSession(thread, s.WorkingDir, model, prompt, mcpOn(s.ID))

	cmd := exec.CommandContext(ctx, Binary, args...)
	cmd.Dir = s.WorkingDir
	/**
	 * Confined to the working directory.
	 *
	 * Returns the command unchanged where sandboxing is unavailable or turned
	 * off, so this cannot make the runtime unrunnable; the Manager reports
	 * that state separately rather than silently pretending. See
	 * internal/sandbox.
	 */
	cmd = sandbox.Wrap(ctx, cmd, s.WorkingDir)
	/**
	 * Closed, not inherited.
	 *
	 * Without this the CLI prints "Reading additional input from stdin..." and
	 * waits forever. An early probe of this runtime looked like a five-minute
	 * hang and was nearly written off as the CLI being too slow; it was waiting
	 * for input that was never coming.
	 */
	cmd.Stdin = nil

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	// Captured rather than discarded: when the CLI refuses a turn, the reason
	// is here and nowhere else.
	var stderr strings.Builder
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start codex: %w", err)
	}

	s.mu.Lock()
	s.running = cmd
	s.mu.Unlock()

	turn := &Turn{}
	scanner := bufio.NewScanner(stdout)
	// Model output is long: a fenced file easily passes the default 64KB line
	// limit, and a truncated line is unparseable JSON.
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	for scanner.Scan() {
		event, threadID, usage := parseLine(scanner.Bytes())
		if threadID != "" {
			s.mu.Lock()
			s.threadID = threadID
			s.mu.Unlock()
		}
		if usage != nil {
			turn.InputTokens = usage.Input
			turn.OutputTokens = usage.Output
		}
		if event != nil {
			// The last assistant message is the reply. Codex can emit several
			// across one turn, around tool calls, and the final one is the
			// answer rather than the narration on the way to it.
			if event.Kind == "assistant" {
				turn.Reply = event.Text
			}
			if onEvent != nil {
				onEvent(*event)
			}
		}
	}

	waitErr := cmd.Wait()

	s.mu.Lock()
	s.running = nil
	s.mu.Unlock()

	if waitErr != nil {
		if reason := strings.TrimSpace(stderr.String()); reason != "" {
			return nil, fmt.Errorf("codex: %s", reason)
		}
		return nil, fmt.Errorf("codex: %w", waitErr)
	}
	return turn, nil
}

// Interrupt stops the turn in flight.
//
// A signal to the process, because that is the only lever a subprocess runtime
// offers: there is no soft interrupt to deliver mid-turn. The caller must not
// present it as one.
func (s *Session) Interrupt() error {
	s.mu.Lock()
	cmd := s.running
	s.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return fmt.Errorf("no turn is running for %s", s.ID)
	}
	return cmd.Process.Kill()
}

/**
 * argsFor builds one invocation.
 *
 * Separate from Send so the two shapes can be asserted without running a CLI.
 * They differ by more than the subcommand: `codex exec resume <id> -C <dir>`
 * is rejected with a usage error suggesting `-- -C`, so a resumed turn takes
 * its working directory from the process instead. cmd.Dir sets that and is
 * correct either way, which is why the flag is omitted rather than replaced.
 */
func argsFor(thread, workingDir, model, prompt string) []string {
	return argsForSession(thread, workingDir, model, prompt, ExtraArgs != nil)
}

func argsForSession(thread, workingDir, model, prompt string, withMCP bool) []string {
	var args []string
	if thread != "" {
		args = []string{"exec", "resume", thread, "--json", "--skip-git-repo-check"}
	} else {
		args = []string{"exec", "--json", "--skip-git-repo-check", "-C", workingDir}
	}
	// Omitted when unset, so the CLI's own default applies rather than this
	// package inventing one that then drifts from it.
	if model != "" {
		args = append(args, "--model", model)
	}
	if withMCP {
		args = append(args, ExtraArgs()...)
	}
	return append(args, prompt)
}

type usage struct{ Input, Output int }

/**
 * parseLine turns one wire line into an event, a thread id, or a usage report.
 *
 * Unknown frames are ignored rather than treated as errors: the CLI emits
 * progress chatter (`item.started`, reasoning frames) whose shape is not a
 * contract, and a runtime that broke whenever a new frame type appeared would
 * break on every CLI release.
 */
func parseLine(line []byte) (*Event, string, *usage) {
	var frame struct {
		Type     string `json:"type"`
		ThreadID string `json:"thread_id"`
		Item     struct {
			Type    string `json:"type"`
			Text    string `json:"text"`
			Command string `json:"command"`
		} `json:"item"`
		Usage struct {
			Input  int `json:"input_tokens"`
			Output int `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(line, &frame) != nil {
		return nil, "", nil
	}

	switch frame.Type {
	case "thread.started":
		return nil, frame.ThreadID, nil
	case "turn.completed":
		return nil, "", &usage{Input: frame.Usage.Input, Output: frame.Usage.Output}
	case "item.completed":
		switch frame.Item.Type {
		case "agent_message":
			return &Event{Kind: "assistant", Text: frame.Item.Text}, "", nil
		case "command_execution":
			return &Event{Kind: "tool", Text: frame.Item.Command}, "", nil
		case "reasoning":
			/*
			 * The model's summarised thinking.
			 *
			 * Dropped before, so a Codex turn at high reasoning effort showed
			 * a pause and then an answer, where the same turn in jcode shows
			 * what the model was working on. Observed from the CLI:
			 * {"type":"item.completed","item":{"type":"reasoning","text":
			 * "**Planning concise Euclid proof**"}}.
			 *
			 * It is a summary the model chose to emit, not a private chain of
			 * thought: the rollout's own reasoning items carry encrypted
			 * content and no text, and those are a different thing that stays
			 * out of the transcript.
			 */
			return &Event{Kind: "reasoning", Text: frame.Item.Text}, "", nil
		}
	case "error":
		return &Event{Kind: "error", Text: frame.Item.Text}, "", nil
	}
	return nil, "", nil
}
