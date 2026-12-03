// Package insights reads the side-channel facts about a session that the
// harness API does not expose: the agent's todo list, the memories it has
// stored for a project, and the provider's usage limits.
//
// None of this is available over protocol v1. It comes from jcode's own state
// directory and from `jcode usage`, both of which are on this machine because
// the Manager already talks to jcode over a Unix socket.
//
// Everything here is best effort and read-only. A missing file is an absent
// section in the UI, never an error: these are extras beside the transcript,
// and a session must stay usable when jcode changes their format or drops them.
package insights

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Root is jcode's state directory. Overridable for tests.
type Root struct {
	Dir string
	// Home is the user's home directory, from which Claude-side skill
	// directories are derived. Empty means "ask the OS", which is what
	// production wants; a test sets it so discovery cannot reach the real
	// machine and read whatever the developer happens to have installed.
	Home string
}

// DefaultRoot is ~/.jcode, where jcode keeps sessions, todos, and memory.
func DefaultRoot() Root {
	home, err := os.UserHomeDir()
	if err != nil {
		return Root{}
	}
	return Root{Dir: filepath.Join(home, ".jcode"), Home: home}
}

// Todo is one item of the agent's plan for a session.
type Todo struct {
	ID       string `json:"id"`
	Content  string `json:"content"`
	Status   string `json:"status"`
	Priority string `json:"priority"`
	// Group labels a coherent goal. Empty for a flat list.
	Group string `json:"group,omitempty"`
	// Confidence is the agent's own evidence state for the item.
	Confidence string `json:"confidence,omitempty"`
}

// Plan is the agent's stated understanding of what the user wants.
type Plan struct {
	UserIntention string `json:"userIntention,omitempty"`
	Understanding string `json:"understanding,omitempty"`
}

// TodoList is a session's plan and items, plus a count summary the UI would
// otherwise recompute.
type TodoList struct {
	Items     []Todo `json:"items"`
	Plan      *Plan  `json:"plan,omitempty"`
	Completed int    `json:"completed"`
	Total     int    `json:"total"`
	// UpdatedAt is the file's modification time, so the UI can say how current
	// the list is rather than implying it is live.
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

// rawTodo mirrors jcode's on-disk shape, which carries history arrays the panel
// has no use for.
type rawTodo struct {
	ID         string `json:"id"`
	Content    string `json:"content"`
	Status     string `json:"status"`
	Priority   string `json:"priority"`
	Group      string `json:"group"`
	Confidence string `json:"confidence"`
}

type rawPlan struct {
	UserIntention string `json:"user_intention"`
	Understanding string `json:"understands_user_intent"`
}

// Todos reads the todo list jcode persists for a session.
//
// The id is used as a filename, so it is rejected unless it is a plain session
// id: a caller-supplied path segment must never escape the todos directory.
func (r Root) Todos(sessionID string) (*TodoList, error) {
	if r.Dir == "" || !safeID(sessionID) {
		return &TodoList{Items: []Todo{}}, nil
	}
	dir := filepath.Join(r.Dir, "todos")

	out := &TodoList{Items: []Todo{}}

	path := filepath.Join(dir, sessionID+".json")
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		var raw []rawTodo
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil, err
		}
		for _, t := range raw {
			out.Items = append(out.Items, Todo{
				ID: t.ID, Content: t.Content, Status: t.Status,
				Priority: t.Priority, Group: t.Group, Confidence: t.Confidence,
			})
			if t.Status == "completed" {
				out.Completed++
			}
		}
		out.Total = len(out.Items)
		if st, statErr := os.Stat(path); statErr == nil {
			mod := st.ModTime().UTC()
			out.UpdatedAt = &mod
		}
	case errors.Is(err, os.ErrNotExist):
		// A session that never used the todo tool simply has no list.
	default:
		return nil, err
	}

	if data, err := os.ReadFile(filepath.Join(dir, sessionID+"-plan.json")); err == nil {
		var p rawPlan
		if json.Unmarshal(data, &p) == nil && (p.UserIntention != "" || p.Understanding != "") {
			out.Plan = &Plan{UserIntention: p.UserIntention, Understanding: p.Understanding}
		}
	}
	return out, nil
}

// Memory is one stored memory for a project.
type Memory struct {
	ID       string     `json:"id"`
	Category string     `json:"category"`
	Content  string     `json:"content"`
	Tags     []string   `json:"tags,omitempty"`
	Trust    string     `json:"trust,omitempty"`
	Created  *time.Time `json:"createdAt,omitempty"`
	// AccessCount is how often the agent has retrieved this memory, which is the
	// best available signal of which memories actually matter.
	AccessCount int `json:"accessCount"`
}

// MemoryList is a project's memories, newest first.
type MemoryList struct {
	Items []Memory `json:"items"`
	Total int      `json:"total"`
	// ByCategory counts every memory in the store, including any beyond the
	// returned page, so the UI can show a true total.
	ByCategory map[string]int `json:"byCategory"`
}

type rawMemoryFile struct {
	Memories map[string]rawMemory `json:"memories"`
}

type rawMemory struct {
	ID          string   `json:"id"`
	Category    string   `json:"category"`
	Content     string   `json:"content"`
	Tags        []string `json:"tags"`
	Source      string   `json:"source"`
	Trust       string   `json:"trust"`
	CreatedAt   string   `json:"created_at"`
	AccessCount int      `json:"access_count"`
	Active      bool     `json:"active"`
}

// Memories returns the memories jcode has stored for a working directory.
//
// jcode names each project's file by a hash of the directory that is internal to
// it, so the file is located by scanning rather than by recomputing a hash the
// Manager would have to keep in sync. Files are small and there are few of them.
//
// limit caps the returned items; zero means a sensible default. Embeddings are
// dropped: they are most of the file's bytes and mean nothing to a reader.
func (r Root) Memories(workingDir string, limit int) (*MemoryList, error) {
	out := &MemoryList{Items: []Memory{}, ByCategory: map[string]int{}}
	if r.Dir == "" || workingDir == "" {
		return out, nil
	}
	if limit <= 0 {
		limit = 50
	}

	// Global memories are stored separately and apply everywhere; project
	// memories are the ones tied to this session's directory.
	candidates, _ := filepath.Glob(filepath.Join(r.Dir, "memory", "projects", "*.json"))

	// The store jcode itself would open for this directory, when it exists,
	// is the answer: it is named by the directory's hash (rusthash.go).
	exact := filepath.Join(r.Dir, "memory", "projects", rustPathHash(filepath.Clean(workingDir))+".json")
	best := ""
	if _, statErr := os.Stat(exact); statErr == nil {
		best = exact
	} else {
		var err error
		best, err = r.projectFileFor(candidates, workingDir)
		if err != nil || best == "" {
			return out, nil
		}
	}

	data, err := os.ReadFile(best)
	if err != nil {
		return out, nil
	}
	var file rawMemoryFile
	if err := json.Unmarshal(data, &file); err != nil {
		return out, nil
	}
	return memoriesFromRawFile(file, limit), nil
}

// MemoriesWithHints returns memories for a session's actual project.
//
// The memory file's directory hash is only a storage detail. Real user projects
// can be arranged in Manager groups, and older sessions were sometimes started
// from the wrong cwd, so this scans every project store and keeps only entries
// whose source session or content belongs to the requested project. Hints are
// Manager labels such as "IHub" or "Daily Cron - HDFC" that can identify the
// intended project when jcode recorded an unhelpful cwd.
func (r Root) MemoriesWithHints(workingDir string, hints []string, limit int) (*MemoryList, error) {
	if len(hints) == 0 {
		return r.Memories(workingDir, limit)
	}
	out := &MemoryList{Items: []Memory{}, ByCategory: map[string]int{}}
	if r.Dir == "" || workingDir == "" {
		return out, nil
	}
	if limit <= 0 {
		limit = 50
	}
	target, fromHint := memoryProjectKey(workingDir, hints)
	if !fromHint {
		return r.Memories(workingDir, limit)
	}
	if target == "" {
		return out, nil
	}

	candidates, _ := filepath.Glob(filepath.Join(r.Dir, "memory", "projects", "*.json"))
	if len(candidates) == 0 {
		return out, nil
	}
	sessionDirs := r.sessionDirs()

	items := []Memory{}
	for _, candidate := range candidates {
		data, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		var file rawMemoryFile
		if json.Unmarshal(data, &file) != nil {
			continue
		}
		for _, m := range file.Memories {
			if !m.Active || strings.TrimSpace(m.Content) == "" {
				continue
			}
			if !memoryBelongsToProject(m, target, workingDir, sessionDirs[m.Source]) {
				continue
			}
			out.ByCategory[m.Category]++
			mem := Memory{
				ID: m.ID, Category: m.Category, Content: m.Content,
				Tags: m.Tags, Trust: m.Trust, AccessCount: m.AccessCount,
			}
			if t, err := time.Parse(time.RFC3339Nano, m.CreatedAt); err == nil {
				t = t.UTC()
				mem.Created = &t
			}
			items = append(items, mem)
		}
	}

	// Newest first: a memory written today is far more likely to explain what
	// the agent is doing now than one from weeks ago.
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Created == nil || items[j].Created == nil {
			return items[j].Created == nil && items[i].Created != nil
		}
		return items[i].Created.After(*items[j].Created)
	})

	out.Total = len(items)
	if len(items) > limit {
		items = items[:limit]
	}
	out.Items = items
	return out, nil
}

type memoryRule struct {
	key   string
	terms []string
}

var memoryProjectRules = []memoryRule{
	{key: "jcode-manager", terms: []string{
		"jcode-manager", "jcode manager", "127.0.0.1:7777", "127.0.0.1:5173",
		"harness bridge", "force open", "right panel", "queuepanel", "sessionpanel",
		"JcodeSetup", "robot", "list_sessions.status", "streaming_pids", "claimforstart",
		"erragentbusy", "prompt history", "clipboard image paste", "command palette",
	}},
	{key: "idg-integration-hub", terms: []string{
		"idg-integration-hub", "idg integration hub", "ihub", "hdfc", "ripplehire",
		"rh api", " rh ", "bgv", "epfo", "uan", "aadhaar", "aadhar", "workflow orchestrator",
		"ga4zmovxo2", "consumer-details",
		"gateway_instance", "concealment", "green sync", "custom-field", "screening_kit",
		"event tracker", "legalcase", "move_applicant",
	}},
	{key: "console-app", terms: []string{
		"console-app", "console app", "collection-app", "workflow proxy",
	}},
	{key: "equal-work-core/platform", terms: []string{
		"equal-work-core", "equal-work-platform", "equal-work-ui", "@equal-work/ui",
		"work-platform", "work platform", "dev studio", "datatable", "tabbedpage", "tenant", "rls", "postgres",
		"register", "roadmap", "action center", "auth.signupopen", "invite user",
		"admin/users", "useserverpagination", "dashboardlayout", "api access", "isms",
	}},
	{key: "workflow-orchestrator", terms: []string{
		"workflow-orchestrator", "blue_exception", "statemachine", "executionid",
		"orphaned-execution", "lambda lastmodified", "monitoring self-healing",
	}},
	{key: "collection-mrl-bulk-export", terms: []string{
		"collection-mrl-bulk-export", " mrl ", "launchagent", "run_pipeline.sh", "cron",
		"crontab", "com.equal.collection-mrl-bulk-export", "watchdog", "scheduled run",
	}},
}

func memoryProjectKey(workingDir string, hints []string) (string, bool) {
	for _, hint := range hints {
		if key := memoryProjectKeyFromText(hint); key != "" {
			return key, true
		}
	}
	return memoryProjectKeyFromPath(workingDir), false
}

func memoryProjectKeyFromPath(path string) string {
	clean := filepath.Clean(path)
	base := filepath.Base(clean)
	if base == "backend" || base == "web" || base == "mac" || base == "cmd" || base == "internal" {
		base = filepath.Base(filepath.Dir(clean))
	}
	switch base {
	case "jcode-manager":
		return "jcode-manager"
	case "idg-integration-hub":
		return "idg-integration-hub"
	case "console-app":
		return "console-app"
	case "equal-work-core", "equal-work-platform", "equal-work-ui-lib":
		return "equal-work-core/platform"
	case "workflow-orchestrator":
		return "workflow-orchestrator"
	}
	return base
}

func memoryProjectKeyFromText(text string) string {
	text = strings.ToLower(text)
	text = strings.ReplaceAll(text, "-", " ")
	for _, rule := range memoryProjectRules {
		for _, term := range rule.terms {
			term = strings.ReplaceAll(strings.ToLower(term), "-", " ")
			if strings.Contains(text, term) {
				return rule.key
			}
		}
	}
	// Short user-facing group names.
	switch strings.TrimSpace(text) {
	case "jm":
		return "jcode-manager"
	case "console":
		return "console-app"
	}
	return ""
}

func memoryBelongsToProject(m rawMemory, target, workingDir string, sourceDir string) bool {
	if sourceDir != "" && sourceDir != "/" && sourceDir != "." {
		sourceKey := memoryProjectKeyFromPath(sourceDir)
		if sourceKey == target && sourceKey != "jcode-manager" {
			return true
		}
		// A large chunk of older operational work was accidentally started from
		// jcode-manager. Treat that cwd as weak evidence when the Manager group says
		// the session belongs elsewhere, and fall through to content evidence.
		if sourceKey != "jcode-manager" {
			return false
		}
	}
	/**
	 * A memory naming this directory belongs to it, but only when the directory
	 * and the hinted project agree.
	 *
	 * When a Manager group says "Console" while jcode recorded the cwd as
	 * jcode-manager, the path is the unreliable half of that pair: it is the very
	 * pollution the hint exists to correct. Trusting it here admitted
	 * jcode-manager notes ("jcode-manager is located at …") into the Console and
	 * Work-Platform panels, which is what the hint was meant to prevent.
	 * Observed over the real /insights endpoint: 3 and 4 such entries.
	 */
	if memoryProjectKeyFromPath(workingDir) == target &&
		countPathMentions(m.Content, workingDir) > 0 &&
		rivalPathMentions(m.Content, workingDir) == 0 {
		return true
	}
	if key := scoredMemoryProjectKey(m.Content); key != "" {
		return key == target
	}
	return false
}

func scoredMemoryProjectKey(text string) string {
	text = " " + strings.ToLower(text) + " "
	if rhidPattern.MatchString(text) {
		return "idg-integration-hub"
	}
	scores := map[string]int{}
	for _, rule := range memoryProjectRules {
		for _, term := range rule.terms {
			term = strings.ToLower(term)
			if strings.Contains(text, term) {
				scores[rule.key]++
			}
		}
	}
	best, bestScore, ties := "", 0, 0
	for key, score := range scores {
		if score > bestScore {
			best, bestScore, ties = key, score, 1
		} else if score == bestScore {
			ties++
		}
	}
	if bestScore == 0 || ties > 1 {
		return ""
	}
	return best
}

var rhidPattern = regexp.MustCompile(`\brh\d{2,}\b`)

func memoriesFromRawFile(file rawMemoryFile, limit int) *MemoryList {
	out := &MemoryList{Items: []Memory{}, ByCategory: map[string]int{}}
	items := make([]Memory, 0, len(file.Memories))
	for _, m := range file.Memories {
		if !m.Active || strings.TrimSpace(m.Content) == "" {
			continue
		}
		out.ByCategory[m.Category]++
		mem := Memory{
			ID: m.ID, Category: m.Category, Content: m.Content,
			Tags: m.Tags, Trust: m.Trust, AccessCount: m.AccessCount,
		}
		if t, err := time.Parse(time.RFC3339Nano, m.CreatedAt); err == nil {
			t = t.UTC()
			mem.Created = &t
		}
		items = append(items, mem)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Created == nil || items[j].Created == nil {
			return items[j].Created == nil && items[i].Created != nil
		}
		return items[i].Created.After(*items[j].Created)
	})
	out.Total = len(items)
	if len(items) > limit {
		items = items[:limit]
	}
	out.Items = items
	return out
}

// projectFileFor picks the memory file that belongs to a working directory.
//
// jcode names the file by an internal hash of the directory, so it cannot be
// recomputed here. Two sources are tried, strongest first:
//
//  1. jcode's own memory event log, which records the session a memory was
//     written for. Session ids resolve to working directories through the
//     session metadata, so a memory id observed for a session in this directory
//     identifies that session's file exactly. This is jcode's own bookkeeping
//     rather than a guess.
//  2. The older content heuristic: a memory that literally mentions the path.
//
// Both can be silent, and silence is the right answer: showing another
// project's memories is worse than showing none.
func (r Root) projectFileFor(candidates []string, workingDir string) (string, error) {
	if len(candidates) == 0 {
		return "", nil
	}
	owned, claimed := r.fileFromEventLog(candidates, workingDir)
	if owned != "" {
		return owned, nil
	}
	// A file the log already attributes to a different directory is that
	// directory's store, whatever its text happens to mention.
	var free []string
	for _, c := range candidates {
		if !claimed[c] {
			free = append(free, c)
		}
	}
	return bestProjectFile(free, workingDir)
}

// sessionDirs maps every session jcode knows about to its working directory.
// The metadata database is jcode's, so it is opened read-only and any failure
// degrades to "unknown" rather than to an error.
func (r Root) sessionDirs() map[string]string {
	out := map[string]string{}
	path := filepath.Join(r.Dir, "session-metadata-v1.sqlite3")
	if _, err := os.Stat(path); err != nil {
		return out
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(2000)")
	if err != nil {
		return out
	}
	defer db.Close()
	rows, err := db.Query(
		`SELECT session_id, working_dir FROM recent_sessions WHERE working_dir IS NOT NULL AND working_dir != ''`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, dir string
		if rows.Scan(&id, &dir) == nil && id != "" && dir != "" {
			out[id] = dir
		}
	}
	return out
}

// memoryEvent is the subset of a jcode memory log line that identifies which
// session a set of memory ids belongs to.
type memoryEvent struct {
	SessionID string `json:"session_id"`
	Detail    struct {
		TargetSession string   `json:"target_session"`
		MemoryIDs     []string `json:"memory_ids"`
	} `json:"detail"`
}

// fileFromEventLog names the memory file that belongs to a working directory.
//
// Each file is assigned to exactly one directory: the one whose sessions wrote
// most of its memories. A single file is one project's store, so a directory
// that merely touched it a few times, which happens because a session's
// recorded working directory can drift, must not claim it. Ownership is decided
// globally rather than per query so that two directories cannot both win the
// same file, which is precisely the leak being fixed.
// It also returns every file the log attributes to some directory, so the
// caller can keep its fallback away from another project's store.
func (r Root) fileFromEventLog(candidates []string, workingDir string) (string, map[string]bool) {
	claimed := map[string]bool{}
	dirs := r.sessionDirs()
	if len(dirs) == 0 {
		return "", claimed
	}

	logs, _ := filepath.Glob(filepath.Join(r.Dir, "logs", "memory-events-*.jsonl"))
	if len(logs) == 0 {
		return "", claimed
	}

	// memory id -> directory that wrote it.
	owner := map[string]string{}
	for _, path := range logs {
		collectMemoryOwners(path, dirs, owner)
	}
	if len(owner) == 0 {
		return "", claimed
	}

	// A directory can own more than one file, because jcode rehashes when a
	// path changes. The one it wrote most is its current store.
	best, bestVotes := "", 0
	for _, c := range candidates {
		data, err := os.ReadFile(c)
		if err != nil {
			continue
		}
		var file rawMemoryFile
		if json.Unmarshal(data, &file) != nil {
			continue
		}
		votes := map[string]int{}
		for id := range file.Memories {
			if dir := owner[id]; dir != "" {
				votes[dir]++
			}
		}
		winner, top := "", 0
		for dir, n := range votes {
			// Map iteration is random, so ties are broken by name to keep the
			// assignment stable across requests.
			if n > top || (n == top && dir < winner) {
				winner, top = dir, n
			}
		}
		if winner == "" {
			continue
		}
		claimed[c] = true
		if winner == workingDir && top > bestVotes {
			best, bestVotes = c, top
		}
	}
	delete(claimed, best)
	return best, claimed
}

// collectMemoryOwners records, for each memory id in one log file, the working
// directory of the session that wrote it. A malformed line is skipped: these
// logs are diagnostics and their format is not a contract.
func collectMemoryOwners(path string, dirs map[string]string, out map[string]string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	// Log lines embed transcript previews, so the default 64KB limit is too
	// small to read a whole line.
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		var ev memoryEvent
		if json.Unmarshal(scanner.Bytes(), &ev) != nil {
			continue
		}
		if len(ev.Detail.MemoryIDs) == 0 {
			continue
		}
		session := ev.Detail.TargetSession
		if session == "" {
			session = ev.SessionID
		}
		dir := dirs[session]
		if dir == "" {
			continue
		}
		for _, id := range ev.Detail.MemoryIDs {
			out[id] = dir
		}
	}
}

// bestProjectFile is the fallback association, used when jcode's event log has
// nothing to say about this directory yet. It maps a memory file to the project
// it belongs to by content. jcode
// does not record the directory inside the file, so the association is made by
// remembering which file each working directory resolved to. Until a session in
// that directory has been seen, the newest file is not assumed to be the right
// one: a wrong guess would show another project's memories, which is worse than
// showing none.
func bestProjectFile(candidates []string, workingDir string) (string, error) {
	if len(candidates) == 0 {
		return "", nil
	}
	// jcode hashes the canonical directory path. The hash function is internal,
	// so instead of reimplementing it the file is matched by content: a memory
	// mentioning this project's path is decisive, and nothing else is guessed.
	base := filepath.Base(strings.TrimRight(workingDir, "/"))
	if base == "" || base == "/" {
		return "", nil
	}
	type scored struct {
		path string
		hits int
	}
	var found []scored
	for _, c := range candidates {
		data, err := os.ReadFile(c)
		if err != nil {
			continue
		}
		hits := countPathMentions(string(data), workingDir)
		if hits == 0 {
			continue
		}
		// A file that names some other project at least as often is not
		// evidence about this one: it is a memory that happens to mention two
		// directories. Claiming it would show one project another's memories.
		if rivalPathMentions(string(data), workingDir) >= hits {
			continue
		}
		found = append(found, scored{path: c, hits: hits})
	}
	if len(found) == 0 {
		return "", nil
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].hits > found[j].hits })
	return found[0].path, nil
}

// countPathMentions counts references to a directory, but not to directories
// nested inside it. Without this a parent such as /Users/bhargava matches every
// child project's path and inherits the first child's memories.
func countPathMentions(data, dir string) int {
	dir = strings.TrimRight(dir, "/")
	if dir == "" {
		return 0
	}
	n := 0
	for i := 0; ; {
		j := strings.Index(data[i:], dir)
		if j < 0 {
			return n
		}
		end := i + j + len(dir)
		// A following path separator means the text names something under this
		// directory rather than the directory itself.
		if end >= len(data) || data[end] != '/' {
			n++
		}
		i = end
	}
}

// rivalPathMentions counts references to sibling directories of dir: paths that
// share its parent but are not dir itself. It answers "does this file talk
// about somebody else's project too?".
func rivalPathMentions(data, dir string) int {
	dir = strings.TrimRight(dir, "/")
	parent := filepath.Dir(dir)
	if parent == "" || parent == "." || parent == "/" {
		return 0
	}
	prefix := parent + "/"
	best := 0
	seen := map[string]int{}
	for i := 0; ; {
		j := strings.Index(data[i:], prefix)
		if j < 0 {
			break
		}
		start := i + j + len(prefix)
		end := start
		for end < len(data) && data[end] != '/' && data[end] != '"' &&
			data[end] != ' ' && data[end] != '\\' && data[end] != '`' {
			end++
		}
		if sibling := prefix + data[start:end]; sibling != dir && end > start {
			seen[sibling]++
			if seen[sibling] > best {
				best = seen[sibling]
			}
		}
		i = start
	}
	return best
}

// safeID rejects anything that could escape a directory when used as a file
// name. Session ids are opaque tokens, so this is a whitelist rather than an
// attempt to sanitize a path.
func safeID(id string) bool {
	if id == "" || len(id) > 200 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '_' || r == '-':
		default:
			return false
		}
	}
	return true
}
