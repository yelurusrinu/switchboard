package inbox

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// A fake GitHub with one review request (someone else's PR) and one of your
// own PRs where you commented last.
func fakeGitHub(t *testing.T) (*httptest.Server, *sync.Map) {
	t.Helper()
	calls := &sync.Map{}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		key := r.Method + " " + r.URL.Path
		calls.Store(key, r)
		b := srv.URL
		switch key {
		case "GET /user":
			_, _ = w.Write([]byte(`{"login":"me"}`))
		case "GET /notifications":
			if r.URL.Query().Get("all") != "true" {
				t.Errorf("notifications without all=true")
			}
			_, _ = w.Write([]byte(`[
				{"id":"11","reason":"review_requested","unread":true,"updated_at":"2026-10-03T10:00:00Z",
				 "subject":{"title":"Fix the thing","url":"` + b + `/repos/o/r/pulls/5","latest_comment_url":"` + b + `/repos/o/r/pulls/5","type":"PullRequest"},
				 "repository":{"full_name":"o/r","html_url":"https://github.com/o/r"}},
				{"id":"12","reason":"author","unread":false,"updated_at":"2026-10-03T09:00:00Z",
				 "subject":{"title":"My change","url":"` + b + `/repos/o/r/pulls/6","latest_comment_url":"` + b + `/repos/o/r/issues/comments/99","type":"PullRequest"},
				 "repository":{"full_name":"o/r","html_url":"https://github.com/o/r"}},
				{"id":"13","reason":"author","unread":true,"updated_at":"2026-10-03T08:00:00Z",
				 "subject":{"title":"Bot only","url":"` + b + `/repos/o/r/pulls/7","latest_comment_url":"` + b + `/repos/o/r/issues/comments/100","type":"PullRequest"},
				 "repository":{"full_name":"o/r","html_url":"https://github.com/o/r"}}]`))
		case "GET /repos/o/r/pulls/5":
			_, _ = w.Write([]byte(`{"user":{"login":"asha"},"body":"Please review","html_url":"https://github.com/o/r/pull/5","title":"Fix the thing","number":5,"state":"open","created_at":"2026-10-02T10:00:00Z"}`))
		case "GET /repos/o/r/pulls/6":
			_, _ = w.Write([]byte(`{"user":{"login":"me"},"body":"Mine","html_url":"https://github.com/o/r/pull/6","title":"My change","number":6,"state":"open"}`))
		case "GET /repos/o/r/issues/comments/100":
			_, _ = w.Write([]byte(`{"user":{"login":"audit[bot]","type":"Bot"},"body":"<!-- marker -->Config ok","html_url":"https://github.com/o/r/pull/7#c100"}`))
		case "GET /repos/o/r/pulls/7":
			_, _ = w.Write([]byte(`{"user":{"login":"me"},"body":"<!-- template -->Ready","html_url":"https://github.com/o/r/pull/7","title":"Bot only","number":7,"state":"open"}`))
		case "GET /repos/o/r/issues/comments/99":
			_, _ = w.Write([]byte(`{"user":{"login":"me"},"body":"Done, thanks","html_url":"https://github.com/o/r/pull/6#issuecomment-99"}`))
		case "GET /notifications/threads/11":
			_, _ = w.Write([]byte(`{"id":"11","subject":{"title":"Fix the thing","url":"` + b + `/repos/o/r/pulls/5","type":"PullRequest"}}`))
		case "GET /repos/o/r/issues/5/comments":
			_, _ = w.Write([]byte(`[{"user":{"login":"me"},"body":"Looking","created_at":"2026-10-02T12:00:00Z"}]`))
		case "GET /repos/o/r/pulls/5/reviews":
			_, _ = w.Write([]byte(`[{"user":{"login":"ravi"},"body":"","state":"APPROVED","submitted_at":"2026-10-02T11:00:00Z"},{"user":{"login":"x"},"state":"PENDING"}]`))
		case "POST /repos/o/r/issues/5/comments":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]string
			_ = json.Unmarshal(raw, &body)
			calls.Store("comment", body["body"])
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		case "PATCH /notifications/threads/11", "DELETE /notifications/threads/11":
			w.WriteHeader(http.StatusResetContent)
		default:
			t.Errorf("unexpected %s", key)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	SetGitHubBaseForTest(srv.URL)
	t.Cleanup(func() { SetGitHubBaseForTest(""); srv.Close() })
	return srv, calls
}

func TestGitHubFetchItems(t *testing.T) {
	_, _ = fakeGitHub(t)
	g := &GitHub{Me: "me", Token: func() (Tokens, error) { return Tokens{AccessToken: "tok"}, nil }}
	items, complete, err := g.Fetch(context.Background())
	if err != nil || !complete || len(items) != 3 {
		t.Fatalf("fetch: %d %v %v", len(items), complete, err)
	}
	review := items[0]
	if review.ID != "github-11" || review.Source != "github" || review.Sender != "asha" || review.Priority != "high" ||
		review.Folder != "Review requested" || review.Channel != "o/r" || review.ExternalURL != "https://github.com/o/r/pull/5" ||
		review.ExternalID != "2026-10-03T10:00:00Z" || review.Answered {
		t.Fatalf("review item: %+v", review)
	}
	if !strings.Contains(review.FullContent, "pull request #5 in o/r") || !strings.Contains(review.FullContent, "Please review") {
		t.Fatalf("content: %q", review.FullContent)
	}
	// You commented last on your own PR: the ball is with them.
	mine := items[1]
	if !mine.Answered || mine.Sender != "me" || mine.ExternalURL != "https://github.com/o/r/pull/6#issuecomment-99" {
		t.Fatalf("own item: %+v", mine)
	}
	// Only a bot spoke after you: still with them, and its hidden markers gone.
	if bot := items[2]; !bot.Answered || bot.Sender != "me" || strings.Contains(bot.FullContent, "<!--") || !strings.Contains(bot.FullContent, "Ready") {
		t.Fatalf("bot item: %+v", bot)
	}
	if m, k := Categorize(review, Me{}); !m || k != "code" {
		t.Fatalf("categorize: %v %s", m, k)
	}
}

func TestGitHubConversationReplyAndMarks(t *testing.T) {
	_, calls := fakeGitHub(t)
	g := &GitHub{Me: "me", Token: func() (Tokens, error) { return Tokens{AccessToken: "tok"}, nil }}
	msgs, err := g.Conversation(context.Background(), "11")
	if err != nil || len(msgs) != 3 {
		t.Fatalf("conversation: %+v %v", msgs, err)
	}
	// The PR first, then by time: the approval (11:00) before your comment (12:00); pending reviews left out.
	if !strings.HasPrefix(msgs[0].Text, "**Fix the thing**") || msgs[0].Who != "asha" ||
		msgs[1].Who != "ravi" || msgs[1].Text != "Approved" || !msgs[2].Mine || msgs[2].Text != "Looking" {
		t.Fatalf("order/content: %+v", msgs)
	}
	if err := g.Comment(context.Background(), "11", "LGTM"); err != nil {
		t.Fatal(err)
	}
	if v, _ := calls.Load("comment"); v != "LGTM" {
		t.Fatalf("comment body: %v", v)
	}
	if err := g.MarkRead(context.Background(), "11"); err != nil {
		t.Fatal(err)
	}
	if err := g.MarkDone(context.Background(), "11"); err != nil {
		t.Fatal(err)
	}
	if _, ok := calls.Load("DELETE /notifications/threads/11"); !ok {
		t.Fatal("done not sent")
	}
}

func TestGitHubTokenStaysWithGitHub(t *testing.T) {
	_, _ = fakeGitHub(t)
	g := &GitHub{Token: func() (Tokens, error) { return Tokens{AccessToken: "tok"}, nil }}
	// A URL from a response that points elsewhere never gets the token.
	if _, err := g.call(context.Background(), http.MethodGet, "https://evil.example/repos/x", nil, nil); err == nil {
		t.Fatal("token sent to another host")
	}
	bad := &GitHub{Token: func() (Tokens, error) { return Tokens{AccessToken: "wrong"}, nil }}
	if _, err := bad.Login(context.Background()); err == nil || !strings.Contains(err.Error(), "reconnect") {
		t.Fatalf("401: %v", err)
	}
}

func TestGitHubConnectStoresToken(t *testing.T) {
	_, _ = fakeGitHub(t)
	s := &Service{Secrets: NewMemorySecrets(), syncing: map[string]bool{}}
	if _, err := s.ConnectGitHub(context.Background(), "github", "has space"); err == nil {
		t.Fatal("bad token accepted")
	}
	if _, err := s.ConnectGitHub(context.Background(), "github", "wrong"); err == nil {
		t.Fatal("refused token accepted")
	}
	if got, _ := LoadTokens(s.Secrets, "github"); got.AccessToken != "" {
		t.Fatal("a refused token was kept")
	}
}
