// Package claudecode runs agent sessions on the Claude Code CLI.
//
// The Manager's other runtime, jcode, is a long-lived bridge the Manager
// attaches to over a Unix socket. Claude Code is shaped differently: it is a
// process per turn, driven with `--print --output-format=stream-json`, and it
// keeps its own conversation on disk under ~/.claude/projects. There is no
// socket to attach to and no mid-turn channel to steer through.
//
// That difference is why this is a package rather than a flag on the harness
// client. Pretending the two are the same would mean either crippling jcode
// down to what a subprocess can do, or offering Claude Code controls that can
// only fail. Instead each runtime is modelled honestly and the API reports what
// a given session actually supports; see Capabilities.
//
// Verified against Claude Code 2.1.252:
//
//   - `--session-id <uuid>` lets the caller assign the id, so the Manager owns
//     the mapping rather than scraping it back out of the output.
//   - `--print --output-format=stream-json --verbose` emits one JSON object per
//     line: system frames, assistant messages, and a final `result` carrying
//     the reply, the cost, and the turn count.
//   - `--resume <id>` continues the conversation with its context intact.
//   - stdin must be closed or the CLI waits three seconds for piped input.
package claudecode

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sandbox"
)

// Binary is the CLI this package drives. Overridable for tests.
var Binary = "claude"

// ExtraArgs, when set, adds arguments to every turn (the Dispatch MCP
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
	return strings.TrimSpace(string(out)), nil
}

// Event is one thing that happened during a turn, normalised away from the
// CLI's wire shape so the Manager's event bus does not learn it.
type Event struct {
	// Kind is "assistant", "tool", "result", or "error".
	Kind string
	// Text is the assistant's words, a tool's name, or an error message.
	Text string
	// Cost and Turns come from the result frame; zero elsewhere.
	Cost  float64
	Turns int
}

// Turn is a completed exchange.
type Turn struct {
	Reply string
	Cost  float64
	Turns int
}

/**
 * Session is one Claude Code conversation.
 *
 * The id is a UUID the Manager assigns, which is what makes a session
 * addressable before it has run: `--session-id` on the first turn, `--resume`
 * on every one after. Claude Code rejects a reused `--session-id`, so the
 * distinction matters and is not cosmetic.
 */
type Session struct {
	ID         string
	WorkingDir string

	mu      sync.Mutex
	started bool
	// running is the process of the turn in flight, so it can be interrupted.
	running *exec.Cmd
	/**
	 * The model every turn runs on, or "" for whatever the CLI defaults to.
	 *
	 * Held here rather than sent once at creation, because the CLI takes
	 * `--model` per invocation and a session is a sequence of invocations:
	 * there is no long-lived process to tell about a change. Choosing a model
	 * therefore means remembering it and passing it next time.
	 */
	model string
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

/**
 * Send runs one turn and streams its events.
 *
 * onEvent is called from the reader goroutine as lines arrive, so the caller
 * sees the assistant's words while they are being written rather than after the
 * turn ends. It returns the completed turn once the CLI exits.
 *
 * The first turn assigns the id and later ones resume it. Getting that the
 * wrong way round fails loudly rather than silently starting a new
 * conversation: `--session-id` on an existing id is refused by the CLI.
 */
func (s *Session) Send(ctx context.Context, prompt string, onEvent func(Event)) (*Turn, error) {
	s.mu.Lock()
	if s.running != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("a turn is already running for %s", s.ID)
	}
	resume := s.started
	model := s.model
	s.mu.Unlock()

	args := []string{
		"--print",
		"--output-format=stream-json",
		"--verbose",
	}
	// Appended, never replacing: --system-prompt would discard the CLI's own
	// instructions, which are what make it a coding agent rather than a chat
	// box. This only adds a house style on top.
	if style := strings.TrimSpace(HouseStyle()); style != "" {
		args = append(args, "--append-system-prompt", style)
	}
	// Per turn, because that is the only place the CLI accepts it. Omitted
	// entirely when unset, so the CLI's own default applies rather than this
	// package inventing one.
	if model != "" {
		args = append(args, "--model", model)
	}
	if mcpOn(s.ID) {
		args = append(args, ExtraArgs()...)
	}
	if resume {
		args = append(args, "--resume", s.ID)
	} else {
		args = append(args, "--session-id", s.ID)
		/**
		 * A note about the sandbox, on the first turn only.
		 *
		 * Documentation, not a control: the restriction is the mount
		 * namespace. Without it an agent meeting the edge reads "No such file
		 * or directory" as a broken checkout and re-clones. Only when this
		 * session is new, because repeating it every turn spends context
		 * restating something unchanged and pushes the user's words further
		 * from the end.
		 */
		prompt = sandbox.WithOrientation(prompt, s.WorkingDir)
		if mcpOn(s.ID) {
			prompt = sandbox.WithDocsHint(prompt, s.ID)
			prompt = sandbox.WithMailHint(prompt)
		}
	}
	args = append(args, prompt)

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
	// Closed, not inherited: the CLI waits three seconds for piped stdin and
	// then warns, which would put a needless delay on every turn.
	cmd.Stdin = nil

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	// Captured rather than discarded: when the CLI refuses a turn, the reason is
	// here and nowhere else.
	var stderr strings.Builder
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start claude: %w", err)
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
		event, complete, ok := parseLine(scanner.Bytes())
		if !ok {
			continue
		}
		if complete != nil {
			turn = complete
		}
		if event != nil && onEvent != nil {
			onEvent(*event)
		}
	}

	waitErr := cmd.Wait()

	s.mu.Lock()
	s.running = nil
	if waitErr == nil {
		// Only a turn that actually ran makes the id resumable. Marking it
		// started after a failure would send `--resume` for a conversation the
		// CLI never created, which fails on every later attempt.
		s.started = true
	}
	s.mu.Unlock()

	if waitErr != nil {
		if reason := strings.TrimSpace(stderr.String()); reason != "" {
			return nil, fmt.Errorf("claude: %s", reason)
		}
		return nil, fmt.Errorf("claude: %w", waitErr)
	}
	return turn, nil
}

// Interrupt stops the turn in flight.
//
// A signal to the process, because that is the only lever a subprocess runtime
// offers: there is no soft interrupt to deliver mid-turn, and no way to say
// "stop but keep going with this instead". The caller must not present it as
// one.
func (s *Session) Interrupt() error {
	s.mu.Lock()
	cmd := s.running
	s.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return fmt.Errorf("no turn is running for %s", s.ID)
	}
	return cmd.Process.Kill()
}

// parseLine turns one wire line into an event, and a Turn when it is the final
// result frame. Unknown frames are ignored: the CLI emits hook and system
// chatter whose shape is not a contract.
func parseLine(line []byte) (*Event, *Turn, bool) {
	var frame struct {
		Type    string  `json:"type"`
		Subtype string  `json:"subtype"`
		Result  string  `json:"result"`
		Cost    float64 `json:"total_cost_usd"`
		Turns   int     `json:"num_turns"`
		IsError bool    `json:"is_error"`
		Message struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
				Name string `json:"name"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &frame) != nil {
		return nil, nil, false
	}

	switch frame.Type {
	case "assistant":
		var text, tool strings.Builder
		for _, block := range frame.Message.Content {
			switch block.Type {
			case "text":
				text.WriteString(block.Text)
			case "tool_use":
				tool.WriteString(block.Name)
			}
		}
		if text.Len() > 0 {
			return &Event{Kind: "assistant", Text: text.String()}, nil, true
		}
		if tool.Len() > 0 {
			return &Event{Kind: "tool", Text: tool.String()}, nil, true
		}
		return nil, nil, false

	case "result":
		turn := &Turn{Reply: frame.Result, Cost: frame.Cost, Turns: frame.Turns}
		kind := "result"
		if frame.IsError {
			kind = "error"
		}
		return &Event{Kind: kind, Text: frame.Result, Cost: frame.Cost, Turns: frame.Turns}, turn, true
	}
	return nil, nil, false
}

/**
 * TranscriptPath locates a session's conversation on disk.
 *
 * Claude Code stores one JSONL per session under a directory named for the
 * working directory, with the path separators replaced by dashes. Derived
 * rather than searched, so reading a transcript does not depend on scanning
 * every project the user has ever opened.
 */
func TranscriptPath(workingDir, sessionID string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	/**
	 * Resolved, not merely cleaned.
	 *
	 * The CLI slugs the directory it actually ran in, which is the real path
	 * after symlinks. On macOS /tmp is a link to /private/tmp, so a session
	 * started in /tmp/x is stored under -private-tmp-x while cleaning alone
	 * derives -tmp-x, and the transcript reads as empty for a conversation that
	 * is sitting on disk. Measured against a real session before this.
	 *
	 * A path that cannot be resolved falls back to the cleaned form rather than
	 * failing: a missing directory should produce an empty transcript, which is
	 * what the caller already handles.
	 */
	clean := filepath.Clean(workingDir)
	clean = resolvePath(clean)
	// The CLI's own slugging: every separator and dot becomes a dash, so
	// /private/tmp/cc-probe is -private-tmp-cc-probe.
	slug := strings.NewReplacer(string(filepath.Separator), "-", ".", "-").Replace(clean)
	return filepath.Join(home, ".claude", "projects", slug, sessionID+".jsonl"), nil
}

/**
 * resolvePath expands symlinks, including for a path that does not exist.
 *
 * EvalSymlinks fails outright on a missing path, which is the common case for
 * a directory that has since been removed, so resolving the nearest existing
 * ancestor and re-attaching the rest is what makes the answer stable whether
 * or not the directory is still there.
 */
func resolvePath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	// Walk up to something that exists, then put the trailing segments back.
	var trailing []string
	current := path
	for {
		parent := filepath.Dir(current)
		if parent == current {
			return path
		}
		trailing = append([]string{filepath.Base(current)}, trailing...)
		if resolved, err := filepath.EvalSymlinks(parent); err == nil {
			return filepath.Join(append([]string{resolved}, trailing...)...)
		}
		current = parent
	}
}

// Message is one entry of a stored conversation.
type Message struct {
	Role string
	Text string
	At   time.Time
}

/**
 * TranscriptBytes is the size of the stored conversation on disk.
 *
 * The sidebar shows this beside every session, and a Claude Code row reported
 * 0 B however long the conversation had grown, because the merged summary
 * simply never filled the field in. The file is the same evidence jcode's own
 * figure comes from, so the two columns now mean the same thing.
 *
 * Zero for a session that has not run: an honest "nothing yet" rather than an
 * error, matching how a missing transcript is treated everywhere else here.
 */
func TranscriptBytes(workingDir, sessionID string) int64 {
	path, err := TranscriptPath(workingDir, sessionID)
	if err != nil {
		return 0
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return 0
	}
	return info.Size()
}

/**
 * HasTranscript says whether the CLI actually holds this conversation.
 *
 * The one honest test of whether `--resume <id>` can work. The Manager records
 * a session when it mints the id, which is before the first turn runs, so a
 * recorded id proves only that the Manager intended a conversation, not that
 * one exists. Resuming an id the CLI never created fails with "No conversation
 * found with session ID" on every attempt, permanently.
 *
 * The file's presence is the whole question, so this deliberately does not read
 * or parse it.
 */
func HasTranscript(workingDir, sessionID string) bool {
	path, err := TranscriptPath(workingDir, sessionID)
	if err != nil {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

/**
 * Transcript reads a stored conversation.
 *
 * Best effort by design: a session that has not run yet has no file, which is
 * an empty transcript rather than an error, exactly as a missing todo file is
 * for jcode. Unparseable lines are skipped because the format is the CLI's own
 * and may gain frames the Manager does not know.
 */
func Transcript(workingDir, sessionID string) ([]Message, error) {
	path, err := TranscriptPath(workingDir, sessionID)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []Message{}, nil
		}
		return nil, err
	}
	defer file.Close()

	out := []Message{}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		var entry struct {
			Type      string `json:"type"`
			Timestamp string `json:"timestamp"`
			Message   struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(scanner.Bytes(), &entry) != nil {
			continue
		}
		if entry.Type != "user" && entry.Type != "assistant" {
			continue
		}
		text := textOf(entry.Message.Content)
		if strings.TrimSpace(text) == "" {
			continue
		}
		message := Message{Role: entry.Message.Role, Text: text}
		if at, err := time.Parse(time.RFC3339Nano, entry.Timestamp); err == nil {
			message.At = at.UTC()
		}
		out = append(out, message)
	}
	return out, scanner.Err()
}

// textOf flattens a content field that is either a plain string or a list of
// typed blocks, which is how the CLI writes user and assistant turns
// respectively.
func textOf(raw json.RawMessage) string {
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		return plain
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var out strings.Builder
	for _, block := range blocks {
		if block.Type == "text" {
			out.WriteString(block.Text)
		}
	}
	return out.String()
}

// Model reports the model this session runs on, or "" for the CLI's default.
func (s *Session) Model() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.model
}

/**
 * SetModel chooses the model for every later turn.
 *
 * Refused while a turn is running. The flag is read when the subprocess starts,
 * so a change mid-turn would appear to take effect while the running answer
 * still came from the previous model: a silent lie about which model produced
 * what. Waiting is the honest option, and turns are short.
 *
 * An empty string is allowed and means "go back to the CLI's default", which is
 * a real choice rather than a missing one.
 */
func (s *Session) SetModel(model string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running != nil {
		return fmt.Errorf("a turn is running; the model applies from the next one")
	}
	s.model = strings.TrimSpace(model)
	return nil
}

/**
 * Models are the aliases the CLI documents, newest first.
 *
 * A fixed list, unlike jcode's, because the Claude Code CLI exposes no way to
 * enumerate them: `--model` takes an alias or a full name and validates on use.
 * Aliases rather than pinned names on purpose, since an alias keeps meaning the
 * latest of its line as new versions ship, which is what someone picking
 * "Opus" from a menu means.
 *
 * Any full model name still works: the picker is a convenience over a field
 * that accepts more than it lists.
 *
 * Each alias was checked against the installed CLI before being listed, so this
 * is a record of what actually answers rather than what the help text implies.
 */
func Models() []ModelChoice {
	return []ModelChoice{
		{ID: "fable", Label: "Fable", Description: "Newest, most capable"},
		{ID: "opus", Label: "Opus", Description: "Deep reasoning, slowest"},
		{ID: "sonnet", Label: "Sonnet", Description: "Balanced capability and speed"},
		{ID: "haiku", Label: "Haiku", Description: "Fastest, for simple work"},
	}
}

// ModelChoice is one option the model picker can offer.
type ModelChoice struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

/**
 * The house style appended to every Claude Code turn's system prompt.
 *
 * Set by the Manager at startup from the user's preference; empty means the
 * agent writes however it normally would, which is the default. A package-level
 * value rather than a per-session field because it is a property of this
 * installation's taste, not of one conversation.
 *
 * Guarded by its own mutex: the setting can be changed from an HTTP handler
 * while a turn is being assembled on another goroutine.
 */
var (
	houseStyleMu sync.RWMutex
	houseStyle   string
)

// HouseStyle returns the instruction appended to each turn, or "".
func HouseStyle() string {
	houseStyleMu.RLock()
	defer houseStyleMu.RUnlock()
	return houseStyle
}

// SetHouseStyle sets the instruction appended to each later turn.
func SetHouseStyle(style string) {
	houseStyleMu.Lock()
	houseStyle = strings.TrimSpace(style)
	houseStyleMu.Unlock()
}

/**
 * ExpressiveStyle asks for emoji and Markdown emphasis in replies.
 *
 * Written as guidance rather than a rule, and scoped to what actually helps a
 * reader scan a transcript: a marker at the front of a status line, and bold on
 * the finding. An instruction to decorate everything produces replies that are
 * harder to read than plain prose, which would defeat the point.
 *
 * Colour is not requested, because a model cannot emit colour: the transcript
 * renders errors red and bold on its own. What the model can contribute is the
 * emphasis and the symbol, so that is all this asks for.
 */
const ExpressiveStyle = `Formatting: use a leading emoji on status lines (✅ done, ⚠️ caution, ❌ failure, 🔍 investigating) and **bold** for the key finding of an answer. Keep prose itself plain: do not decorate every sentence, and never let formatting replace a clear explanation.`

/**
 * TerseStyle is the "caveman" mode: short replies that keep every technical fact.
 *
 * It shrinks what the agent writes, which is the part of a session the person pays for in output tokens and
 * reading time. It must not shrink the work: code, commands, paths, errors and numbers stay exact, and a warning
 * about something destructive is still written in full, because a clipped warning is how a mistake gets made.
 */
const TerseStyle = sandbox.TerseStyle
