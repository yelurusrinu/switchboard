package inbox

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Folders and labels (Inbox v2, B2): any mailbox folder browsed live, a page
// at a time, newest first. Only headers and the preview are read for the
// list; the reader opens the thread in full as it does for the inbox.

// Mailbox is one folder or label a person can open.
type Mailbox struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	System bool   `json:"system,omitempty"`
}

// MailboxPage is one page of a folder: items (not yet stored) and the
// token for the next page ("" at the end).
type MailboxPage struct {
	Items []store.InboxItem `json:"items"`
	Next  string            `json:"next,omitempty"`
}

// gmailBoxes are Gmail's own places, in Gmail's order. ARCHIVE is not a
// label: it is mail in no inbox, spam or trash.
var gmailBoxes = []Mailbox{
	{ID: "STARRED", Name: "Starred", System: true},
	{ID: "SENT", Name: "Sent", System: true},
	{ID: "DRAFT", Name: "Drafts", System: true},
	{ID: "ARCHIVE", Name: "All mail", System: true},
	{ID: "SPAM", Name: "Spam", System: true},
	{ID: "TRASH", Name: "Trash", System: true},
}

// Mailboxes lists an account's folders: the system ones, then its own
// labels (Gmail) or folders (Outlook).
func (s *Service) Mailboxes(ctx context.Context, conn string) ([]Mailbox, error) {
	switch store.ConnKind(conn) {
	case "gmail":
		out := append([]Mailbox{}, gmailBoxes...)
		labels, err := s.gmailFor(conn).ListLabels(ctx)
		if err != nil {
			return out, err
		}
		for _, l := range labels {
			if !l.System {
				out = append(out, Mailbox{ID: l.ID, Name: l.Name})
			}
		}
		return out, nil
	case "outlook":
		m := s.microsoftFor("microsoft"+store.ConnSuffix(conn), s.accountOf(ctx, conn))
		var r struct {
			Value []struct {
				ID          string `json:"id"`
				DisplayName string `json:"displayName"`
				Total       int    `json:"totalItemCount"`
			} `json:"value"`
		}
		if err := m.get(ctx, "/me/mailFolders", url.Values{"$top": {"100"}, "$select": {"id,displayName,totalItemCount"}}, &r); err != nil {
			return nil, err
		}
		// Well-known folders first, by their usual names; Inbox is already in the rail.
		order := map[string]int{"Sent Items": 1, "Drafts": 2, "Archive": 3, "Junk Email": 4, "Deleted Items": 5}
		out := []Mailbox{{ID: "flagged", Name: "Flagged", System: true}}
		var own []Mailbox
		for _, f := range r.Value {
			if f.DisplayName == "Inbox" || f.DisplayName == "Outbox" || f.DisplayName == "Conversation History" || f.DisplayName == "Sync Issues" {
				continue
			}
			if _, ok := order[f.DisplayName]; ok {
				out = append(out, Mailbox{ID: f.ID, Name: f.DisplayName, System: true})
			} else {
				own = append(own, Mailbox{ID: f.ID, Name: f.DisplayName})
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return order[out[i].Name] < order[out[j].Name] })
		sort.Slice(own, func(i, j int) bool { return strings.ToLower(own[i].Name) < strings.ToLower(own[j].Name) })
		return append(out, own...), nil
	case "github":
		return []Mailbox{{ID: "mine", Name: "My pull requests", System: true}}, nil
	}
	return nil, errors.New("folders are for Gmail and Outlook accounts")
}

// MailboxList reads one page of a folder.
func (s *Service) MailboxList(ctx context.Context, conn, box, page string) (MailboxPage, error) {
	if box == "" || strings.ContainsAny(box, "/?#") {
		return MailboxPage{}, errors.New("bad folder")
	}
	switch store.ConnKind(conn) {
	case "gmail":
		return s.gmailMailbox(ctx, conn, box, page)
	case "outlook":
		return s.outlookMailbox(ctx, conn, box, page)
	case "github":
		if box != "mine" {
			return MailboxPage{}, errors.New("no such GitHub list")
		}
		n := 1
		if page != "" {
			fmt.Sscan(page, &n)
		}
		items, err := s.githubFor(ctx, conn).MyPullRequestsPage(ctx, conn, n)
		out := MailboxPage{Items: items}
		// A full page: there may be more (GitHub's search pages by 50).
		if err == nil && len(items) == 50 {
			out.Next = fmt.Sprint(n + 1)
		}
		return out, err
	}
	return MailboxPage{}, errors.New("folders are for Gmail and Outlook accounts")
}

func (s *Service) gmailMailbox(ctx context.Context, conn, box, page string) (MailboxPage, error) {
	g := s.gmailFor(conn)
	token, err := g.Token(ctx)
	if err != nil {
		return MailboxPage{}, err
	}
	q := url.Values{"maxResults": {"40"}}
	switch box {
	case "ARCHIVE":
		q.Set("q", "-in:inbox -in:spam -in:trash -in:draft")
	case "SPAM", "TRASH":
		q.Set("labelIds", box)
		q.Set("includeSpamTrash", "true")
	default:
		q.Set("labelIds", box)
	}
	if page != "" {
		q.Set("pageToken", page)
	}
	var list struct {
		Threads []struct {
			ID        string `json:"id"`
			HistoryID string `json:"historyId"`
		} `json:"threads"`
		NextPageToken string `json:"nextPageToken"`
	}
	if err := g.get(ctx, token, "/threads", q, &list); err != nil {
		return MailboxPage{}, err
	}
	got := make([]*store.InboxItem, len(list.Threads))
	// A thread whose history id has not moved has not changed: its row is
	// kept from the last time this folder was opened (one list call instead
	// of 41 when nothing changed).
	cache := gmailBrowseCache(conn)
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	suffix := store.ConnSuffix(conn)
	me := strings.ToLower(s.accountOf(ctx, conn))
	for i, th := range list.Threads {
		if it, ok := cache.get(th.ID, th.HistoryID); ok {
			got[i] = &it
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, id, history string) {
			defer wg.Done()
			defer func() { <-sem }()
			var thread struct {
				Messages []gmailMessage `json:"messages"`
			}
			mq := url.Values{"format": {"metadata"}, "metadataHeaders": {"From", "To", "Subject", "Date"}}
			if err := g.get(ctx, token, "/threads/"+id, mq, &thread); err != nil || len(thread.Messages) == 0 {
				return
			}
			it := gmailBrowseItem(thread.Messages)
			// Your own message last (Sent, Drafts): named by who it went to, as Gmail does.
			if last := thread.Messages[len(thread.Messages)-1]; me != "" && strings.Contains(strings.ToLower(header(last, "From")), me) {
				if to := header(last, "To"); to != "" {
					it.Sender = "To: " + displayName(strings.Split(to, ",")[0])
				}
			}
			it.ID += suffix
			it.Conn = conn
			got[i] = &it
			cache.put(id, history, it)
		}(i, th.ID, th.HistoryID)
	}
	wg.Wait()
	out := MailboxPage{Next: list.NextPageToken}
	for _, it := range got {
		if it != nil {
			out.Items = append(out.Items, *it)
		}
	}
	return out, nil
}

// gmailBrowseItem is a thread as a folder lists it: every thread, drafts and
// notifications included (unlike the waiting list's rules).
func gmailBrowseItem(msgs []gmailMessage) store.InboxItem {
	first, latest := msgs[0], msgs[len(msgs)-1]
	subject := header(first, "Subject")
	if subject == "" {
		subject = "(No subject)"
	}
	starred, unread := false, false
	for _, m := range msgs {
		starred = starred || hasLabel(m, "STARRED")
		unread = unread || hasLabel(m, "UNREAD")
	}
	return store.InboxItem{
		ID:          "gmail-thread-" + first.ThreadID,
		Source:      "gmail",
		Title:       subject,
		Summary:     htmlUnescape(latest.Snippet),
		Sender:      displayName(header(latest, "From")),
		Channel:     threadCount(len(msgs)),
		Priority:    "medium",
		Status:      store.InboxDone,
		Read:        !unread,
		ExternalID:  latest.ID,
		ExternalURL: "https://mail.google.com/mail/u/0/#all/" + first.ThreadID,
		SourceTime:  messageTime(latest),
		HasDraft:    hasLabel(latest, "DRAFT"),
		Starred:     starred,
	}
}

func (s *Service) outlookMailbox(ctx context.Context, conn, box, page string) (MailboxPage, error) {
	m := s.microsoftFor("microsoft"+store.ConnSuffix(conn), s.accountOf(ctx, conn))
	sel := "id,conversationId,subject,bodyPreview,isRead,isDraft,receivedDateTime,webLink,from,toRecipients,flag"
	me := strings.ToLower(s.accountOf(ctx, conn))
	path := "/me/mailFolders/" + url.PathEscape(box) + "/messages"
	q := url.Values{"$top": {"40"}, "$orderby": {"receivedDateTime desc"}, "$select": {sel}}
	if box == "flagged" {
		path = "/me/messages"
		q = url.Values{"$top": {"40"}, "$filter": {"flag/flagStatus eq 'flagged'"}, "$select": {sel}}
	}
	if page != "" {
		// The next page is Graph's own link; only its query is taken, on the same path.
		u, err := url.Parse(page)
		if err != nil || !strings.HasPrefix(u.Path, "/v1.0/me/") {
			return MailboxPage{}, errors.New("bad page")
		}
		path, q = strings.TrimPrefix(u.Path, "/v1.0"), u.Query()
	}
	var body struct {
		Value []struct {
			graphMessage
			Flag struct {
				FlagStatus string `json:"flagStatus"`
			} `json:"flag"`
		} `json:"value"`
		Next string `json:"@odata.nextLink"`
	}
	if err := m.get(ctx, path, q, &body); err != nil {
		return MailboxPage{}, err
	}
	out := MailboxPage{Next: body.Next}
	seen := map[string]bool{}
	suffix := store.ConnSuffix(conn)
	for _, msg := range body.Value {
		// Newest first: the first message of a conversation on the page stands for it.
		if seen[msg.ConversationID] {
			continue
		}
		seen[msg.ConversationID] = true
		sender := msg.From.EmailAddress.Name
		if sender == "" {
			sender = msg.From.EmailAddress.Address
		}
		if me != "" && (strings.EqualFold(msg.From.EmailAddress.Address, me) || strings.HasPrefix(msg.From.EmailAddress.Address, "/O=")) && len(msg.To) > 0 {
			to := msg.To[0].EmailAddress.Name
			if to == "" {
				to = msg.To[0].EmailAddress.Address
			}
			sender = "To: " + to
		}
		subject := strings.TrimSpace(msg.Subject)
		if subject == "" {
			subject = "(No subject)"
		}
		out.Items = append(out.Items, store.InboxItem{
			ID:          "outlook-conv-" + msg.ConversationID + suffix,
			Source:      "outlook",
			Conn:        conn,
			Title:       subject,
			Summary:     strings.TrimSpace(msg.BodyPreview),
			Sender:      sender,
			Priority:    "medium",
			Status:      store.InboxDone,
			Read:        msg.IsRead,
			ExternalID:  msg.ID,
			ExternalURL: msg.WebLink,
			SourceTime:  msg.ReceivedDateTime,
			HasDraft:    msg.IsDraft,
			Starred:     msg.Flag.FlagStatus == "flagged",
		})
	}
	return out, nil
}

// browseCache keeps, per account, each browsed thread's row and the history
// id it was read at (a folder opened again re-reads only what changed).
type browseCache struct {
	mu sync.Mutex
	m  map[string]browseCached
}

type browseCached struct {
	history string
	item    store.InboxItem
}

var browseCaches sync.Map // conn → *browseCache

func gmailBrowseCache(conn string) *browseCache {
	v, _ := browseCaches.LoadOrStore(conn, &browseCache{m: map[string]browseCached{}})
	return v.(*browseCache)
}

func (c *browseCache) get(id, history string) (store.InboxItem, bool) {
	if history == "" {
		return store.InboxItem{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[id]
	return v.item, ok && v.history == history
}

func (c *browseCache) put(id, history string, it store.InboxItem) {
	if history == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Bounded: a few thousand rows across every folder opened.
	if len(c.m) > 5000 {
		c.m = map[string]browseCached{}
	}
	c.m[id] = browseCached{history: history, item: it}
}

// FolderCount is a folder's size as its service reports it.
type FolderCount struct {
	Total  int `json:"total"`
	Unread int `json:"unread"`
}

// FolderCounts reads the given folders' totals and unread counts (Gmail:
// one call per label; Outlook: one per folder). Missing ones are left out.
func (s *Service) FolderCounts(ctx context.Context, conn string, ids []string) (map[string]FolderCount, error) {
	out := map[string]FolderCount{}
	switch store.ConnKind(conn) {
	case "gmail":
		g := s.gmailFor(conn)
		token, err := g.Token(ctx)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if id == "" || strings.ContainsAny(id, "/?#") {
				continue
			}
			var l struct {
				ThreadsTotal  int `json:"threadsTotal"`
				ThreadsUnread int `json:"threadsUnread"`
			}
			if err := g.get(ctx, token, "/labels/"+url.PathEscape(id), nil, &l); err != nil {
				if isGmailWait(err) {
					return out, err
				}
				continue
			}
			out[id] = FolderCount{Total: l.ThreadsTotal, Unread: l.ThreadsUnread}
		}
	case "outlook":
		m := s.microsoftFor("microsoft"+store.ConnSuffix(conn), s.accountOf(ctx, conn))
		for _, id := range ids {
			if id == "" || strings.ContainsAny(id, "/?#") {
				continue
			}
			var f struct {
				Total  int `json:"totalItemCount"`
				Unread int `json:"unreadItemCount"`
			}
			if err := m.get(ctx, "/me/mailFolders/"+url.PathEscape(id), url.Values{"$select": {"totalItemCount,unreadItemCount"}}, &f); err != nil {
				continue
			}
			out[id] = FolderCount{Total: f.Total, Unread: f.Unread}
		}
	default:
		return nil, errors.New("counts are for Gmail and Outlook folders")
	}
	return out, nil
}

func isGmailWait(err error) bool {
	var w ErrGmailWait
	return errors.As(err, &w)
}
