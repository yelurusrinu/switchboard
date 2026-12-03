package insights

import (
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// When the agent last actually said something.
//
// jcode's `updated_at_ms` is not that. It moves on *any* write, and attaching to
// a session is a write, so the Manager's own footprint is indistinguishable from
// the agent working. Within one process that is handled by remembering our
// attaches, but the memory dies with the process: after a restart, the first
// open of a long-finished session found a fresh timestamp it had no reason to
// distrust and reported it RUNNING for ninety seconds.
//
// The transcript settles it. Every message carries its own timestamp, and those
// are written only when a turn happens, so the last one is the last time the
// agent did anything. Attaching adds no message and moves nothing here.

// messageTimestamp matches the per-message `"timestamp":"..."` fields jcode
// writes, which are RFC 3339 in UTC.
//
// Deliberately not a full JSON parse: these files reach tens of megabytes, and
// unmarshalling one to read a single field would cost more than the answer is
// worth. The tail is scanned backwards for the last match instead.
var messageTimestamp = regexp.MustCompile(`"timestamp":"([0-9T:.+\-]+Z?)"`)

// lastTurnTailBytes is how much of the end of a transcript to read.
//
// A single message with a large tool result can be hundreds of kilobytes, so
// this has to be generous enough to contain at least one whole message. 256 KB
// covers every session measured on this machine; when it does not, the answer is
// "unknown" and the caller keeps its existing behaviour.
const lastTurnTailBytes = 256 * 1024

type cachedTurn struct {
	modified time.Time
	size     int64
	at       time.Time
}

var lastTurns = struct {
	mu      sync.Mutex
	entries map[string]cachedTurn
}{entries: map[string]cachedTurn{}}

// LastTurnAt returns when the transcript last recorded a message, and whether
// that could be determined.
//
// A false second return means "no answer", not "never": an unreadable or
// unparseable file must leave the caller's existing judgement alone rather than
// being treated as evidence the session is idle.
func (r Root) LastTurnAt(sessionID string) (time.Time, bool) {
	if r.Dir == "" || !safeID(sessionID) {
		return time.Time{}, false
	}
	path := filepath.Join(r.Dir, "sessions", sessionID+".json")

	stat, err := os.Stat(path)
	if err != nil {
		return time.Time{}, false
	}

	lastTurns.mu.Lock()
	if entry, ok := lastTurns.entries[path]; ok &&
		entry.modified.Equal(stat.ModTime()) && entry.size == stat.Size() {
		lastTurns.mu.Unlock()
		return entry.at, !entry.at.IsZero()
	}
	lastTurns.mu.Unlock()

	at := readLastTurn(path, stat.Size())

	lastTurns.mu.Lock()
	lastTurns.entries[path] = cachedTurn{modified: stat.ModTime(), size: stat.Size(), at: at}
	lastTurns.mu.Unlock()
	return at, !at.IsZero()
}

func readLastTurn(path string, size int64) time.Time {
	file, err := os.Open(path)
	if err != nil {
		return time.Time{}
	}
	defer file.Close()

	offset := int64(0)
	length := size
	if size > lastTurnTailBytes {
		offset = size - lastTurnTailBytes
		length = lastTurnTailBytes
	}

	tail := make([]byte, length)
	if _, err := file.ReadAt(tail, offset); err != nil {
		return time.Time{}
	}

	matches := messageTimestamp.FindAllSubmatch(tail, -1)
	if len(matches) == 0 {
		return time.Time{}
	}
	// The newest timestamp, not the last one in the file.
	//
	// Measured rather than assumed: in an 11 MB transcript here the final
	// `"timestamp"` in byte order was 19:30:34 while the newest message was
	// 23:45:11, because a message's nested content carries timestamps of its
	// own and they do not run in order. Taking the last match reported a live
	// session as four hours idle.
	newest := time.Time{}
	for _, match := range matches {
		parsed, err := time.Parse(time.RFC3339, string(match[1]))
		if err != nil {
			continue
		}
		if parsed.After(newest) {
			newest = parsed
		}
	}
	return newest.UTC()
}
