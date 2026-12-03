package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/speechsetup"
)

func TestSpeechSetupOnlyOnTheDesktopApp(t *testing.T) {
	// A hosted server (no local trust) has nothing to set up.
	_, h := newTestServer(t)
	for _, c := range []struct{ method, path string }{{"GET", "/api/v1/speech/setup"}, {"POST", "/api/v1/speech/setup"}} {
		rec := do(h, c.method, c.path, "", "")
		if rec.Code == 200 || rec.Code == 202 {
			t.Fatalf("%s %s on a hosted server: %d", c.method, c.path, rec.Code)
		}
	}
}

func TestSpeechSetupReportsAndRetries(t *testing.T) {
	// Something is already serving speech: setup uses it and starts nothing.
	speech := httptest.NewServer(nil)
	defer speech.Close()
	srv, _ := newTestServer(t)
	srv.LocalTrust = true
	srv.Speech = &speechsetup.Manager{Dir: t.TempDir(), Addr: strings.TrimPrefix(speech.URL, "http://")}
	h := srv.Routes(nil)

	rec := do(h, "POST", "/api/v1/speech/setup", "", "")
	if rec.Code != 202 {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	var st speechsetup.Status
	for i := 0; i < 100; i++ {
		rec = do(h, "GET", "/api/v1/speech/setup", "", "")
		_ = json.Unmarshal(rec.Body.Bytes(), &st)
		if st.Ready && !st.Busy {
			break
		}
	}
	if !st.Ready || st.Source != "existing" || len(st.Parts) != 3 {
		t.Fatalf("status: %+v", st)
	}
	for _, p := range st.Parts {
		if p.State != "ready" {
			t.Errorf("%s should read as ready when a speech server is already running: %+v", p.ID, p)
		}
	}
}
