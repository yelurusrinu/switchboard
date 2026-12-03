package inbox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Gmail: threads in the inbox that are waiting on you.
 *
 * Ported from equal-focus services/gmail.ts, fetchMessagesForQuery, with its
 * rules intact:
 *   - `in:inbox newer_than:7d`, no is:important / is:unread gate (the
 *     importance marker is unreliable and support mail is read unanswered);
 *   - one item per thread; the thread is skipped when its last message is
 *     yours (you replied last, the ball is with them);
 *   - GitHub notification mail, auto-replies, out-of-office, recall notices
 *     and bounces are skipped;
 *   - pure calendar invites are skipped unless a person wrote something
 *     real in the thread;
 *   - external id is the newest message id, so a new reply reopens it.
 * Left out for v1: drafts and "sent, awaiting their reply" follow-ups, and
 * equal-focus's per-tenant client/partner domain buckets.
 */

const gmailAPI = "https://gmail.googleapis.com/gmail/v1/users/me"

// Gmail fetches from Gmail's REST API.
type Gmail struct {
	Token func(ctx context.Context) (string, error)
	// Conn is the account ("gmail", "gmail~2"): its rate-limit wait is its own.
	Conn string
	HTTP *http.Client
	// Base overrides the API root in tests.
	Base string
	// WindowDays bounds how far back to look. Default 7.
	WindowDays int
	// Max bounds the threads read per label. Default 400.
	Max int
	// Labels to pull from (Gmail label ids). Empty means INBOX.
	Labels []string
	// LabelNames maps ids to names for the item's folder.
	LabelNames map[string]string
	// Exclude are senders left out by the person's rules, sent to Gmail as
	// -from: so the listing is not spent on mail that would be dropped
	// anyway (measured: 8,300 threads a week, nearly all from two senders
	// already left out, pushed real mail out of the newest 50).
	Exclude []string
}

type gmailHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type gmailPart struct {
	MimeType string        `json:"mimeType"`
	Filename string        `json:"filename"`
	Headers  []gmailHeader `json:"headers"`
	Body     struct {
		Data         string `json:"data"`
		AttachmentID string `json:"attachmentId"`
		Size         int    `json:"size"`
	} `json:"body"`
	Parts []gmailPart `json:"parts"`
}

type gmailMessage struct {
	ID           string    `json:"id"`
	ThreadID     string    `json:"threadId"`
	LabelIDs     []string  `json:"labelIds"`
	Snippet      string    `json:"snippet"`
	InternalDate string    `json:"internalDate"`
	Payload      gmailPart `json:"payload"`
}

func (g *Gmail) get(ctx context.Context, token, path string, q url.Values, out any) error {
	if err := gmailHold(g.limitKey()); err != nil {
		return err
	}
	base := g.Base
	if base == "" {
		base = gmailAPI
	}
	u := base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	hc := g.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		return gmailLimited(g.limitKey(), res)
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Gmail %s: HTTP %d", path, res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func (g *Gmail) limitKey() string {
	if g.Conn != "" {
		return g.Conn + "|" + g.Base
	}
	return "gmail|" + g.Base
}

// Fetch returns the threads waiting on you. Complete is true when the whole
// window was read, so absent items can be treated as answered.
func (g *Gmail) Fetch(ctx context.Context) (items []store.InboxItem, complete bool, err error) {
	token, err := g.Token(ctx)
	if err != nil {
		return nil, false, err
	}
	days, max := g.WindowDays, g.Max
	if days <= 0 {
		days = 7
	}
	if max <= 0 {
		max = 400
	}
	labels := g.Labels
	if len(labels) == 0 {
		labels = []string{"INBOX"}
	}
	complete = true
	seen := map[string]bool{}
	history := map[string]string{}
	cache := gmailThreadCache(g.limitKey())
	// One pass per chosen label; a thread in two chosen labels is listed once,
	// under the first (the inbox when it is one of them).
	for _, label := range labels {
		query := fmt.Sprintf("newer_than:%dd", days)
		for _, ex := range g.Exclude {
			query += " -from:" + ex
		}
		// Pages until the window is read or the budget is spent: threads,
		// not messages (one per conversation), so nothing waiting is cut
		// off by a busy thread. complete stays true only if every page was read.
		var ids []string
		page := ""
		for len(ids) < max {
			var list struct {
				Threads []struct {
					ID        string `json:"id"`
					HistoryID string `json:"historyId"`
				} `json:"threads"`
				NextPageToken string `json:"nextPageToken"`
			}
			q := url.Values{"q": {query}, "labelIds": {label}, "maxResults": {strconv.Itoa(min(max-len(ids), 500))}}
			if page != "" {
				q.Set("pageToken", page)
			}
			if err := g.get(ctx, token, "/threads", q, &list); err != nil {
				return items, false, err
			}
			for _, th := range list.Threads {
				ids = append(ids, th.ID)
				history[th.ID] = th.HistoryID
			}
			page = list.NextPageToken
			if page == "" {
				break
			}
		}
		if page != "" {
			complete = false
		}
		folder := g.LabelNames[label]
		if folder == "" {
			folder = labelDisplay(label)
		}
		var todo []string
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				todo = append(todo, id)
			}
		}
		// Eight at a time: Gmail allows it easily, and a few hundred threads
		// read one by one took most of a minute.
		got := make([]*store.InboxItem, len(todo))
		var wg sync.WaitGroup
		sem := make(chan struct{}, 8)
		for i, id := range todo {
			wg.Add(1)
			sem <- struct{}{}
			go func(i int, id string) {
				defer wg.Done()
				defer func() { <-sem }()
				// Unchanged since the last sync (same history id): the item
				// built then, without reading the thread again. Gmail's
				// per-user limit was being spent re-reading the same
				// hundreds of threads every five minutes.
				if c, ok := cache.get(id, history[id]); ok {
					if c.ok {
						item := c.item
						item.Folder = folder
						got[i] = &item
					}
					return
				}
				var thread struct {
					Messages []gmailMessage `json:"messages"`
				}
				if err := g.get(ctx, token, "/threads/"+id, url.Values{"format": {"full"}}, &thread); err != nil || len(thread.Messages) == 0 {
					return
				}
				item, ok := gmailItem(thread.Messages)
				cache.put(id, history[id], item, ok)
				if ok {
					item.Folder = folder
					got[i] = &item
				}
			}(i, id)
		}
		wg.Wait()
		for _, it := range got {
			if it != nil {
				items = append(items, *it)
			}
		}
	}
	return items, complete, nil
}

// labelDisplay names Gmail's system labels as Gmail shows them.
func labelDisplay(id string) string {
	switch id {
	case "INBOX":
		return "Inbox"
	case "IMPORTANT":
		return "Important"
	case "STARRED":
		return "Starred"
	case "CATEGORY_PERSONAL":
		return "Primary"
	case "CATEGORY_UPDATES":
		return "Updates"
	case "CATEGORY_FORUMS":
		return "Forums"
	case "CATEGORY_PROMOTIONS":
		return "Promotions"
	case "CATEGORY_SOCIAL":
		return "Social"
	}
	return id
}

// GmailLabel is one label a person can choose to sync.
type GmailLabel struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	System bool   `json:"system"`
	Unread int    `json:"unread"`
}

// Labels lists the account's labels: the useful system ones, then the person's own.
func (g *Gmail) ListLabels(ctx context.Context) ([]GmailLabel, error) {
	token, err := g.Token(ctx)
	if err != nil {
		return nil, err
	}
	var r struct {
		Labels []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"labels"`
	}
	if err := g.get(ctx, token, "/labels", nil, &r); err != nil {
		return nil, err
	}
	useful := map[string]int{"INBOX": 0, "IMPORTANT": 1, "STARRED": 2, "CATEGORY_PERSONAL": 3, "CATEGORY_UPDATES": 4, "CATEGORY_FORUMS": 5}
	var system, user []GmailLabel
	for _, l := range r.Labels {
		if l.Type == "system" {
			if _, ok := useful[l.ID]; ok {
				system = append(system, GmailLabel{ID: l.ID, Name: labelDisplay(l.ID), System: true})
			}
			continue
		}
		user = append(user, GmailLabel{ID: l.ID, Name: l.Name})
	}
	sort.Slice(system, func(i, j int) bool { return useful[system[i].ID] < useful[system[j].ID] })
	sort.Slice(user, func(i, j int) bool { return strings.ToLower(user[i].Name) < strings.ToLower(user[j].Name) })
	return append(system, user...), nil
}

var gmailSkipSubject = regexp.MustCompile(`(?i)^(Automatic reply:|Out of Office|Recall:|Undeliverable:)`)

// gmailItem turns a thread into an item, or reports that it is not waiting on you.
func gmailItem(all []gmailMessage) (store.InboxItem, bool) {
	// An unsent draft is not part of the conversation yet: it does not count
	// as your reply (the ball is still with you) and is not "the latest
	// message". The reader shows it separately, marked Draft.
	var msgs []gmailMessage
	hasDraft := false
	for _, m := range all {
		if hasLabel(m, "DRAFT") {
			hasDraft = true
			continue
		}
		msgs = append(msgs, m)
	}
	if len(msgs) == 0 {
		return store.InboxItem{}, false
	}
	first, latest := msgs[0], msgs[len(msgs)-1]
	from := header(first, "From")
	if strings.Contains(from, "notifications@github.com") {
		return store.InboxItem{}, false
	}
	subject := header(first, "Subject")
	if subject == "" {
		subject = "(No subject)"
	}
	if gmailSkipSubject.MatchString(subject) {
		return store.InboxItem{}, false
	}
	if isCalendarInviteOnly(msgs) {
		return store.InboxItem{}, false
	}
	latestFrom := header(latest, "From")
	if latestFrom == "" {
		latestFrom = from
	}
	var content []string
	for _, m := range msgs {
		body := strings.TrimSpace(textBody(m.Payload))
		if len(body) > 2000 {
			body = body[:2000]
		}
		lines := []string{"From: " + header(m, "From")}
		if to := header(m, "To"); to != "" {
			lines = append(lines, "To: "+to)
		}
		if cc := header(m, "Cc"); cc != "" {
			lines = append(lines, "Cc: "+cc)
		}
		content = append(content, fmt.Sprintf("--- %s ---\n%s\n\n%s", header(m, "Date"), strings.Join(lines, "\n"), body))
	}
	when := messageTime(latest)
	priority := "medium"
	if hasLabel(latest, "IMPORTANT") {
		priority = "high"
	}
	return store.InboxItem{
		ID:          "gmail-thread-" + first.ThreadID,
		Source:      "gmail",
		Title:       subject,
		Summary:     htmlUnescape(latest.Snippet),
		Sender:      displayName(latestFrom),
		Channel:     threadCount(len(msgs)),
		Priority:    priority,
		Group:       "Needs Reply",
		ExternalID:  latest.ID,
		ExternalURL: "https://mail.google.com/mail/u/0/#all/" + first.ThreadID,
		FullContent: strings.Join(content, "\n\n"),
		SourceTime:  when,
		// You replied last: the ball is with them. Still returned, so the
		// store can move the item to done even on a partial sync.
		Answered: hasLabel(latest, "SENT"),
		HasDraft: hasDraft,
	}, true
}

func threadCount(n int) string {
	if n <= 1 {
		return ""
	}
	return fmt.Sprintf("%d messages", n)
}

func header(m gmailMessage, name string) string {
	for _, h := range m.Payload.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

func hasLabel(m gmailMessage, label string) bool {
	for _, l := range m.LabelIDs {
		if l == label {
			return true
		}
	}
	return false
}

func messageTime(m gmailMessage) time.Time {
	if ms, err := strconv.ParseInt(m.InternalDate, 10, 64); err == nil && ms > 0 {
		return time.UnixMilli(ms).UTC()
	}
	if t, err := mail.ParseDate(header(m, "Date")); err == nil {
		return t.UTC()
	}
	return time.Now().UTC()
}

// displayName turns `Jane Doe <jane@x.com>` into `Jane Doe`.
func displayName(from string) string {
	if a, err := mail.ParseAddress(from); err == nil {
		if a.Name != "" {
			return a.Name
		}
		return a.Address
	}
	return strings.Trim(from, `" `)
}

func decodeB64URL(s string) string {
	b, err := base64.URLEncoding.DecodeString(s)
	if err != nil {
		b, err = base64.RawURLEncoding.DecodeString(s)
		if err != nil {
			return ""
		}
	}
	return string(b)
}

var tagRE = regexp.MustCompile(`(?s)<style.*?</style>|<script.*?</script>|<[^>]+>`)

// textBody prefers text/plain, falling back to stripped HTML (equal-focus extractTextBody).
func textBody(p gmailPart) string {
	if p.MimeType == "text/plain" && p.Body.Data != "" {
		return decodeB64URL(p.Body.Data)
	}
	for _, c := range p.Parts {
		if t := textBody(c); t != "" && c.MimeType != "text/html" {
			return t
		}
	}
	if p.MimeType == "text/html" && p.Body.Data != "" {
		return stripTags(decodeB64URL(p.Body.Data))
	}
	for _, c := range p.Parts {
		if t := textBody(c); t != "" {
			return t
		}
	}
	return ""
}

func hasCalendarPart(p gmailPart) bool {
	if p.MimeType == "text/calendar" || p.MimeType == "application/ics" {
		return true
	}
	for _, c := range p.Parts {
		if hasCalendarPart(c) {
			return true
		}
	}
	return false
}

var meetingBoilerplate = regexp.MustCompile(`(?i)(https?://\S*(zoom\.us|meet\.google\.com|teams\.microsoft\.com|teams\.live\.com)\S*|join (the )?(zoom|google meet|microsoft teams) meeting|meeting id:?\s*[\d\s]+|passcode:?\s*\S+|dial[- ]in.*|invitation from google calendar.*|you are receiving this.*)`)

// isCalendarInviteOnly: a calendar invite with no real human reply (equal-focus rule: >120 chars of content).
func isCalendarInviteOnly(msgs []gmailMessage) bool {
	invite := false
	for _, m := range msgs {
		if strings.Contains(header(m, "From"), "calendar-notification@google.com") || hasCalendarPart(m.Payload) {
			invite = true
		}
	}
	if !invite {
		return false
	}
	for _, m := range msgs {
		if hasCalendarPart(m.Payload) {
			continue
		}
		real := strings.TrimSpace(meetingBoilerplate.ReplaceAllString(textBody(m.Payload), ""))
		if len(real) > 120 {
			return false
		}
	}
	return true
}

func htmlUnescape(s string) string {
	r := strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&nbsp;", " ")
	return strings.Join(strings.Fields(r.Replace(s)), " ")
}

// ModifyThread adds and removes labels on a thread (archive is removing
// INBOX; back to the inbox is adding it).
func (g *Gmail) ModifyThread(ctx context.Context, threadID string, add, remove []string) error {
	token, err := g.Token(ctx)
	if err != nil {
		return err
	}
	body := map[string][]string{"addLabelIds": add, "removeLabelIds": remove}
	var out map[string]any
	return g.do(ctx, token, http.MethodPost, "/threads/"+threadID+"/modify", body, &out)
}

// MarkGmailRead removes the UNREAD label from a thread (equal-focus markGmailAsRead).
func (g *Gmail) MarkRead(ctx context.Context, threadID string) error {
	token, err := g.Token(ctx)
	if err != nil {
		return err
	}
	base := g.Base
	if base == "" {
		base = gmailAPI
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/threads/"+threadID+"/modify",
		strings.NewReader(`{"removeLabelIds":["UNREAD"]}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	hc := g.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	if err := gmailHold(g.limitKey()); err != nil {
		return err
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	if res.StatusCode == http.StatusTooManyRequests {
		defer res.Body.Close()
		return gmailLimited(g.limitKey(), res)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Gmail modify: HTTP %d", res.StatusCode)
	}
	return nil
}

/**
 * The full thread, fetched when an item is opened (equal-focus's drawer
 * does the same: bodies are read on open, not stored on sync). The stored
 * content is a 2000-character plain-text digest for search, the assistant and
 * agents; this is what a person reads, with the sender's HTML intact.
 */

// GmailFullMessage is one message as the reader shows it.
type GmailFullMessage struct {
	ID          string            `json:"id"`
	From        string            `json:"from"`
	To          string            `json:"to,omitempty"`
	Cc          string            `json:"cc,omitempty"`
	Date        string            `json:"date"`
	HTML        string            `json:"html,omitempty"`
	Text        string            `json:"text,omitempty"`
	Attachments []GmailAttachment `json:"attachments,omitempty"`
	Sent        bool              `json:"sent"`
	// Draft: saved in Gmail, not sent. Shown marked, never as a sent reply.
	Draft bool `json:"draft,omitempty"`
	// Unsubscribe: how to leave this mailing list, if the sender says
	// (List-Unsubscribe); OneClick when it supports RFC 8058.
	Unsubscribe *Unsubscribe `json:"unsubscribe,omitempty"`
	// Invite: this message is a meeting request (Outlook), with the answer already given.
	Invite *Invite `json:"invite,omitempty"`
}

// Invite is a meeting request in the reader: what you have answered so far ("none", "accepted", "tentative", "declined"), and whether
// the organizer has cancelled it (then there is nothing to answer).
type Invite struct {
	Response  string `json:"response"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

// Unsubscribe is a mailing list's own way out.
type Unsubscribe struct {
	URL      string `json:"url,omitempty"`
	Mailto   string `json:"mailto,omitempty"`
	OneClick bool   `json:"oneClick,omitempty"`
}

// parseUnsubscribe reads List-Unsubscribe and List-Unsubscribe-Post. Only
// https links and mailto addresses are kept.
func parseUnsubscribe(list, post string) *Unsubscribe {
	if strings.TrimSpace(list) == "" {
		return nil
	}
	u := &Unsubscribe{}
	for _, part := range strings.Split(list, ",") {
		v := strings.Trim(strings.TrimSpace(part), "<>")
		switch {
		case strings.HasPrefix(strings.ToLower(v), "https://") && u.URL == "":
			u.URL = v
		case strings.HasPrefix(strings.ToLower(v), "mailto:") && u.Mailto == "":
			u.Mailto = v[len("mailto:"):]
		}
	}
	if u.URL == "" && u.Mailto == "" {
		return nil
	}
	u.OneClick = u.URL != "" && strings.Contains(strings.ToLower(post), "list-unsubscribe=one-click")
	return u
}

// GmailAttachment is a file on a message, downloadable through the Manager.
type GmailAttachment struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Mimetype string `json:"mimetype"`
	Size     int    `json:"size"`
	// ContentID is set for images the HTML shows inline (cid:...).
	ContentID string `json:"contentId,omitempty"`
	// Inline: the part says Content-Disposition inline (a picture in the
	// body, not a file). Outlook gives real attachments a Content-ID too,
	// so a Content-ID alone does not make one inline.
	Inline bool `json:"inline,omitempty"`
}

// IsFile is whether the part is a file the person would expect to travel
// with the mail (forwarded, offered on reply), rather than a picture the
// HTML shows: an attachment by disposition, or anything not shown via cid:.
func (a GmailAttachment) IsFile(html string) bool {
	if a.ContentID == "" || !strings.HasPrefix(a.Mimetype, "image/") {
		return true
	}
	if a.Inline {
		return false
	}
	return !strings.Contains(html, "cid:"+a.ContentID)
}

// Thread reads every message in a thread with its HTML and plain-text parts.
func (g *Gmail) Thread(ctx context.Context, threadID string) ([]GmailFullMessage, error) {
	token, err := g.Token(ctx)
	if err != nil {
		return nil, err
	}
	var thread struct {
		Messages []gmailMessage `json:"messages"`
	}
	if err := g.get(ctx, token, "/threads/"+threadID, url.Values{"format": {"full"}}, &thread); err != nil {
		return nil, err
	}
	out := make([]GmailFullMessage, 0, len(thread.Messages))
	for _, m := range thread.Messages {
		var html, text string
		var attachments []GmailAttachment
		walkParts(m.Payload, &html, &text, &attachments)
		out = append(out, GmailFullMessage{
			ID: m.ID, From: header(m, "From"), To: header(m, "To"), Cc: header(m, "Cc"),
			Unsubscribe: parseUnsubscribe(header(m, "List-Unsubscribe"), header(m, "List-Unsubscribe-Post")),
			Date:        messageTime(m).Format(time.RFC3339), HTML: html, Text: text,
			Attachments: attachments, Sent: hasLabel(m, "SENT") && !hasLabel(m, "DRAFT"), Draft: hasLabel(m, "DRAFT"),
		})
	}
	return out, nil
}

// walkParts collects the HTML and text bodies and every attachment. The file
// name is the part's own "filename" field: Content-Disposition carries size
// and dates after it, which a naive parse took as part of the name.
func walkParts(p gmailPart, html, text *string, attachments *[]GmailAttachment) {
	switch {
	case p.Filename != "" && p.Body.AttachmentID != "":
		cid, inline := "", false
		for _, h := range p.Headers {
			if strings.EqualFold(h.Name, "Content-ID") {
				cid = strings.Trim(h.Value, "<> ")
			}
			if strings.EqualFold(h.Name, "Content-Disposition") {
				inline = strings.HasPrefix(strings.ToLower(strings.TrimSpace(h.Value)), "inline")
			}
		}
		*attachments = append(*attachments, GmailAttachment{ID: p.Body.AttachmentID, Name: p.Filename, Mimetype: p.MimeType, Size: p.Body.Size, ContentID: cid, Inline: inline})
	case p.MimeType == "text/html" && p.Body.Data != "" && *html == "":
		*html = decodeB64URL(p.Body.Data)
	case p.MimeType == "text/plain" && p.Body.Data != "" && *text == "":
		*text = decodeB64URL(p.Body.Data)
	}
	for _, c := range p.Parts {
		walkParts(c, html, text, attachments)
	}
}

// Attachment downloads one attachment's bytes.
func (g *Gmail) Attachment(ctx context.Context, messageID, attachmentID string) ([]byte, error) {
	token, err := g.Token(ctx)
	if err != nil {
		return nil, err
	}
	var r struct {
		Data string `json:"data"`
	}
	if err := g.get(ctx, token, "/messages/"+url.PathEscape(messageID)+"/attachments/"+url.PathEscape(attachmentID), nil, &r); err != nil {
		return nil, err
	}
	b, err := base64.URLEncoding.DecodeString(r.Data)
	if err != nil {
		b, err = base64.RawURLEncoding.DecodeString(r.Data)
	}
	return b, err
}
