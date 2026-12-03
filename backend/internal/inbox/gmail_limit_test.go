package inbox

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Gmail's 429 stops calls for that account until its retry time; nothing
// is sent meanwhile; the error says until when.
func TestGmailRateLimitHolds(t *testing.T) {
	old := gmailWaitFile
	gmailWaitFile = t.TempDir() + "/wait.json"
	t.Cleanup(func() { gmailWaitFile = old })
	var calls atomic.Int32
	until := time.Now().Add(10 * time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"code":429,"message":"User-rate limit exceeded.  Retry after ` + until + `"}}`))
	}))
	defer srv.Close()
	g := &Gmail{Base: srv.URL, Conn: "gmail~limit", Token: func(context.Context) (string, error) { return "t", nil }}
	_, err := g.Thread(context.Background(), "abc")
	var wait ErrGmailWait
	if !errors.As(err, &wait) || wait.Until.Format("2006-01-02T15:04") != until[:16] {
		t.Fatalf("err %v", err)
	}
	if !strings.Contains(err.Error(), "wait until") {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := g.Thread(context.Background(), "abc"); !errors.As(err, &wait) {
			t.Fatalf("held call: %v", err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("Gmail was called %d times while asked to wait", calls.Load())
	}
	// Another account is not held.
	if !GmailWaitUntil("gmail~other|" + srv.URL).IsZero() {
		t.Fatal("other account held")
	}
}

// Sync reads a thread only when Gmail's history id for it moved.
func TestGmailSyncSkipsUnchangedThreads(t *testing.T) {
	var reads atomic.Int32
	history := "100"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/threads":
			_, _ = w.Write([]byte(`{"threads":[{"id":"t1","historyId":"` + history + `"}]}`))
		case r.URL.Path == "/threads/t1":
			reads.Add(1)
			_, _ = w.Write([]byte(`{"messages":[{"id":"m1","threadId":"t1","labelIds":["INBOX"],"snippet":"hi","internalDate":"1759500000000","payload":{"mimeType":"text/plain","headers":[{"name":"From","value":"Asha <a@x.in>"},{"name":"Subject","value":"Quote"}],"body":{"data":"aGVsbG8gdGhlcmU"}}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	g := &Gmail{Base: srv.URL, Conn: "gmail~sync", Token: func(context.Context) (string, error) { return "t", nil }}
	for i := 0; i < 3; i++ {
		items, _, err := g.Fetch(context.Background())
		if err != nil || len(items) != 1 || items[0].Title != "Quote" {
			t.Fatalf("fetch %d: %v %+v", i, err, items)
		}
	}
	if reads.Load() != 1 {
		t.Fatalf("thread read %d times for 3 syncs with no change", reads.Load())
	}
	history = "101"
	if _, _, err := g.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if reads.Load() != 2 {
		t.Fatalf("changed thread not read again: %d", reads.Load())
	}
}

// Refused again soon after a wait: back off longer than Gmail says.
func TestGmailBacksOffLongerOnRepeat(t *testing.T) {
	old := gmailWaitFile
	gmailWaitFile = t.TempDir() + "/wait.json"
	t.Cleanup(func() { gmailWaitFile = old })
	key := "gmail~strikes|test"
	res := func() *http.Response {
		r := httptest.NewRecorder()
		r.WriteHeader(429)
		_, _ = r.WriteString(`{"error":{"message":"User-rate limit exceeded.  Retry after ` + time.Now().Add(5*time.Minute).UTC().Format("2006-01-02T15:04:05.000Z") + `"}}`)
		return r.Result()
	}
	_ = gmailLimited(key, res())
	first := GmailWaitUntil(key)
	if d := time.Until(first); d > 6*time.Minute {
		t.Fatalf("first wait %v, want Gmail's 5 min", d)
	}
	gmailWaits.Delete(key)
	_ = gmailLimited(key, res())
	if d := time.Until(GmailWaitUntil(key)); d < 29*time.Minute {
		t.Fatalf("second wait %v, want ~30 min", d)
	}
}
