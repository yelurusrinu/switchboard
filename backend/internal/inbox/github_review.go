package inbox

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// ReviewComment is one line comment in a review. Side is "RIGHT" (the new code, the default) or "LEFT".
type ReviewComment struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Side string `json:"side,omitempty"`
	Body string `json:"body"`
}

// ReviewEvents are what a review can say. The person's own approval of a merge is not one of them: a loop's
// reviewer may approve on GitHub, but merging is the person's step.
var ReviewEvents = map[string]string{"approve": "APPROVE", "request_changes": "REQUEST_CHANGES", "comment": "COMMENT"}

// ReviewState is where a pull request stands, read live.
type ReviewState struct {
	Open           bool     `json:"open"`
	Merged         bool     `json:"merged"`
	Approvals      []string `json:"approvals"`        // people whose latest review is an approval
	ChangesBy      []string `json:"changesRequested"` // people whose latest review asks for changes
	InlineComments int      `json:"inlineComments"`   // line comments on the pull request
	Checks         string   `json:"checks"`           // success, failure, pending, or "" when there are none
}

func pullURL(subjectURL string) (string, bool) {
	if !strings.Contains(subjectURL, "/pulls/") {
		return "", false
	}
	return subjectURL, true
}

func (g *GitHub) pull(ctx context.Context, threadID string) (string, error) {
	th, err := g.thread(ctx, threadID)
	if err != nil {
		return "", err
	}
	u, ok := pullURL(th.Subject.URL)
	if !ok {
		return "", errors.New("that is not a pull request")
	}
	return u, nil
}

// SubmitReview posts a review on the pull request: a verdict, a summary, and line comments, in one go.
func (g *GitHub) SubmitReview(ctx context.Context, threadID, event, body string, comments []ReviewComment) error {
	ev, ok := ReviewEvents[event]
	if !ok {
		return errors.New("a review is approve, request_changes or comment")
	}
	if strings.TrimSpace(body) == "" && len(comments) == 0 && ev != "APPROVE" {
		return errors.New("a review needs a summary or comments")
	}
	u, err := g.pull(ctx, threadID)
	if err != nil {
		return err
	}
	payload := map[string]any{"event": ev}
	if strings.TrimSpace(body) != "" {
		payload["body"] = body
	}
	if len(comments) > 0 {
		cs := make([]map[string]any, 0, len(comments))
		for _, c := range comments {
			if strings.TrimSpace(c.Path) == "" || c.Line <= 0 || strings.TrimSpace(c.Body) == "" {
				return errors.New("a line comment needs a file, a line and text")
			}
			side := strings.ToUpper(c.Side)
			if side != "LEFT" {
				side = "RIGHT"
			}
			cs = append(cs, map[string]any{"path": c.Path, "line": c.Line, "side": side, "body": c.Body})
		}
		payload["comments"] = cs
	}
	_, err = g.call(ctx, http.MethodPost, u+"/reviews", payload, nil)
	return err
}

// ReplyToReviewComment answers a line comment, in its own conversation on the pull request.
func (g *GitHub) ReplyToReviewComment(ctx context.Context, threadID string, commentID int64, text string) error {
	if strings.TrimSpace(text) == "" || commentID <= 0 {
		return errors.New("a reply needs the comment and some text")
	}
	u, err := g.pull(ctx, threadID)
	if err != nil {
		return err
	}
	_, err = g.call(ctx, http.MethodPost, fmt.Sprintf("%s/comments/%d/replies", u, commentID), map[string]string{"body": text}, nil)
	return err
}

// ReviewState reads the reviews, the line comments and the checks, live.
func (g *GitHub) ReviewState(ctx context.Context, threadID string) (ReviewState, error) {
	var st ReviewState
	u, err := g.pull(ctx, threadID)
	if err != nil {
		return st, err
	}
	var pr struct {
		State  string `json:"state"`
		Merged bool   `json:"merged"`
		Head   struct {
			SHA string `json:"sha"`
		} `json:"head"`
		Base struct {
			Repo struct {
				FullName string `json:"full_name"`
			} `json:"repo"`
		} `json:"base"`
	}
	if _, err := g.call(ctx, http.MethodGet, u, nil, &pr); err != nil {
		return st, err
	}
	st.Open, st.Merged = pr.State == "open", pr.Merged

	var rs []githubPost
	if _, err := g.call(ctx, http.MethodGet, u+"/reviews?per_page=100", nil, &rs); err != nil {
		return st, err
	}
	// The latest review of each person counts: an approval after a request for changes clears it. Reviews that only
	// comment, and pending ones, change nothing.
	latest := map[string]string{}
	order := []string{}
	for _, r := range rs {
		if r.User == nil || (r.State != "APPROVED" && r.State != "CHANGES_REQUESTED" && r.State != "DISMISSED") {
			continue
		}
		if _, seen := latest[r.User.Login]; !seen {
			order = append(order, r.User.Login)
		}
		latest[r.User.Login] = r.State
	}
	st.Approvals, st.ChangesBy = []string{}, []string{}
	for _, who := range order {
		switch latest[who] {
		case "APPROVED":
			st.Approvals = append(st.Approvals, who)
		case "CHANGES_REQUESTED":
			st.ChangesBy = append(st.ChangesBy, who)
		}
	}

	var cs []githubPost
	if _, err := g.call(ctx, http.MethodGet, u+"/comments?per_page=100", nil, &cs); err == nil {
		st.InlineComments = len(cs)
	}
	if pr.Head.SHA != "" && pr.Base.Repo.FullName != "" {
		var cr struct {
			State string `json:"state"`
			Total int    `json:"total_count"`
		}
		if _, err := g.call(ctx, http.MethodGet, githubAPI+"/repos/"+pr.Base.Repo.FullName+"/commits/"+pr.Head.SHA+"/status", nil, &cr); err == nil && cr.Total > 0 {
			st.Checks = cr.State
		}
	}
	return st, nil
}

// GitHubReview submits a review on the pull request behind an inbox item.
func (s *Service) GitHubReview(ctx context.Context, itemID, event, body string, comments []ReviewComment) error {
	id, conn, err := githubThreadID(itemID)
	if err != nil {
		return err
	}
	if err := s.githubFor(ctx, conn).SubmitReview(ctx, id, event, body, comments); err != nil {
		return err
	}
	go s.SyncSource(context.Background(), conn)
	return nil
}

// GitHubReviewReply answers one line comment on the pull request behind an inbox item.
func (s *Service) GitHubReviewReply(ctx context.Context, itemID string, commentID int64, text string) error {
	id, conn, err := githubThreadID(itemID)
	if err != nil {
		return err
	}
	return s.githubFor(ctx, conn).ReplyToReviewComment(ctx, id, commentID, text)
}

// GitHubReviewState reads where the pull request behind an inbox item stands.
func (s *Service) GitHubReviewState(ctx context.Context, itemID string) (ReviewState, error) {
	id, conn, err := githubThreadID(itemID)
	if err != nil {
		return ReviewState{}, err
	}
	return s.githubFor(ctx, conn).ReviewState(ctx, id)
}
