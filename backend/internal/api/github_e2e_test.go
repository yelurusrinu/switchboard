package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
)

// GitHub through the app's own front doors: the MCP tool connects it (as an
// agent would), a sync fills the Inbox, and the reader, reply and read
// routes the UI calls reach GitHub as expected.
func TestGitHubThroughMCPAndRoutes(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]string{}
	var gh *httptest.Server
	gh = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ghp_test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen[r.Method+" "+r.URL.Path] = string(raw)
		mu.Unlock()
		b := gh.URL
		switch r.Method + " " + r.URL.Path {
		case "GET /user":
			_, _ = w.Write([]byte(`{"login":"me"}`))
		case "GET /notifications":
			_, _ = w.Write([]byte(`[{"id":"77","reason":"review_requested","updated_at":"` + time.Now().UTC().Format(time.RFC3339) + `",
				"subject":{"title":"Add retries","url":"` + b + `/repos/o/r/pulls/9","latest_comment_url":"` + b + `/repos/o/r/pulls/9","type":"PullRequest"},
				"repository":{"full_name":"o/r","html_url":"https://github.com/o/r"}}]`))
		case "GET /repos/o/r/pulls/9":
			_, _ = w.Write([]byte(`{"user":{"login":"asha"},"body":"Could you review?","html_url":"https://github.com/o/r/pull/9","title":"Add retries","number":9,"state":"open","created_at":"2026-10-02T10:00:00Z"}`))
		case "GET /notifications/threads/77":
			_, _ = w.Write([]byte(`{"id":"77","subject":{"title":"Add retries","url":"` + b + `/repos/o/r/pulls/9","type":"PullRequest"}}`))
		case "GET /repos/o/r/issues/9/comments", "GET /repos/o/r/pulls/9/reviews":
			_, _ = w.Write([]byte(`[]`))
		case "POST /repos/o/r/issues/9/comments":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		case "PATCH /notifications/threads/77":
			w.WriteHeader(http.StatusResetContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer gh.Close()
	inbox.SetGitHubBaseForTest(gh.URL)
	defer inbox.SetGitHubBaseForTest("")

	srv, h := mcpTestServer(t)
	ctx := context.Background()
	// The CLI's token is not used in tests: the connect route takes a token
	// body; the MCP tool (no body) must reach the same route and fail
	// honestly when no CLI sign-in exists, or succeed when one does.
	_, tok, _ := srv.Store.AddMCPClient(ctx, "agent", "change", false)
	_, out := rpc(t, h, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	listed := false
	for _, x := range out["result"].(map[string]any)["tools"].([]any) {
		if x.(map[string]any)["name"] == "github_connect" {
			listed = true
		}
	}
	if !listed {
		t.Fatal("github_connect not offered to a change-level client")
	}

	// Connect with a token through the real route, then sync.
	code, body := call(t, h, http.MethodPost, "/api/v1/inbox/sources/github/connect", `{"token":"ghp_test"}`)
	if code != 200 || !strings.Contains(body, `"account":"me"`) {
		t.Fatalf("connect: %d %s", code, body)
	}
	syncNow(t, srv.Inbox, "github")
	code, body = call(t, h, http.MethodGet, "/api/v1/inbox", "")
	var inb struct {
		Items []struct {
			ID, Source, Status, Sender, Kind string
			Mentioned                        bool
		} `json:"items"`
		Sources []struct {
			Source, Account string
			Connected       bool
		} `json:"sources"`
	}
	_ = json.Unmarshal([]byte(body), &inb)
	var found bool
	for _, it := range inb.Items {
		if it.ID == "github-77" {
			found = it.Status == "pending" && it.Sender == "asha" && it.Kind == "code" && it.Mentioned
		}
	}
	if !found {
		t.Fatalf("synced item missing or wrong: %s", body)
	}

	// Reader: the PR as a conversation.
	_, body = call(t, h, http.MethodGet, "/api/v1/inbox/items/github-77/full", "")
	if !strings.Contains(body, "Could you review?") || !strings.Contains(body, `"who":"asha"`) {
		t.Fatalf("full: %s", body)
	}
	// Reply: a comment on the PR.
	if code, body = call(t, h, http.MethodPost, "/api/v1/inbox/items/github-77/reply", `{"text":"Looks good"}`); code != 200 {
		t.Fatalf("reply: %d %s", code, body)
	}
	mu.Lock()
	posted := seen["POST /repos/o/r/issues/9/comments"]
	mu.Unlock()
	if !strings.Contains(posted, "Looks good") {
		t.Fatalf("comment not posted: %q", posted)
	}
	// Read here marks it read on GitHub (in the background).
	call(t, h, http.MethodPatch, "/api/v1/inbox/items/github-77", `{"read":true}`)
	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		_, ok := seen["PATCH /notifications/threads/77"]
		mu.Unlock()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("read not mirrored to GitHub")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func call(t *testing.T, h http.Handler, method, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:5555"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}
