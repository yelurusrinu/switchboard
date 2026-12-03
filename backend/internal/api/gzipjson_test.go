package api

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func gunzipped(t *testing.T, body io.Reader) string {
	t.Helper()
	zr, err := gzip.NewReader(body)
	if err != nil {
		t.Fatalf("not gzip: %v", err)
	}
	b, _ := io.ReadAll(zr)
	return string(b)
}

// The Inbox list is about 9 MB of plain JSON asked for every 30 seconds: it is sent compressed to a client that
// accepts it, and untouched to one that does not (and for any other route, method or content type).
func TestBigInboxAnswersAreGzippedWhenAsked(t *testing.T) {
	big := strings.Repeat(`{"title":"Re: Onboarding Kit","body":"please find attached the consolidated status"},`, 5000)
	handler := withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := []byte(`{"items":[` + big + `{}]}`)
		w.Header().Set("Content-Type", "application/json")
		// A handler that states the plain length: it must not survive on a compressed body, or a real client
		// reads that many bytes and cuts the answer off.
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = w.Write(body)
	}))
	get := func(path, method, accept string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		if accept != "" {
			req.Header.Set("Accept-Encoding", accept)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := get("/api/v1/inbox", "GET", "gzip, deflate")
	if rec.Header().Get("Content-Encoding") != "gzip" || !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("not compressed: %v", rec.Header())
	}
	if cl := rec.Header().Get("Content-Length"); cl != "" {
		t.Fatalf("a compressed answer still carries the plain Content-Length %s", cl)
	}
	if rec.Body.Len() > len(big)/5 {
		t.Fatalf("barely smaller: %d of %d", rec.Body.Len(), len(big))
	}
	var out struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(gunzipped(t, rec.Body)), &out); err != nil || len(out.Items) != 5001 {
		t.Fatalf("round trip: %v %d", err, len(out.Items))
	}

	for name, rec := range map[string]*httptest.ResponseRecorder{
		"a client that does not accept gzip": get("/api/v1/inbox", "GET", ""),
		"another route":                      get("/api/v1/sessions", "GET", "gzip"),
		"a POST":                             get("/api/v1/inbox", "POST", "gzip"),
	} {
		if rec.Header().Get("Content-Encoding") != "" || !strings.HasPrefix(rec.Body.String(), `{"items":[`) {
			t.Errorf("%s was compressed", name)
		}
	}
}

// An error answer (not JSON 200) is left alone, so a failure message stays readable.
func TestGzipLeavesErrorsAndOtherTypesAlone(t *testing.T) {
	h := withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":{"message":"nope"}}`))
	}))
	req := httptest.NewRequest("GET", "/api/v1/inbox", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "" || rec.Code != 502 || !strings.Contains(rec.Body.String(), "nope") {
		t.Fatalf("%d %v %s", rec.Code, rec.Header(), rec.Body.String())
	}
}
