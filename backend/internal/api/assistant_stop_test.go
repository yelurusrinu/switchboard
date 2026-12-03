package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Stop in the pet cancels its request. The model run is tied to that request, so it ends with it, and the
// server does not then treat the cancelled run as a failure: no second try, no "could not answer", and the
// kept conversation is not forgotten.
func TestAssistantStoppedByThePersonIsNotRetriedOrReported(t *testing.T) {
	var runs int32
	started := make(chan struct{}, 4)
	runAssistant = func(ctx context.Context, resume, p string) (assistantRun, error) {
		atomic.AddInt32(&runs, 1)
		started <- struct{}{}
		<-ctx.Done() // a slow answer, ended only by the request going away
		return assistantRun{}, ctx.Err()
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	// A conversation is being kept: a retry would start a new one ("") and a failure path would forget it.
	if err := srv.Store.SetPreference(context.Background(), assistantSessionKey, `"session_owl_1_abc"`); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, "/api/v1/assistant", strings.NewReader(`{"question":"what is waiting","page":"Inbox","context":{},"actions":[]}`)).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { handler.ServeHTTP(rec, req); close(done) }()
	<-started
	cancel() // Stop
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the handler did not return after the request was cancelled")
	}
	if n := atomic.LoadInt32(&runs); n != 1 {
		t.Fatalf("the cancelled question was tried %d times (a retry would start a second run)", n)
	}
	if strings.Contains(rec.Body.String(), "could not answer") {
		t.Fatalf("a stop was reported as a failure: %s", rec.Body.String())
	}
	if v, _, _ := srv.Store.Preference(context.Background(), assistantSessionKey); strings.Trim(v, `"`) != "session_owl_1_abc" {
		t.Fatalf("the kept conversation was lost by a stop: %q", v)
	}
}
