package inbox

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Chats browser (Inbox v2, C1/C2): the conversations a chat account is in,
// most recently active first, each opened to its full history like Slack or
// Teams. Read live; nothing new is stored except what is opened (as the
// mail folders do), so the local copy stays the waiting list plus what you
// looked at.

// Chat is one conversation in the browser's list.
type Chat struct {
	// ItemID opens it in the reader: the same ids the inbox uses
	// ("slack-dm-<channel>", "teams-<chat>"), with the account suffix.
	ItemID string `json:"itemId"`
	Name   string `json:"name"`
	// Kind: "dm", "group", "channel" or "meeting".
	Kind     string    `json:"kind"`
	Private  bool      `json:"private,omitempty"`
	Unread   int       `json:"unread,omitempty"`
	Last     time.Time `json:"last,omitempty"`
	Preview  string    `json:"preview,omitempty"`
	LastFrom string    `json:"lastFrom,omitempty"`
	// Presence of the other person in a Slack DM (C6): "active" or "away".
	Presence string `json:"presence,omitempty"`
}

// ChatThread is a thread you are in with replies (C2).
type ChatThread struct {
	ItemID   string    `json:"itemId"`
	Channel  string    `json:"channel"`
	Title    string    `json:"title"`
	Replies  int       `json:"replies"`
	Last     time.Time `json:"last"`
	LastFrom string    `json:"lastFrom,omitempty"`
	// New: someone else wrote after your last reply.
	New bool `json:"new,omitempty"`
}

// Chats lists a chat account's conversations, recently active first.
func (s *Service) Chats(ctx context.Context, conn string, fresh bool) ([]Chat, error) {
	chatCache.Lock()
	c, ok := chatCache.m[conn]
	chatCache.Unlock()
	if ok && !fresh && time.Since(c.at) < time.Minute {
		return c.chats, nil
	}
	chats, err := s.readChats(ctx, conn)
	if err == nil {
		chatCache.Lock()
		chatCache.m[conn] = cachedChats{chats, time.Now()}
		chatCache.Unlock()
	}
	return chats, err
}

// The chat list is read a minute at a time: opening the section again, or
// switching back, is instant.
type cachedChats struct {
	chats []Chat
	at    time.Time
}

var chatCache = struct {
	sync.Mutex
	m map[string]cachedChats
}{m: map[string]cachedChats{}}

func (s *Service) readChats(ctx context.Context, conn string) ([]Chat, error) {
	switch store.ConnKind(conn) {
	case "slack":
		return s.slackFor(conn, s.slackUserID(ctx, conn)).Chats(ctx, store.ConnSuffix(conn))
	case "teams":
		suffix := store.ConnSuffix(conn)
		return s.microsoftFor("microsoft"+suffix, s.accountOf(ctx, conn)).TeamsChats(ctx, suffix)
	}
	return nil, errors.New("chats are for Slack and Teams accounts")
}

// ChatThreads lists the Slack threads you are in, newest activity first.
func (s *Service) ChatThreads(ctx context.Context, conn string) ([]ChatThread, error) {
	if store.ConnKind(conn) != "slack" {
		return nil, errors.New("threads are for Slack accounts")
	}
	return s.slackFor(conn, s.slackUserID(ctx, conn)).Threads(ctx, store.ConnSuffix(conn))
}

type slackConv struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	IsIM     bool   `json:"is_im"`
	IsMPIM   bool   `json:"is_mpim"`
	Private  bool   `json:"is_private"`
	User     string `json:"user"`
	Updated  int64  `json:"updated"`
	Archived bool   `json:"is_archived"`
}

// Chats: every conversation you are in (channels, DMs, group DMs), ordered
// by the newest message seen in search (the last few days), then by Slack's
// own "updated". The most recent get their unread count.
func (s *Slack) Chats(ctx context.Context, suffix string) ([]Chat, error) {
	toks, err := s.Token()
	if err != nil {
		return nil, err
	}
	token := toks.AccessToken
	if s.handle == "" {
		var who struct {
			User string `json:"user"`
		}
		if s.call(ctx, token, "auth.test", nil, &who) == nil {
			s.handle = who.User
		}
	}
	// The people list and recent activity are read alongside the
	// conversation pages (each takes a couple of seconds).
	names := map[string]string{}
	peopleDone := make(chan struct{})
	go func() {
		defer close(peopleDone)
		if people, err := s.ListPeople(ctx); err == nil {
			for _, p := range people {
				names[p.ID] = orStr(p.Name, p.RealName)
			}
		}
	}()
	type seen struct {
		ts, text, user string
	}
	recent := map[string]seen{}
	recentDone := make(chan struct{})
	go func() {
		defer close(recentDone)
		after := time.Now().AddDate(0, 0, -8).Format("2006-01-02")
		for page := 1; page <= 2; page++ {
			var r struct {
				Messages struct {
					Matches []struct {
						slackMessage
						Channel struct {
							ID string `json:"id"`
						} `json:"channel"`
					} `json:"matches"`
					Paging struct {
						Pages int `json:"pages"`
					} `json:"paging"`
				} `json:"messages"`
			}
			q := url.Values{"query": {"after:" + after}, "count": {"100"}, "sort": {"timestamp"}, "page": {fmt.Sprint(page)}}
			if err := s.call(ctx, token, "search.messages", q, &r); err != nil {
				return
			}
			for _, m := range r.Messages.Matches {
				if _, ok := recent[m.Channel.ID]; !ok {
					recent[m.Channel.ID] = seen{m.TS, m.Text, m.User}
				}
			}
			if page >= r.Messages.Paging.Pages {
				return
			}
		}
	}()
	var convs []slackConv
	cursor := ""
	for page := 0; page < 10; page++ {
		var r struct {
			Channels []slackConv `json:"channels"`
			Meta     struct {
				NextCursor string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		q := url.Values{"types": {"public_channel,private_channel,im,mpim"}, "limit": {"200"}, "exclude_archived": {"true"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		if err := s.call(ctx, token, "users.conversations", q, &r); err != nil {
			return nil, err
		}
		convs = append(convs, r.Channels...)
		if cursor = r.Meta.NextCursor; cursor == "" {
			break
		}
	}
	<-recentDone
	<-peopleDone
	out := make([]Chat, 0, len(convs))
	for _, c := range convs {
		ch := Chat{Private: c.Private}
		switch {
		case c.IsIM:
			ch.Kind, ch.ItemID = "dm", "slack-dm-"+c.ID+suffix
		case c.IsMPIM:
			ch.Kind, ch.ItemID, ch.Name = "group", "slack-dm-"+c.ID+suffix, strings.TrimPrefix(groupDMLabel(c.Name, s.handle), "Group: ")
		default:
			ch.Kind, ch.ItemID, ch.Name = "channel", "slack-ch-"+c.ID+suffix, "#"+c.Name
		}
		if r, ok := recent[c.ID]; ok {
			ch.Last = tsTime(r.ts)
			ch.Preview = truncate(r.text, 120)
			ch.LastFrom = r.user
		} else if c.Updated > 0 {
			ch.Last = time.UnixMilli(c.Updated).UTC()
		}
		if c.IsIM && ch.LastFrom == "" {
			ch.LastFrom = c.User // the other person; named below
		}
		out = append(out, ch)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	// The top of the list gets names, unread counts and clean previews.
	top := min(len(out), 40)
	var wg sync.WaitGroup
	sem := make(chan struct{}, 12)
	for i := 0; i < top; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			ch := &out[i]
			id := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(ch.ItemID, "slack-dm-"), "slack-ch-"), suffix)
			var info struct {
				Channel struct {
					User   string `json:"user"`
					Unread int    `json:"unread_count_display"`
				} `json:"channel"`
			}
			if s.call(ctx, token, "conversations.info", url.Values{"channel": {id}}, &info) == nil {
				ch.Unread = info.Channel.Unread
			}
			if ch.Kind == "dm" && info.Channel.User != "" {
				ch.Presence = s.presence(ctx, token, info.Channel.User)
			}
			if ch.Kind == "dm" {
				who := orStr(info.Channel.User, ch.LastFrom)
				if n, ok := names[who]; ok {
					ch.Name = n
				} else {
					ch.Name = s.name(ctx, token, who)
				}
			}
			if ch.Preview != "" {
				ch.Preview = truncate(s.clean(ctx, token, ch.Preview), 120)
			}
			if ch.LastFrom != "" {
				if ch.LastFrom == s.UserID {
					ch.LastFrom = "You"
				} else if n, ok := names[ch.LastFrom]; ok {
					ch.LastFrom = n
				} else {
					ch.LastFrom = s.name(ctx, token, ch.LastFrom)
				}
			}
		}(i)
	}
	wg.Wait()
	// Beyond the top: DMs named from one people list (a lookup each for
	// hundreds of DMs is far too slow); deactivated people stay unnamed and
	// are left out, as Slack hides them.
	kept := out[:top]
	for i := top; i < len(out); i++ {
		if out[i].Kind == "dm" {
			n, ok := names[out[i].LastFrom]
			if !ok {
				continue
			}
			out[i].Name = n
		}
		out[i].LastFrom = ""
		kept = append(kept, out[i])
	}
	out = kept
	return out, nil
}

// Threads: threads you wrote in during the last two weeks, with how many
// replies and whether someone answered after you.
func (s *Slack) Threads(ctx context.Context, suffix string) ([]ChatThread, error) {
	toks, err := s.Token()
	if err != nil {
		return nil, err
	}
	token := toks.AccessToken
	var r struct {
		Messages struct {
			Matches []struct {
				slackMessage
				Permalink string `json:"permalink"`
				Channel   struct {
					ID     string `json:"id"`
					Name   string `json:"name"`
					IsIM   bool   `json:"is_im"`
					IsMPIM bool   `json:"is_mpim"`
				} `json:"channel"`
			} `json:"matches"`
		} `json:"messages"`
	}
	after := time.Now().AddDate(0, 0, -15).Format("2006-01-02")
	if err := s.call(ctx, token, "search.messages", url.Values{"query": {"from:me after:" + after}, "count": {"100"}, "sort": {"timestamp"}}, &r); err != nil {
		return nil, err
	}
	type key struct{ ch, ts string }
	var order []key
	chName := map[string]string{}
	have := map[key]bool{}
	for _, m := range r.Messages.Matches {
		// The thread a message is in: thread_ts from the permalink (search
		// does not return it directly).
		ts := m.ThreadTS
		if ts == "" {
			if u, err := url.Parse(m.Permalink); err == nil {
				ts = u.Query().Get("thread_ts")
			}
		}
		if ts == "" || m.Channel.IsIM || m.Channel.IsMPIM {
			continue
		}
		k := key{m.Channel.ID, ts}
		if !have[k] {
			have[k] = true
			order = append(order, k)
			chName[m.Channel.ID] = "#" + m.Channel.Name
		}
	}
	if len(order) > 30 {
		order = order[:30]
	}
	out := make([]*ChatThread, len(order))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, k := range order {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, k key) {
			defer wg.Done()
			defer func() { <-sem }()
			msgs, err := s.thread(ctx, token, k.ch, k.ts)
			if err != nil || len(msgs) == 0 {
				return
			}
			last := msgs[len(msgs)-1]
			lastMine := ""
			for _, m := range msgs {
				if m.User == s.UserID {
					lastMine = m.TS
				}
			}
			t := &ChatThread{
				ItemID:  "slack-" + k.ts + "-" + k.ch + suffix,
				Channel: chName[k.ch],
				Title:   truncate(s.clean(ctx, token, msgs[0].Text), 120),
				Replies: len(msgs) - 1,
				Last:    tsTime(last.TS),
				New:     last.User != s.UserID && last.TS > lastMine,
			}
			if last.User == s.UserID {
				t.LastFrom = "You"
			} else {
				t.LastFrom = s.name(ctx, token, last.User)
			}
			out[i] = t
		}(i, k)
	}
	wg.Wait()
	var list []ChatThread
	for _, t := range out {
		if t != nil {
			list = append(list, *t)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Last.After(list[j].Last) })
	return list, nil
}

// TeamsChats: your Teams chats, newest first, with the last message.
func (m *Microsoft) TeamsChats(ctx context.Context, suffix string) ([]Chat, error) {
	var body struct {
		Value []teamsChat `json:"value"`
	}
	if err := m.get(ctx, "/me/chats", url.Values{"$top": {"50"}, "$expand": {"members,lastMessagePreview"}}, &body); err != nil {
		return nil, err
	}
	me := strings.ToLower(m.Me)
	out := make([]Chat, 0, len(body.Value))
	for _, c := range body.Value {
		ch := Chat{ItemID: "teams-" + c.ID + suffix, Name: teamsTitle(c, me), Last: c.LastUpdatedDateTime}
		switch {
		case c.ChatType == "meeting" || strings.HasPrefix(c.ID, "19:meeting_"):
			ch.Kind = "meeting"
		case c.ChatType == "oneOnOne":
			ch.Kind = "dm"
		default:
			ch.Kind = "group"
		}
		if p := c.LastMessagePreview; p != nil && !p.IsDeleted && !strings.Contains(p.Body.Content, "<systemEventMessage") {
			text := p.Body.Content
			if !strings.EqualFold(p.Body.ContentType, "text") {
				text = stripTags(text)
			}
			ch.Preview = truncate(strings.TrimSpace(text), 120)
			if !p.CreatedDateTime.IsZero() {
				ch.Last = p.CreatedDateTime
			}
			if p.From != nil && p.From.User != nil {
				ch.LastFrom = p.From.User.DisplayName
				for _, mem := range c.Members {
					if mem.UserID == p.From.User.ID && strings.EqualFold(mem.Email, me) {
						ch.LastFrom = "You"
					}
				}
			}
		}
		out = append(out, ch)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	return out, nil
}

// TeamsConversation reads a Teams chat's recent history live (C1/C5), in
// the chat reader's shape, oldest first.
func (s *Service) TeamsConversation(ctx context.Context, itemID string) ([]SlackFullMessage, error) {
	base, suffix := store.SplitItemID(itemID)
	chatID, ok := strings.CutPrefix(base, "teams-")
	if !ok || chatID == "" {
		return nil, errors.New("this item is not a Teams chat")
	}
	m := s.microsoftFor("microsoft"+suffix, s.accountOf(ctx, "teams"+suffix))
	var body struct {
		Value []struct {
			ID              string    `json:"id"`
			CreatedDateTime time.Time `json:"createdDateTime"`
			MessageType     string    `json:"messageType"`
			DeletedDateTime *string   `json:"deletedDateTime"`
			From            *struct {
				User *struct {
					ID          string `json:"id"`
					DisplayName string `json:"displayName"`
				} `json:"user"`
				Application *struct {
					DisplayName string `json:"displayName"`
				} `json:"application"`
			} `json:"from"`
			Body struct {
				Content     string `json:"content"`
				ContentType string `json:"contentType"`
			} `json:"body"`
			Attachments []struct {
				Name        string `json:"name"`
				ContentType string `json:"contentType"`
				ContentURL  string `json:"contentUrl"`
			} `json:"attachments"`
		} `json:"value"`
	}
	if err := m.get(ctx, "/me/chats/"+url.PathEscape(chatID)+"/messages", url.Values{"$top": {"50"}}, &body); err != nil {
		return nil, err
	}
	myID := ""
	var me struct {
		ID string `json:"id"`
	}
	if m.get(ctx, "/me", url.Values{"$select": {"id"}}, &me) == nil {
		myID = me.ID
	}
	out := make([]SlackFullMessage, 0, len(body.Value))
	for i := len(body.Value) - 1; i >= 0; i-- {
		msg := body.Value[i]
		if msg.MessageType != "message" || msg.DeletedDateTime != nil {
			continue
		}
		text := msg.Body.Content
		if !strings.EqualFold(msg.Body.ContentType, "text") {
			text = htmlToText(text)
		}
		text = strings.TrimSpace(text)
		fm := SlackFullMessage{TS: msg.ID, Who: "Someone", Text: text, Time: msg.CreatedDateTime.Format(time.RFC3339)}
		if msg.From != nil && msg.From.User != nil {
			fm.User, fm.Who = msg.From.User.ID, msg.From.User.DisplayName
			if myID != "" && msg.From.User.ID == myID {
				fm.Mine, fm.Who = true, "You"
			}
		} else if msg.From != nil && msg.From.Application != nil {
			fm.Who = msg.From.Application.DisplayName
		}
		for _, a := range msg.Attachments {
			if a.ContentType == "reference" && a.Name != "" {
				// A shared file lives in OneDrive/SharePoint: linked, not downloaded.
				fm.Text = strings.TrimSpace(fm.Text + "\n📎 " + a.Name + " (" + a.ContentURL + ")")
			}
		}
		if fm.Text == "" {
			continue
		}
		out = append(out, fm)
	}
	return out, nil
}

// ChatItem is a conversation from the browser as an inbox item, so the
// reader and composer work on it as on any other.
func ChatItem(conn string, c Chat) store.InboxItem {
	kind := store.ConnKind(conn)
	channel := c.Name
	folder := "Chats"
	switch c.Kind {
	case "dm":
		channel, folder = "Direct message", "Direct messages"
	case "group":
		channel = "Group: " + c.Name
	case "meeting":
		channel, folder = "Meeting: "+c.Name, "Meeting chats"
	}
	sender := c.LastFrom
	if sender == "" || sender == "You" {
		sender = c.Name
	}
	title := c.Name
	if c.Kind == "channel" {
		title = c.Name
	}
	return store.InboxItem{
		ID: c.ItemID, Source: kind, Conn: conn, Title: title, Summary: c.Preview,
		Sender: sender, Channel: channel, Folder: folder, Priority: "medium",
		Status: store.InboxDone, Read: c.Unread == 0, SourceTime: c.Last,
	}
}

// presence is "active" or "away" for a Slack user ("" when unknown).
func (s *Slack) presence(ctx context.Context, token, user string) string {
	var r struct {
		Presence string `json:"presence"`
	}
	if s.call(ctx, token, "users.getPresence", url.Values{"user": {user}}, &r) != nil {
		return ""
	}
	return r.Presence
}

// Presence of the other person in a Slack DM item (C6), for the reader.
func (s *Service) Presence(ctx context.Context, itemID string) (string, error) {
	base, suffix := store.SplitItemID(itemID)
	ch, ok := strings.CutPrefix(base, "slack-dm-")
	if !ok || !strings.HasPrefix(ch, "D") {
		return "", nil
	}
	conn := "slack" + suffix
	sl := s.slackFor(conn, s.slackUserID(ctx, conn))
	toks, err := sl.Token()
	if err != nil {
		return "", err
	}
	var info struct {
		Channel struct {
			User string `json:"user"`
		} `json:"channel"`
	}
	if err := sl.call(ctx, toks.AccessToken, "conversations.info", url.Values{"channel": {ch}}, &info); err != nil || info.Channel.User == "" {
		return "", err
	}
	return sl.presence(ctx, toks.AccessToken, info.Channel.User), nil
}
