package inbox

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Opening a label again reads only the threads that changed (Gmail's
// history id); its count comes from the label itself.
func TestGmailFolderBrowseCachesUnchangedThreads(t *testing.T) {
	old := gmailWaitFile
	gmailWaitFile = t.TempDir() + "/wait.json"
	t.Cleanup(func() { gmailWaitFile = old })
	var threadReads atomic.Int32
	history := map[string]string{"t1": "100", "t2": "200"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/threads"):
			_, _ = w.Write([]byte(`{"threads":[{"id":"t1","historyId":"` + history["t1"] + `"},{"id":"t2","historyId":"` + history["t2"] + `"}]}`))
		case strings.Contains(r.URL.Path, "/threads/"):
			threadReads.Add(1)
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			_, _ = w.Write([]byte(`{"messages":[{"id":"m-` + id + `","threadId":"` + id + `","snippet":"hi","internalDate":"1700000000000","labelIds":["UNREAD"],"payload":{"headers":[{"name":"Subject","value":"S ` + id + `"},{"name":"From","value":"A <a@x.in>"}]}}]}`))
		case strings.Contains(r.URL.Path, "/labels/"):
			_, _ = w.Write([]byte(`{"id":"Label_7","threadsTotal":40,"threadsUnread":3}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	setGmailAPIOverride(srv.URL)
	t.Cleanup(func() { setGmailAPIOverride("") })
	sec := NewMemorySecrets()
	_ = SaveTokens(sec, "gmail~browse", Tokens{AccessToken: "a", RefreshToken: "r", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	s := &Service{Secrets: sec, syncing: map[string]bool{}}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s.Store = st
	ctx := context.Background()

	page, err := s.gmailMailbox(ctx, "gmail~browse", "Label_7", "")
	if err != nil || len(page.Items) != 2 || threadReads.Load() != 2 {
		t.Fatalf("first open: %v, %d items, %d reads", err, len(page.Items), threadReads.Load())
	}
	// Nothing changed: no thread is read again.
	page, _ = s.gmailMailbox(ctx, "gmail~browse", "Label_7", "")
	if len(page.Items) != 2 || threadReads.Load() != 2 || page.Items[0].Title != "S t1" {
		t.Fatalf("second open re-read threads: %d reads", threadReads.Load())
	}
	// One thread got a new message: only it is read.
	history["t2"] = "201"
	_, _ = s.gmailMailbox(ctx, "gmail~browse", "Label_7", "")
	if threadReads.Load() != 3 {
		t.Fatalf("changed thread: %d reads, want 3", threadReads.Load())
	}

	counts, err := s.FolderCounts(ctx, "gmail~browse", []string{"Label_7"})
	if err != nil || counts["Label_7"].Total != 40 || counts["Label_7"].Unread != 3 {
		t.Fatalf("counts %+v %v", counts, err)
	}
}
