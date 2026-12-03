package inbox

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// My pull requests: the open ones you wrote, read live from GitHub's search;
// opening one reads its conversation, and marking it read or done asks
// GitHub nothing (there is no notification behind it).
func TestGitHubMyPullRequests(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		mu.Unlock()
		base := "http://" + r.Host
		switch {
		case r.URL.Path == "/search/issues":
			if !strings.Contains(r.URL.Query().Get("q"), "author:@me") || !strings.Contains(r.URL.Query().Get("q"), "is:open") {
				t.Errorf("query %q", r.URL.Query().Get("q"))
			}
			_, _ = w.Write([]byte(`{"items":[{"number":427,"title":"feat: cancel endpoint","body":"Adds it <!-- bot -->","html_url":"https://github.com/acme/hub/pull/427","updated_at":"2026-10-03T10:00:00Z","comments":2,"draft":false,"repository_url":"` + base + `/repos/acme/hub","user":{"login":"me"}},
				{"number":9,"title":"wip","html_url":"https://github.com/acme/web.app/pull/9","updated_at":"2026-10-01T10:00:00Z","draft":true,"repository_url":"` + base + `/repos/acme/web.app","user":{"login":"me"}}]}`))
		case r.URL.Path == "/repos/acme/hub/pulls/427":
			_, _ = w.Write([]byte(`{"title":"feat: cancel endpoint","body":"Adds it","user":{"login":"me"},"number":427}`))
		case strings.HasSuffix(r.URL.Path, "/comments"), strings.HasSuffix(r.URL.Path, "/reviews"):
			_, _ = w.Write([]byte(`[{"user":{"login":"asha"},"body":"Looks good","created_at":"2026-10-03T11:00:00Z"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	SetGitHubBaseForTest(srv.URL)
	t.Cleanup(func() { SetGitHubBaseForTest(""); srv.Close() })
	g := &GitHub{Me: "me", Token: func() (Tokens, error) { return Tokens{AccessToken: "t"}, nil }}
	ctx := context.Background()

	items, err := g.MyPullRequests(ctx, "github~2")
	if err != nil || len(items) != 2 {
		t.Fatalf("items %d err %v", len(items), err)
	}
	a := items[0]
	if a.ID != "github-pr.acme.hub.427~2" || a.Folder != "My pull requests" || a.Conn != "github~2" || a.ExternalURL != "https://github.com/acme/hub/pull/427" {
		t.Fatalf("item: %+v", a)
	}
	if !strings.Contains(a.Summary, "acme/hub #427") || !strings.Contains(a.Summary, "2 comments") || strings.Contains(a.FullContent, "bot") {
		t.Fatalf("summary %q content %q", a.Summary, a.FullContent)
	}
	if items[1].ID != "github-pr.acme.web.app.9~2" || !strings.Contains(items[1].Summary, "draft") {
		t.Fatalf("dotted repo: %+v", items[1])
	}
	// The ids map back to the pull request (repo names may hold dots).
	if repo, num, ok := myPRRef("pr.acme.web.app.9"); !ok || repo != "acme/web.app" || num != "9" {
		t.Fatalf("ref: %s %s %v", repo, num, ok)
	}
	conv, err := g.Conversation(ctx, "pr.acme.hub.427")
	if err != nil || len(conv) < 2 || conv[1].Who != "asha" || !conv[0].Mine {
		t.Fatalf("conversation %+v %v", conv, err)
	}
	if err := g.MarkRead(ctx, "pr.acme.hub.427"); err != nil {
		t.Fatal(err)
	}
	if err := g.MarkDone(ctx, "pr.acme.hub.427"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, p := range paths {
		if strings.Contains(p, "/notifications") {
			t.Fatalf("asked GitHub's notifications for a pull request: %s", p)
		}
	}
}
