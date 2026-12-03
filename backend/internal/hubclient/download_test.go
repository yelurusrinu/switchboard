package hubclient

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
)

// The update package is read through Download. A body that arrives slowly (a slow line, a busy hub) must not be cut off at
// the ordinary call's timeout, which is what showed as "context deadline exceeded (Client.Timeout ... while reading body)".
func TestDownloadOutlastsAnOrdinaryCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "10")
		_, _ = w.Write([]byte("hello"))
		w.(http.Flusher).Flush()
		time.Sleep(400 * time.Millisecond)
		_, _ = w.Write([]byte("world"))
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	oldCall, oldDownload := callTimeout, downloadTimeout
	callTimeout, downloadTimeout = 150*time.Millisecond, 5*time.Second
	defer func() { callTimeout, downloadTimeout = oldCall, oldDownload }()

	sec := inbox.NewMemorySecrets()
	_ = sec.Set(keyDomain, host)
	_ = sec.Set(keyToken, "tok")
	c := &Client{Secrets: sec, Scheme: "http", Version: "t"}

	read := func(get func(context.Context, string) (*http.Response, error)) (string, error) {
		res, err := get(context.Background(), "/x")
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		return string(b), err
	}
	// An ordinary call: cut off part way, as it was for the update.
	if _, err := read(c.Get); err == nil {
		t.Fatal("an ordinary call should have timed out on a slow body")
	}
	// The download waits for all of it.
	got, err := read(c.Download)
	if err != nil || got != "helloworld" {
		t.Fatalf("the download should arrive whole, got %q, %v", got, err)
	}
}
