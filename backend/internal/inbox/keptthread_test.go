package inbox

import (
	"testing"
	"time"
)

// A kept copy of a thread is good for 10 minutes while nothing new arrived. Not when a draft is on the thread: Gmail
// gives a draft a new id each time it changes, which is not a new latest message, so the old copy used to look fine.
func TestKeptThreadIsNotUsedWhileADraftIsOnIt(t *testing.T) {
	now := time.Now()
	plain := gmailFullCached{msgs: []GmailFullMessage{{ID: "m1"}}, latest: "m1", at: now.Add(-time.Minute)}
	withDraft := gmailFullCached{msgs: []GmailFullMessage{{ID: "m1"}, {ID: "d1", Draft: true}}, latest: "m1", at: now.Add(-time.Minute)}

	if !keptThreadUsable(plain, "m1", false, now) {
		t.Error("a thread with no draft and nothing new may be shown from the kept copy")
	}
	if keptThreadUsable(withDraft, "m1", true, now) {
		t.Error("a draft that was rewritten has a new id: the kept copy must not be shown")
	}
	if keptThreadUsable(withDraft, "m1", false, now) {
		t.Error("the copy has a draft that is gone now: read again")
	}
	if keptThreadUsable(plain, "m1", true, now) {
		t.Error("a draft appeared since the copy was read: read again")
	}
	if keptThreadUsable(plain, "m2", false, now) {
		t.Error("a new latest message: read again")
	}
	if keptThreadUsable(gmailFullCached{msgs: plain.msgs, latest: "m1", at: now.Add(-11 * time.Minute)}, "m1", false, now) {
		t.Error("older than 10 minutes: read again")
	}
	if keptThreadUsable(plain, "", false, now) {
		t.Error("no known latest message: nothing to compare, read again")
	}
}
