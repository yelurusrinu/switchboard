package insights

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Telling a real session from an artefact.
//
// jcode creates a session on the first attach_session of every connection. The
// Manager no longer causes that (see internal/sessions/pool.go), but 1,179 such
// sessions were already on disk here, and other jcode tooling still makes them.
// They are indistinguishable from real work in the session list: same status,
// same directory, no title.
//
// Size was the original filter, and it does not work. Measured on this machine:
// the smallest genuine session is 1,358 bytes and the largest artefact is 4,577,
// because an artefact still carries one system-reminder message whose size
// depends on how much context jcode injected that day. The ranges overlap
// completely, so any threshold either hides real sessions or shows artefacts.
//
// The shape does separate them. An artefact holds exactly one message, a
// system-role reminder, and nothing else: no user prompt, no assistant reply.
// That is a fact about the file, not a guess about its size.

// startedWork reports whether a transcript contains a real exchange.
//
// Only the head of the file is read. A genuine session's first user or assistant
// message appears within the first few kilobytes, and reading a 24 MB transcript
// to answer "was this ever used" would cost more than the answer is worth.
const transcriptHeadBytes = 8192

// Artefact markers. jcode writes compact JSON, so these appear verbatim; a
// version that pretty-printed its files would simply make every session look
// real, which fails safe.
var (
	assistantTurn = []byte(`"role":"assistant"`)
	systemDisplay = []byte(`"display_role":"system"`)
	userRole      = []byte(`"role":"user"`)
)

// SessionUse is what a session's file says about whether it was ever used.
type SessionUse struct {
	// Started is true when the transcript holds a real user or assistant turn.
	Started bool
	// Known is false when the file could not be read, in which case the caller
	// must not hide the session: an unreadable file is not evidence of an
	// artefact.
	Known bool
}

// useCache remembers each verdict, keyed by path and modification time.
//
// A session list asks about every session, and this machine has 1,358 files:
// reading all of their heads takes about 90ms, which is too slow to repeat per
// request and trivial to do once. The modification time is part of the key, so a
// session that gains its first real turn is reclassified rather than stuck.
type useCache struct {
	mu      sync.Mutex
	entries map[string]cachedUse
}

type cachedUse struct {
	modified time.Time
	size     int64
	use      SessionUse
}

var sessionUses = &useCache{entries: map[string]cachedUse{}}

// SessionStarted reports whether a session's transcript holds a real exchange,
// as opposed to being an artefact of a connection that only ever attached.
func (r Root) SessionStarted(sessionID string) SessionUse {
	if r.Dir == "" || !safeID(sessionID) {
		return SessionUse{}
	}
	path := filepath.Join(r.Dir, "sessions", sessionID+".json")

	stat, err := os.Stat(path)
	if err != nil {
		return SessionUse{}
	}

	sessionUses.mu.Lock()
	if entry, ok := sessionUses.entries[path]; ok &&
		entry.modified.Equal(stat.ModTime()) && entry.size == stat.Size() {
		sessionUses.mu.Unlock()
		return entry.use
	}
	sessionUses.mu.Unlock()

	use := readSessionUse(path)

	sessionUses.mu.Lock()
	sessionUses.entries[path] = cachedUse{modified: stat.ModTime(), size: stat.Size(), use: use}
	sessionUses.mu.Unlock()
	return use
}

func readSessionUse(path string) SessionUse {
	file, err := os.Open(path)
	if err != nil {
		return SessionUse{}
	}
	defer file.Close()

	head := make([]byte, transcriptHeadBytes)
	n, err := io.ReadFull(file, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return SessionUse{}
	}
	head = head[:n]

	// An assistant reply is unambiguous: the agent ran.
	if bytes.Contains(head, assistantTurn) {
		return SessionUse{Started: true, Known: true}
	}

	// A user message counts only if it is a real prompt. The reminder jcode
	// injects at startup also has role "user", and is marked display_role
	// "system", which is exactly what an artefact contains and nothing more.
	if bytes.Contains(head, userRole) && !onlySystemMessages(head) {
		return SessionUse{Started: true, Known: true}
	}

	// The head may have cut the file short. Only conclude "never used" when the
	// whole file was read, so a long transcript is never hidden by a truncated
	// look at its opening bytes.
	if n < transcriptHeadBytes {
		return SessionUse{Started: false, Known: true}
	}
	return SessionUse{Started: true, Known: true}
}

// onlySystemMessages reports whether every user-role message in the head is a
// system reminder rather than something a person typed.
func onlySystemMessages(head []byte) bool {
	users := bytes.Count(head, userRole)
	systems := bytes.Count(head, systemDisplay)
	return users > 0 && systems >= users
}
