package codex

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

/*
 * Reading a Codex thread back from disk.
 *
 * The Manager used to answer with an empty history for every Codex session,
 * on the belief that the CLI "keeps its own thread but offers no way to read
 * it back". That was wrong, and the cost was total: opening a Codex session
 * showed a blank transcript no matter how much had been said in it. The live
 * events of the current process were the only thing that ever appeared, so
 * reopening the app lost the conversation.
 *
 * The CLI writes a JSONL rollout per thread under
 * ~/.codex/sessions/YYYY/MM/DD/rollout-<timestamp>-<thread>.jsonl. Every line
 * is an object with a `type`; the ones that carry the conversation are
 * `response_item`.
 *
 * This reads that file. It does not parse the CLI's whole schema, because most
 * of it is not a contract: unknown line types and unknown payload shapes are
 * skipped rather than treated as errors, so a CLI release that adds a frame
 * does not empty the transcript again.
 */

// HistoryEntry is one turn of a recorded thread.
type HistoryEntry struct {
	// Role is "user" or "assistant". Anything else is dropped before this.
	Role string    `json:"role"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// rolloutLine is the envelope every line of the file shares.
type rolloutLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

// rolloutItem is the payload of a `response_item` line.
type rolloutItem struct {
	Type    string `json:"type"`
	Role    string `json:"role"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

/*
 * sessionsRoot is where the CLI keeps its rollouts.
 *
 * A variable so a test can point it somewhere harmless. The default follows
 * CODEX_HOME when set, which is how the CLI itself is redirected.
 */
var sessionsRoot = func() string {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return filepath.Join(home, "sessions")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex", "sessions")
}

/*
 * FindRollout locates the file holding a thread.
 *
 * By walking rather than by computing a path: the file name carries the
 * timestamp of the thread's first turn, which this package does not know, and
 * the date directories are the CLI's business rather than a format to depend
 * on. There are few files and the walk stops at the first match.
 */
func FindRollout(threadID string) string {
	root := sessionsRoot()
	if root == "" || strings.TrimSpace(threadID) == "" {
		return ""
	}

	var found string
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || found != "" {
			// A directory that cannot be read is not a reason to fail the
			// lookup: the thread may well be in the next one.
			return nil //nolint:nilerr // keep walking
		}
		if entry.IsDir() {
			return nil
		}
		if strings.HasSuffix(entry.Name(), threadID+".jsonl") {
			found = path
		}
		return nil
	})
	return found
}

/*
 * TranscriptBytes is the size of each thread's stored rollout, by thread id.
 *
 * The sidebar shows this beside every session, and every Codex row read 0 B
 * however long the conversation had grown -- measured against a real store,
 * 35 of 35 Codex sessions reported zero while jcode and Claude Code rows
 * reported real sizes. Codex simply never filled the field in.
 *
 * One walk for the whole set rather than a FindRollout per session. The walk
 * costs ~8ms against 85 files here, so asking per session would have put
 * ~266ms of disk work inside the manager's read lock, growing with both the
 * session count and the rollout count.
 *
 * A thread with no file is absent from the map rather than present as zero,
 * so a caller can tell "not run yet" from "ran and wrote nothing".
 */
/*
 * rolloutName matches the trailing uuid of `rollout-<timestamp>-<thread>.jsonl`.
 *
 * Anchored at both ends so a stray file in the sessions directory is skipped
 * rather than counted under a nonsense thread id.
 */
var rolloutName = regexp.MustCompile(
	`^rollout-.*-([0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12})\.jsonl$`,
)

func threadFromRollout(name string) string {
	match := rolloutName.FindStringSubmatch(name)
	if match == nil {
		return ""
	}
	return match[1]
}

func TranscriptBytes() map[string]int64 {
	sizes := map[string]int64{}
	root := sessionsRoot()
	if root == "" {
		return sizes
	}

	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			// An unreadable directory is not a reason to fail the whole
			// listing: the other threads are still perfectly measurable.
			return nil //nolint:nilerr // keep walking
		}
		name := entry.Name()
		// rollout-<timestamp>-<thread>.jsonl. Splitting on "-" does not work:
		// both the timestamp and the uuid contain them, so the id is matched
		// as the trailing uuid instead.
		thread := threadFromRollout(name)
		if thread == "" {
			return nil
		}
		info, statErr := entry.Info()
		if statErr != nil {
			return nil
		}
		sizes[thread] = info.Size()
		return nil
	})
	return sizes
}

/*
 * History reads a thread's conversation.
 *
 * Returns an empty slice rather than an error when the thread has no file
 * yet: a session created but never run is a normal state, and the transcript
 * should show nothing rather than an error where the conversation goes.
 */
func History(threadID string, limit int) ([]HistoryEntry, error) {
	out := []HistoryEntry{}
	path := FindRollout(threadID)
	if path == "" {
		return out, nil
	}

	file, err := os.Open(path)
	if err != nil {
		return out, nil
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	/*
	 * A generous line limit.
	 *
	 * These lines carry whole tool outputs and base instructions; the default
	 * 64KB would silently stop the scan partway through a thread, which looks
	 * exactly like a short conversation.
	 */
	scanner.Buffer(make([]byte, 0, 256*1024), 16*1024*1024)

	for scanner.Scan() {
		var line rolloutLine
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			continue
		}
		if line.Type != "response_item" {
			continue
		}

		var item rolloutItem
		if err := json.Unmarshal(line.Payload, &item); err != nil {
			continue
		}
		if item.Type != "message" {
			// Reasoning items carry encrypted content and no readable text.
			continue
		}
		/*
		 * Only what a person said or was told.
		 *
		 * `developer` messages are the harness talking to the model — sandbox
		 * rules, skill instructions, plugin lists — and showing them would
		 * bury the conversation in machinery the user never wrote.
		 */
		if item.Role != "user" && item.Role != "assistant" {
			continue
		}

		text := joinContent(item)
		if text == "" || isInjectedContext(text) {
			continue
		}

		entry := HistoryEntry{Role: item.Role, Text: text}
		if at, err := time.Parse(time.RFC3339Nano, line.Timestamp); err == nil {
			entry.At = at.UTC()
		}
		out = append(out, entry)
	}

	// Newest last, which is the order a transcript is read in. Stable, because
	// several entries can share a timestamp to the millisecond.
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })

	if limit > 0 && len(out) > limit {
		// The tail: a long thread's recent turns are the ones being read.
		out = out[len(out)-limit:]
	}
	return out, nil
}

func joinContent(item rolloutItem) string {
	var parts []string
	for _, block := range item.Content {
		if text := strings.TrimSpace(block.Text); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}

/*
 * isInjectedContext spots a message the harness wrote as if it were the user.
 *
 * The CLI injects environment and plugin blocks with role "user", wrapped in
 * an XML-ish tag. They are indistinguishable from a real prompt by role alone,
 * and showing them puts "<environment_context><cwd>/private/tmp</cwd>..." in
 * the transcript where the person's own words belong.
 *
 * Matched on the opening tag rather than by a list of known names, so a new
 * kind of injection is filtered too.
 *
 * The closing tag is looked for anywhere after the opening one, not at the end
 * of the message: the CLI concatenates several blocks into a single injected
 * turn, and a real thread had "<recommended_plugins>...</recommended_plugins>"
 * followed by an entire "<environment_context>". Requiring the message to end
 * with its own closing tag let that one through, and it appeared in the
 * transcript as something the user had apparently typed.
 *
 * A real prompt that happens to open with a tag and close it later would be
 * filtered too. That is the right way round to be wrong: this text is written
 * by the harness far more often than a person writes XML at a prompt, and the
 * cost of showing machinery is a transcript nobody can read.
 */
func isInjectedContext(text string) bool {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "<") {
		return false
	}
	end := strings.IndexAny(trimmed, " \n>")
	if end <= 1 {
		return false
	}
	name := trimmed[1:end]
	// Rejects "<3 attempts left" and similar: a name, not any bracket.
	for _, r := range name {
		if !(r == '_' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return strings.Contains(trimmed, "</"+name+">")
}
