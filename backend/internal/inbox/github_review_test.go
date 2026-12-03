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

// A fake GitHub with one pull request: ravi asked for changes then approved, sam asked for changes, one line comment.
func reviewGitHub(t *testing.T, merged bool, checks string) (*GitHub, *sync.Map) {
	t.Helper()
	calls := &sync.Map{}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		key := r.Method + " " + r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		calls.Store(key, string(raw))
		b := srv.URL
		switch key {
		case "GET /notifications/threads/21":
			_, _ = w.Write([]byte(`{"id":"21","subject":{"title":"PR","url":"` + b + `/repos/o/r/pulls/8","type":"PullRequest"}}`))
		case "GET /notifications/threads/22":
			_, _ = w.Write([]byte(`{"id":"22","subject":{"title":"Issue","url":"` + b + `/repos/o/r/issues/9","type":"Issue"}}`))
		case "GET /repos/o/r/pulls/8":
			m := "false"
			if merged {
				m = "true"
			}
			_, _ = w.Write([]byte(`{"state":"open","merged":` + m + `,"head":{"sha":"abc"},"base":{"repo":{"full_name":"o/r"}}}`))
		case "GET /repos/o/r/pulls/8/reviews":
			_, _ = w.Write([]byte(`[
				{"user":{"login":"ravi"},"state":"CHANGES_REQUESTED"},
				{"user":{"login":"sam"},"state":"CHANGES_REQUESTED"},
				{"user":{"login":"ravi"},"state":"COMMENTED"},
				{"user":{"login":"ravi"},"state":"APPROVED"},
				{"user":{"login":"zed"},"state":"PENDING"}]`))
		case "GET /repos/o/r/pulls/8/comments":
			_, _ = w.Write([]byte(`[{"user":{"login":"ravi"},"body":"rename"}]`))
		case "GET /repos/o/r/commits/abc/status":
			if checks == "" {
				_, _ = w.Write([]byte(`{"state":"pending","total_count":0}`))
			} else {
				_, _ = w.Write([]byte(`{"state":"` + checks + `","total_count":2}`))
			}
		case "POST /repos/o/r/pulls/8/reviews", "POST /repos/o/r/pulls/8/comments/77/replies":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected %s", key)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	SetGitHubBaseForTest(srv.URL)
	t.Cleanup(func() { SetGitHubBaseForTest(""); srv.Close() })
	return &GitHub{Me: "me", Token: func() (Tokens, error) { return Tokens{AccessToken: "tok"}, nil }}, calls
}

func TestSubmitReviewSendsVerdictSummaryAndLineComments(t *testing.T) {
	g, calls := reviewGitHub(t, false, "")
	err := g.SubmitReview(context.Background(), "21", "request_changes", "Two things.", []ReviewComment{
		{Path: "a.go", Line: 12, Body: "rename this"},
		{Path: "b.go", Line: 3, Side: "left", Body: "why removed?"},
	})
	if err != nil {
		t.Fatal(err)
	}
	v, _ := calls.Load("POST /repos/o/r/pulls/8/reviews")
	var got struct {
		Event    string
		Body     string
		Comments []map[string]any
	}
	if err := json.Unmarshal([]byte(v.(string)), &got); err != nil {
		t.Fatal(err)
	}
	if got.Event != "REQUEST_CHANGES" || got.Body != "Two things." || len(got.Comments) != 2 ||
		got.Comments[0]["side"] != "RIGHT" || got.Comments[1]["side"] != "LEFT" || got.Comments[0]["path"] != "a.go" || got.Comments[0]["line"] != float64(12) {
		t.Fatalf("payload: %s", v)
	}
}

func TestSubmitReviewRefusesWhatIsNotAReview(t *testing.T) {
	g, calls := reviewGitHub(t, false, "")
	ctx := context.Background()
	for name, run := range map[string]func() error{
		"merge is not a review event": func() error { return g.SubmitReview(ctx, "21", "merge", "x", nil) },
		"empty comment review":        func() error { return g.SubmitReview(ctx, "21", "comment", "  ", nil) },
		"line comment without a line": func() error {
			return g.SubmitReview(ctx, "21", "comment", "x", []ReviewComment{{Path: "a.go", Body: "y"}})
		},
		"an issue is not a pull request": func() error { return g.SubmitReview(ctx, "22", "comment", "x", nil) },
	} {
		if run() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, ok := calls.Load("POST /repos/o/r/pulls/8/reviews"); ok {
		t.Error("something was posted that should have been refused")
	}
	// A bare approval is fine.
	if err := g.SubmitReview(ctx, "21", "approve", "", nil); err != nil {
		t.Errorf("bare approve: %v", err)
	}
}

func TestReplyToReviewComment(t *testing.T) {
	g, calls := reviewGitHub(t, false, "")
	if err := g.ReplyToReviewComment(context.Background(), "21", 77, "Fixed in the last push."); err != nil {
		t.Fatal(err)
	}
	if v, _ := calls.Load("POST /repos/o/r/pulls/8/comments/77/replies"); !strings.Contains(v.(string), "Fixed in the last push.") {
		t.Fatalf("body: %v", v)
	}
	if g.ReplyToReviewComment(context.Background(), "21", 0, "x") == nil || g.ReplyToReviewComment(context.Background(), "21", 77, " ") == nil {
		t.Error("an empty reply was accepted")
	}
}

func TestReviewStateUsesEachPersonsLatestReview(t *testing.T) {
	g, _ := reviewGitHub(t, false, "success")
	st, err := g.ReviewState(context.Background(), "21")
	if err != nil {
		t.Fatal(err)
	}
	// ravi: changes, comment, approval -> approved. sam: still asking for changes. zed's pending review is nothing.
	if !st.Open || st.Merged || len(st.Approvals) != 1 || st.Approvals[0] != "ravi" ||
		len(st.ChangesBy) != 1 || st.ChangesBy[0] != "sam" || st.InlineComments != 1 || st.Checks != "success" {
		t.Fatalf("%+v", st)
	}
}

func TestReviewStateWithNoChecksAndMerged(t *testing.T) {
	g, _ := reviewGitHub(t, true, "")
	st, err := g.ReviewState(context.Background(), "21")
	if err != nil || !st.Merged || st.Checks != "" {
		t.Fatalf("%+v %v", st, err)
	}
}
