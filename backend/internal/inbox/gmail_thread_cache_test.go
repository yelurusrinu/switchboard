package inbox

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// The reader keeps a thread for 10 minutes when nothing new arrived. A draft is not "something new", so a
// draft discarded or restored in Gmail left the reader showing the old state while the list (which follows
// the sync) showed the new one. The kept copy must be read again when it disagrees with the list's draft
// flag, and after a draft is saved, discarded or sent from here.
func TestReaderDoesNotKeepAStaleDraft(t *testing.T) {
	var reads atomic.Int32
	var draftThere atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/threads/T1":
			reads.Add(1)
			msgs := []gmailMessage{hdrMsg("m1", "T1", []string{"INBOX"}, map[string]string{"From": "Mamta <m@hdfc.bank.in>", "To": "me@equal.in", "Subject": "Kit"})}
			if draftThere.Load() {
				msgs = append(msgs, hdrMsg("d1", "T1", []string{"DRAFT"}, map[string]string{"To": "m@hdfc.bank.in", "Subject": "Re: Kit"}))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": msgs})
		case r.URL.Path == "/drafts" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"drafts":[{"id":"r1","message":{"id":"d1","threadId":"T1"}}]}`))
		case r.URL.Path == "/drafts/r1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "r1", "message": hdrMsg("d1", "T1", []string{"DRAFT"}, map[string]string{"To": "m@hdfc.bank.in", "Subject": "Re: Kit"})})
		case r.URL.Path == "/drafts/r1" && r.Method == http.MethodDelete:
			draftThere.Store(false)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	_ = db.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@equal.in"})
	sync := func(hasDraft bool) {
		_, _, _ = db.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-T1", Title: "Kit", ExternalID: "m1", SourceTime: time.Now(), HasDraft: hasDraft}}, false)
	}
	sec := NewMemorySecrets()
	_ = SaveTokens(sec, "gmail", Tokens{AccessToken: "tok", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	s := &Service{Store: db, Secrets: sec, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	setGmailAPIOverride(srv.URL)
	t.Cleanup(func() { setGmailAPIOverride(""); forgetThread("gmail", "T1") })
	forgetThread("gmail", "T1")
	drafts := func() bool {
		msgs, err := s.GmailThread(ctx, "gmail-thread-T1")
		if err != nil {
			t.Fatal(err)
		}
		return hasDraftIn(msgs)
	}

	// A draft is there, and the list says so.
	draftThere.Store(true)
	sync(true)
	if !drafts() {
		t.Fatal("the draft is not shown")
	}
	// A thread with a draft on it is read again each time (see keptThreadUsable): Gmail gives a draft a new id whenever
	// it changes, which the kept copy cannot tell, so it was shown stale for up to 10 minutes.
	before := reads.Load()
	if !drafts() || reads.Load() == before {
		t.Fatalf("a thread with a draft was served from the kept copy: %d reads", reads.Load()-before)
	}
	// The draft is deleted in Gmail and the next sync notices (the list flag clears). The reader must follow.
	draftThere.Store(false)
	sync(false)
	if drafts() {
		t.Fatal("the reader still shows a draft Gmail no longer has (kept copy not refreshed)")
	}
	// Restored in Gmail (a new draft appears) and the sync sees it: shown again, with no 10 minute wait.
	draftThere.Store(true)
	sync(true)
	if !drafts() {
		t.Fatal("a draft restored in Gmail is not shown")
	}
	// Discarding from here drops the kept copy at once, before any sync.
	if err := s.DiscardGmailDraft(ctx, "gmail-thread-T1", "d1"); err != nil {
		t.Fatal(err)
	}
	if drafts() {
		t.Fatal("a draft discarded from here is still shown")
	}
	// Give the background sync a moment so it does not outlive the test.
	time.Sleep(50 * time.Millisecond)
}
