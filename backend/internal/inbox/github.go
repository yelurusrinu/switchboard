package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * GitHub: your notifications as Inbox items (review requests, mentions,
 * assignments, comments on your pull requests and issues).
 *
 * No OAuth app: the token is the one the GitHub CLI already holds on this
 * Mac (`gh auth token`), or a personal access token pasted once. It is kept
 * in the keychain like every other source's tokens.
 *
 *   One item per notification thread, id `github-<threadId>`. External id is
 *   the thread's updated_at, so new activity reopens an item marked done.
 *   Reading it here marks it read on GitHub; done marks it done there when
 *   "archive when done" is on (Preferences → Privacy). A reply is a comment
 *   on the issue or pull request.
 */

var githubAPI = "https://api.github.com"

// SetGitHubBaseForTest points every GitHub call at a test server ("" resets).
func SetGitHubBaseForTest(base string) {
	if base == "" {
		base = "https://api.github.com"
	}
	githubAPI = base
}

// GitHub talks to GitHub's REST API with one token.
type GitHub struct {
	Token      func() (Tokens, error)
	HTTP       *http.Client
	WindowDays int
	// Me is your login (from the connect), to tell your comments apart.
	Me string
}

func (g *GitHub) client() *http.Client {
	if g.HTTP != nil {
		return g.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// call does one request; out may be nil. A 401 says to reconnect.
func (g *GitHub) call(ctx context.Context, method, path string, body any, out any) (http.Header, error) {
	t, err := g.Token()
	if err != nil || t.AccessToken == "" {
		return nil, errors.New("not connected to GitHub")
	}
	u := path
	if !strings.HasPrefix(u, "http") {
		u = githubAPI + path
	} else if !strings.HasPrefix(u, githubAPI+"/") {
		// Only GitHub's own API gets the token.
		return nil, errors.New("not a GitHub API address")
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	}
	req, _ := http.NewRequestWithContext(ctx, method, u, rd)
	req.Header.Set("Authorization", "Bearer "+t.AccessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := g.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode == http.StatusUnauthorized {
		return res.Header, errors.New("GitHub refused the token: reconnect GitHub in Preferences → Connectors")
	}
	if res.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Message == "" {
			e.Message = res.Status
		}
		return res.Header, fmt.Errorf("GitHub: %s", e.Message)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return res.Header, err
		}
	}
	return res.Header, nil
}

type githubThread struct {
	ID        string `json:"id"`
	Reason    string `json:"reason"`
	Unread    bool   `json:"unread"`
	UpdatedAt string `json:"updated_at"`
	Subject   struct {
		Title            string `json:"title"`
		URL              string `json:"url"`
		LatestCommentURL string `json:"latest_comment_url"`
		Type             string `json:"type"`
	} `json:"subject"`
	Repository struct {
		FullName string `json:"full_name"`
		HTMLURL  string `json:"html_url"`
	} `json:"repository"`
}

type githubPost struct {
	User *struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"user"`
	Body      string `json:"body"`
	HTMLURL   string `json:"html_url"`
	CreatedAt string `json:"created_at"`
	// Reviews carry their time here, and a state.
	SubmittedAt string `json:"submitted_at"`
	State       string `json:"state"`
	// Issues and pull requests.
	Title  string `json:"title"`
	Number int    `json:"number"`
	Merged bool   `json:"merged"`
}

// githubReasons: the folder each notification reason shows under.
var githubReasons = map[string]string{
	"review_requested":   "Review requested",
	"mention":            "Mentioned",
	"team_mention":       "Team mentioned",
	"assign":             "Assigned",
	"author":             "Your threads",
	"comment":            "Commented",
	"state_change":       "State changes",
	"ci_activity":        "CI",
	"subscribed":         "Watching",
	"manual":             "Subscribed",
	"security_alert":     "Security",
	"approval_requested": "Approval requested",
}

// GitHubReasonFolder names the folder for a notification reason.
func GitHubReasonFolder(reason string) string {
	if f, ok := githubReasons[reason]; ok {
		return f
	}
	return "Other"
}

// githubAsks: reasons where someone is asking you for something.
func githubAsks(reason string) bool {
	switch reason {
	case "review_requested", "mention", "team_mention", "assign", "approval_requested", "security_alert":
		return true
	}
	return false
}

// Fetch reads the notifications in the window, one item each.
func (g *GitHub) Fetch(ctx context.Context) ([]store.InboxItem, bool, error) {
	days := g.WindowDays
	if days <= 0 {
		days = 7
	}
	since := time.Now().AddDate(0, 0, -days).UTC().Format(time.RFC3339)
	// all=true: reading one on github.com (or here) must not make it vanish
	// from the Inbox; done there (or here) is what takes it away.
	var threads []githubThread
	complete := true
	for page := 1; page <= 4; page++ {
		var batch []githubThread
		q := url.Values{"all": {"true"}, "since": {since}, "per_page": {"50"}, "page": {fmt.Sprint(page)}}
		if _, err := g.call(ctx, http.MethodGet, "/notifications?"+q.Encode(), nil, &batch); err != nil {
			if page == 1 {
				return nil, false, err
			}
			complete = false
			break
		}
		threads = append(threads, batch...)
		if len(batch) < 50 {
			break
		}
		if page == 4 {
			complete = false
		}
	}
	out := make([]store.InboxItem, len(threads))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, th := range threads {
		wg.Add(1)
		go func(i int, th githubThread) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[i] = g.item(ctx, th)
		}(i, th)
	}
	wg.Wait()
	return out, complete, nil
}

// item turns a thread into an item, reading who wrote last (best effort:
// a subject GitHub will not show still becomes an item, with its title).
func (g *GitHub) item(ctx context.Context, th githubThread) store.InboxItem {
	updated, _ := time.Parse(time.RFC3339, th.UpdatedAt)
	link := th.Repository.HTMLURL
	var subject, latest githubPost
	if th.Subject.URL != "" {
		_, _ = g.call(ctx, http.MethodGet, th.Subject.URL, nil, &subject)
		if subject.HTMLURL != "" {
			link = subject.HTMLURL
		}
	}
	who, said := "", ""
	if subject.User != nil {
		who, said = subject.User.Login, subject.Body
	}
	if u := th.Subject.LatestCommentURL; u != "" && u != th.Subject.URL {
		// A bot's comment (CI, audits, coverage) is not someone waiting on
		// you, as with Slack's bots: the last person stays who spoke.
		if _, err := g.call(ctx, http.MethodGet, u, nil, &latest); err == nil && latest.User != nil && !githubBot(latest) {
			who, said = latest.User.Login, latest.Body
			if latest.HTMLURL != "" {
				link = latest.HTMLURL
			}
		}
	}
	kind := strings.ToLower(splitCamel(th.Subject.Type))
	if subject.Number > 0 {
		kind += fmt.Sprintf(" #%d", subject.Number)
	}
	lines := []string{
		"From: " + orStr(who, th.Repository.FullName),
		fmt.Sprintf("%s in %s · %s", strings.TrimSpace(kind), th.Repository.FullName, GitHubReasonFolder(th.Reason)),
	}
	if subject.State != "" {
		state := subject.State
		if subject.Merged {
			state = "merged"
		}
		lines = append(lines, "State: "+state)
	}
	if said = cleanGitHubBody(said); said != "" {
		lines = append(lines, "", truncate(said, 4000))
	}
	priority := "medium"
	if githubAsks(th.Reason) {
		priority = "high"
	} else if th.Reason == "ci_activity" || th.Reason == "subscribed" {
		priority = "low"
	}
	summary := said
	if summary == "" {
		summary = th.Subject.Title
	}
	return store.InboxItem{
		ID:          "github-" + th.ID,
		Source:      "github",
		Title:       truncate(th.Subject.Title, 140),
		Summary:     truncate(summary, 280),
		Sender:      who,
		Channel:     th.Repository.FullName,
		Folder:      GitHubReasonFolder(th.Reason),
		Priority:    priority,
		Group:       GitHubReasonFolder(th.Reason),
		ExternalID:  th.UpdatedAt,
		ExternalURL: link,
		FullContent: strings.Join(lines, "\n"),
		SourceTime:  updated,
		// You wrote last: the ball is with them.
		Answered: g.Me != "" && strings.EqualFold(who, g.Me) && !githubAsks(th.Reason),
	}
}

// splitCamel: "PullRequest" → "Pull Request".
func splitCamel(s string) string {
	var b strings.Builder
	for i, r := range s {
		if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// githubBot: an app or bot account ("dependabot[bot]", type Bot).
func githubBot(p githubPost) bool {
	return p.User != nil && (p.User.Type == "Bot" || strings.HasSuffix(p.User.Login, "[bot]"))
}

var htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)

// cleanGitHubBody drops hidden HTML comments (bots' markers, templates).
func cleanGitHubBody(s string) string {
	return strings.TrimSpace(htmlComment.ReplaceAllString(s, ""))
}

// thread reads one notification thread.
func (g *GitHub) thread(ctx context.Context, id string) (githubThread, error) {
	var th githubThread
	// One of your own pull requests (My pull requests): no notification
	// thread, its address is in the id.
	if repo, num, ok := myPRRef(id); ok {
		th.Subject.URL = githubAPI + "/repos/" + repo + "/pulls/" + num
		th.Subject.Type = "PullRequest"
		th.Repository.FullName = repo
		return th, nil
	}
	_, err := g.call(ctx, http.MethodGet, "/notifications/threads/"+url.PathEscape(id), nil, &th)
	return th, err
}

// myPRPrefix marks an item that is one of your open pull requests rather
// than a notification: github-pr.<owner>.<repo>.<number>.
const myPRPrefix = "pr."

func myPRRef(id string) (repo, num string, ok bool) {
	rest, ok := strings.CutPrefix(id, myPRPrefix)
	if !ok {
		return "", "", false
	}
	i := strings.LastIndexByte(rest, '.')
	j := strings.IndexByte(rest, '.')
	if i <= 0 || j <= 0 || j == i {
		return "", "", false
	}
	return rest[:j] + "/" + rest[j+1:i], rest[i+1:], true
}

// MyPullRequests lists your open pull requests, newest activity first, as
// items in a "My pull requests" folder (browsed live, like a mail folder).
func (g *GitHub) MyPullRequests(ctx context.Context, conn string) ([]store.InboxItem, error) {
	return g.MyPullRequestsPage(ctx, conn, 1)
}

// MyPullRequestsPage reads one page (50) of your open pull requests.
func (g *GitHub) MyPullRequestsPage(ctx context.Context, conn string, page int) ([]store.InboxItem, error) {
	if page < 1 {
		page = 1
	}
	var r struct {
		Items []struct {
			Number        int    `json:"number"`
			Title         string `json:"title"`
			Body          string `json:"body"`
			HTMLURL       string `json:"html_url"`
			UpdatedAt     string `json:"updated_at"`
			Comments      int    `json:"comments"`
			Draft         bool   `json:"draft"`
			RepositoryURL string `json:"repository_url"`
			User          *struct {
				Login string `json:"login"`
			} `json:"user"`
		} `json:"items"`
	}
	q := url.Values{"q": {"is:pr is:open author:@me archived:false"}, "sort": {"updated"}, "order": {"desc"}, "per_page": {"50"}, "page": {fmt.Sprint(page)}}
	if _, err := g.call(ctx, http.MethodGet, "/search/issues?"+q.Encode(), nil, &r); err != nil {
		return nil, err
	}
	suffix := store.ConnSuffix(conn)
	out := make([]store.InboxItem, 0, len(r.Items))
	for _, p := range r.Items {
		repo := strings.TrimPrefix(p.RepositoryURL, githubAPI+"/repos/")
		repo = strings.TrimPrefix(repo, "https://api.github.com/repos/")
		owner, name, ok := strings.Cut(repo, "/")
		if !ok {
			continue
		}
		updated, _ := time.Parse(time.RFC3339, p.UpdatedAt)
		state := "open"
		if p.Draft {
			state = "draft"
		}
		body := cleanGitHubBody(p.Body)
		lines := []string{
			fmt.Sprintf("pull request #%d in %s · My pull requests", p.Number, repo),
			"State: " + state,
		}
		if body != "" {
			lines = append(lines, "", truncate(body, 4000))
		}
		summary := fmt.Sprintf("%s #%d · %s", repo, p.Number, state)
		if p.Comments > 0 {
			summary += fmt.Sprintf(" · %d comment%s", p.Comments, map[bool]string{true: "", false: "s"}[p.Comments == 1])
		}
		who := ""
		if p.User != nil {
			who = p.User.Login
		}
		out = append(out, store.InboxItem{
			ID:          fmt.Sprintf("github-%s%s.%s.%d%s", myPRPrefix, owner, name, p.Number, suffix),
			Source:      "github",
			Conn:        conn,
			Title:       truncate(p.Title, 140),
			Summary:     summary,
			Sender:      who,
			Channel:     repo,
			Folder:      "My pull requests",
			Group:       "My pull requests",
			Priority:    "low",
			ExternalID:  p.UpdatedAt,
			ExternalURL: p.HTMLURL,
			FullContent: strings.Join(lines, "\n"),
			SourceTime:  updated,
			Read:        true,
		})
	}
	return out, nil
}

// commentsURL is where an issue's or pull request's conversation lives.
func commentsURL(subjectURL string) (string, bool) {
	u := strings.Replace(subjectURL, "/pulls/", "/issues/", 1)
	if !strings.Contains(u, "/issues/") {
		return "", false
	}
	return u + "/comments", true
}

// Conversation: the issue or pull request, then its comments and reviews,
// oldest first, in the chat reader's shape.
func (g *GitHub) Conversation(ctx context.Context, threadID string) ([]SlackFullMessage, error) {
	th, err := g.thread(ctx, threadID)
	if err != nil {
		return nil, err
	}
	if th.Subject.URL == "" {
		return nil, errors.New("GitHub does not show this notification's conversation (a release or a check)")
	}
	var subject githubPost
	if _, err := g.call(ctx, http.MethodGet, th.Subject.URL, nil, &subject); err != nil {
		return nil, err
	}
	var posts []githubPost
	posts = append(posts, subject)
	if cu, ok := commentsURL(th.Subject.URL); ok {
		var cs []githubPost
		if _, err := g.call(ctx, http.MethodGet, cu+"?per_page=100", nil, &cs); err == nil {
			posts = append(posts, cs...)
		}
	}
	if strings.Contains(th.Subject.URL, "/pulls/") {
		var rs []githubPost
		if _, err := g.call(ctx, http.MethodGet, th.Subject.URL+"/reviews?per_page=100", nil, &rs); err == nil {
			for _, r := range rs {
				if r.CreatedAt == "" {
					r.CreatedAt = r.SubmittedAt
				}
				label := map[string]string{"APPROVED": "Approved", "CHANGES_REQUESTED": "Requested changes", "COMMENTED": "Reviewed"}[r.State]
				if label == "" {
					continue
				}
				if strings.TrimSpace(r.Body) != "" {
					r.Body = label + ": " + r.Body
				} else {
					r.Body = label
				}
				posts = append(posts, r)
			}
		}
	}
	sort.SliceStable(posts[1:], func(i, j int) bool { return posts[1+i].CreatedAt < posts[1+j].CreatedAt })
	out := make([]SlackFullMessage, 0, len(posts))
	for i, p := range posts {
		who := "GitHub"
		if p.User != nil {
			who = p.User.Login
		}
		text := cleanGitHubBody(p.Body)
		if i > 0 && text == "" {
			continue
		}
		if i == 0 {
			text = strings.TrimSpace("**" + subject.Title + "**\n\n" + text)
		}
		out = append(out, SlackFullMessage{
			TS:   fmt.Sprintf("%d", i),
			User: who,
			Who:  who,
			Mine: g.Me != "" && strings.EqualFold(who, g.Me),
			Text: text,
			Time: p.CreatedAt,
		})
	}
	return out, nil
}

// Comment posts a comment on the issue or pull request behind a thread.
func (g *GitHub) Comment(ctx context.Context, threadID, text string) error {
	th, err := g.thread(ctx, threadID)
	if err != nil {
		return err
	}
	cu, ok := commentsURL(th.Subject.URL)
	if !ok {
		return errors.New("only issues and pull requests can be answered from here")
	}
	_, err = g.call(ctx, http.MethodPost, cu, map[string]string{"body": text}, nil)
	return err
}

// MarkRead marks a thread read on GitHub.
func (g *GitHub) MarkRead(ctx context.Context, threadID string) error {
	if _, _, ok := myPRRef(threadID); ok {
		return nil // your own pull request: no notification to mark
	}
	_, err := g.call(ctx, http.MethodPatch, "/notifications/threads/"+url.PathEscape(threadID), nil, nil)
	return err
}

// MarkDone marks a thread done on GitHub (it leaves the notifications list).
func (g *GitHub) MarkDone(ctx context.Context, threadID string) error {
	if _, _, ok := myPRRef(threadID); ok {
		return nil // your own pull request: no notification to mark
	}
	_, err := g.call(ctx, http.MethodDelete, "/notifications/threads/"+url.PathEscape(threadID), nil, nil)
	return err
}

// changeMarker: when the notifications list last changed.
func (g *GitHub) changeMarker(ctx context.Context) (string, error) {
	var batch []githubThread
	h, err := g.call(ctx, http.MethodGet, "/notifications?all=true&per_page=1", nil, &batch)
	if err != nil {
		return "", err
	}
	m := h.Get("Last-Modified")
	if len(batch) > 0 {
		m += "|" + batch[0].ID + "|" + batch[0].UpdatedAt
	}
	return m, nil
}

// Login is the token's GitHub user.
func (g *GitHub) Login(ctx context.Context) (string, error) {
	var u struct {
		Login string `json:"login"`
	}
	if _, err := g.call(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		return "", err
	}
	if u.Login == "" {
		return "", errors.New("GitHub did not say who this token belongs to")
	}
	return u.Login, nil
}

// GitHubCLIToken is the token the GitHub CLI holds on this Mac, if it is
// installed and signed in.
func GitHubCLIToken(ctx context.Context) (string, error) {
	bin, err := exec.LookPath("gh")
	if err != nil {
		for _, p := range []string{"/opt/homebrew/bin/gh", "/usr/local/bin/gh", "/usr/bin/gh"} {
			if _, e := os.Stat(p); e == nil {
				bin, err = p, nil
				break
			}
		}
	}
	if err != nil {
		return "", errors.New("the GitHub CLI (gh) is not installed here: paste a personal access token instead")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, bin, "auth", "token").Output()
	tok := strings.TrimSpace(string(raw))
	if err != nil || tok == "" {
		return "", errors.New("the GitHub CLI is not signed in (run `gh auth login`), or paste a personal access token")
	}
	return tok, nil
}

// --- Service wiring ---

func (s *Service) githubFor(ctx context.Context, conn string) *GitHub {
	return &GitHub{HTTP: s.HTTP, Me: s.accountOf(ctx, conn), Token: func() (Tokens, error) { return LoadTokens(s.Secrets, conn) }}
}

// ConnectGitHub checks a token (or the CLI's, when token is empty), keeps
// it, and records the connection. Returns the GitHub login.
func (s *Service) ConnectGitHub(ctx context.Context, conn, token string) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		t, err := GitHubCLIToken(ctx)
		if err != nil {
			return "", err
		}
		token = t
	}
	if len(token) > 400 || strings.ContainsAny(token, " \n\t") {
		return "", errors.New("that does not look like a GitHub token")
	}
	g := &GitHub{HTTP: s.HTTP, Token: func() (Tokens, error) { return Tokens{AccessToken: token}, nil }}
	login, err := g.Login(ctx)
	if err != nil {
		return "", err
	}
	if err := SaveTokens(s.Secrets, conn, Tokens{AccessToken: token}); err != nil {
		return "", errors.New("could not save to the keychain")
	}
	s.onConnected(Connected{Source: "github", Conn: conn, Account: login, Config: map[string]string{}})
	return login, nil
}

func githubThreadID(itemID string) (id, conn string, err error) {
	base, suffix := store.SplitItemID(itemID)
	id, ok := strings.CutPrefix(base, "github-")
	if !ok || id == "" {
		return "", "", errors.New("this item is not a GitHub notification")
	}
	return id, "github" + suffix, nil
}

// GitHubConversation is the reader's view of a GitHub item.
func (s *Service) GitHubConversation(ctx context.Context, itemID string) ([]SlackFullMessage, error) {
	id, conn, err := githubThreadID(itemID)
	if err != nil {
		return nil, err
	}
	return s.githubFor(ctx, conn).Conversation(ctx, id)
}

// GitHubReply comments on the issue or pull request.
func (s *Service) GitHubReply(ctx context.Context, itemID, text string) error {
	id, conn, err := githubThreadID(itemID)
	if err != nil {
		return err
	}
	if err := s.githubFor(ctx, conn).Comment(ctx, id, text); err != nil {
		return err
	}
	go s.SyncSource(context.Background(), conn)
	return nil
}

// GitHubMark marks a thread read or done on GitHub.
func (s *Service) GitHubMark(ctx context.Context, itemID string, done bool) error {
	id, conn, err := githubThreadID(itemID)
	if err != nil {
		return err
	}
	g := s.githubFor(ctx, conn)
	if done {
		return g.MarkDone(ctx, id)
	}
	return g.MarkRead(ctx, id)
}
