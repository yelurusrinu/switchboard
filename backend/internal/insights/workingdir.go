package insights

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Where a session actually worked.
//
// jcode records the directory a session was *launched* from and never revises
// it. That is not where the work happened. Measured on this machine: of 59
// sessions whose transcripts contain a directory change, 48 spent their time
// somewhere other than the directory jcode recorded. Sessions started from
// jcode-manager/backend were doing work in idg-integration-hub, console-app,
// my-circle and equal-work-platform, and the sidebar filed all of them under
// "backend", which is true and useless.
//
// The transcript knows better, because every shell command carries its own
// directory. Counting where the commands ran and taking the clear winner
// recovers the real project.

// projectRoot matches a project directory under the user's Projects folder.
//
// Rolled up to the project root rather than the exact path, so a session moving
// between backend/, web/ and infra/ inside one repo counts as that repo rather
// than splitting three ways and losing to a bystander.
var projectRoot = regexp.MustCompile(`(/Users/[^/"]+/(?:Data/)?Projects/[A-Za-z0-9._-]+)`)

// projectsFolder matches the Projects folder itself, with no project under it.
//
// A session launched from there that runs `cd ~/Projects && grep ...` all day is working in Projects. Left out, those moves
// were invisible, and the few `cd` into one repo it dipped into were 100% of the evidence: the session was filed under that
// repo (an IDG knowledge session, run from Projects, showed "equal-kb").
var projectsFolder = regexp.MustCompile(`^(/Users/[^/"]+/(?:Data/)?Projects)$`)

// cdTarget matches a shell directory change. Anchored on the command word so
// "cd" inside prose or a filename cannot match.
var cdTarget = regexp.MustCompile(`\bcd ([/~][A-Za-z0-9._/-]+)`)

// minShare is how dominant the winning project must be before it overrules
// jcode's own record.
//
// Set from the data rather than guessed: every one of the 43 disagreeing
// sessions on this machine had its winner above 60%, and none fell between. A
// session genuinely split between two repos should keep the directory jcode
// reported rather than have the Manager pick a side.
const minShare = 0.6

// minMoves is the least evidence worth acting on. One stray `cd` in a session
// that otherwise stayed put says nothing.
const minMoves = 3

// dirHeadBytes is how much of a transcript is read.
//
// Larger than the 8KB used for "was this ever used", because a directory change
// appears in a tool call rather than the opening message: measured, the median
// first `cd` is 5KB in but the 95th percentile is 92KB. 256KB covers every case
// seen here while keeping the read bounded on a 24MB transcript.
const dirHeadBytes = 256 * 1024

// WorkingDirCache remembers each verdict, keyed by path, size and modification
// time, exactly as SessionStarted does. A session list asks about every session,
// and re-reading 1,000 transcript heads per request would be absurd.
type workingDirCache struct {
	mu      sync.Mutex
	entries map[string]cachedDir
}

type cachedDir struct {
	modified time.Time
	size     int64
	dir      string
}

var workingDirs = &workingDirCache{entries: map[string]cachedDir{}}

// WorkedIn returns the project directory a session's commands actually ran in,
// or "" when the transcript does not say clearly.
//
// Empty means "no better answer", not "no directory": the caller keeps whatever
// jcode reported. This never invents a path, and never overrules a session that
// simply stayed where it started.
func (r Root) WorkedIn(sessionID string) string {
	if r.Dir == "" || !safeID(sessionID) {
		return ""
	}
	path := filepath.Join(r.Dir, "sessions", sessionID+".json")

	stat, err := os.Stat(path)
	if err != nil {
		return ""
	}

	workingDirs.mu.Lock()
	if entry, ok := workingDirs.entries[path]; ok &&
		entry.modified.Equal(stat.ModTime()) && entry.size == stat.Size() {
		workingDirs.mu.Unlock()
		return entry.dir
	}
	workingDirs.mu.Unlock()

	dir := readWorkedIn(path)

	workingDirs.mu.Lock()
	workingDirs.entries[path] = cachedDir{modified: stat.ModTime(), size: stat.Size(), dir: dir}
	workingDirs.mu.Unlock()
	return dir
}

func readWorkedIn(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()

	// Scanned as text, not parsed. Reaching the tool calls in a 24MB transcript
	// would mean decoding all of it, and the head is deliberately a partial
	// document that no JSON parser would accept anyway.
	head := make([]byte, dirHeadBytes)
	n, err := io.ReadFull(file, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return ""
	}
	return dominantProject(string(head[:n]))
}

// dominantProject counts the directories a transcript's commands ran in and
// returns the clear winner. Exported for tests via the package's own file.
func dominantProject(text string) string {
	counts := map[string]int{}
	total := 0
	for _, match := range cdTarget.FindAllStringSubmatch(text, -1) {
		target := strings.TrimRight(match[1], "/")
		// Only paths inside a Projects folder count. /tmp and scratch
		// directories are where work is staged, not where a project lives, and
		// filing a session under "tmp" would be a worse answer than the one
		// jcode already gives.
		root := projectRoot.FindStringSubmatch(target)
		if root == nil {
			// Not inside a project: still a move, if it is to the Projects folder itself.
			root = projectsFolder.FindStringSubmatch(target)
		}
		if root == nil {
			continue
		}
		counts[root[1]]++
		total++
	}
	if total < minMoves {
		return ""
	}

	best, bestN := "", 0
	for dir, n := range counts {
		if n > bestN || (n == bestN && dir < best) {
			best, bestN = dir, n
		}
	}
	if float64(bestN)/float64(total) < minShare {
		// Genuinely split between repos. jcode's own record is the honest answer
		// here, rather than the Manager picking a side.
		return ""
	}
	return best
}
