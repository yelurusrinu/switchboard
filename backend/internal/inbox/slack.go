package inbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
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
 * Slack: DMs and @-mentions waiting on you.
 *
 * Ported from equal-focus services/slack.ts, fetchSlackItems, with its two
 * legs and rules intact (needs the user token, xoxp):
 *
 *   Leg 1, DMs: every DM (conversations.list types=im), and a DM is waiting
 *   when the other person sent the newest non-bot message in the window and
 *   you have not reacted to it. One item per DM, id `slack-dm-<channel>`.
 *
 *   Leg 2, mentions: `search.messages <@you> after:<date>` across every
 *   channel you can see, up to 5 pages. A mention is waiting unless you
 *   replied later in the thread or reacted to it (hasUserRespondedAfter,
 *   including Slack's quirk of returning only the reply when asked for a
 *   reply's ts). One item per thread, id `slack-<rootTs>-<channel>`.
 *
 * Bots and automation are ignored (equal-focus's isBotOrAutomation).
 * External id is the newest activity ts, so a new reply reopens the item.
 */

// Slack fetches from Slack's Web API.
type Slack struct {
	Token func() (Tokens, error)
	// UserID is your Slack user id (from the connect).
	UserID string
	HTTP   *http.Client
	Base   string
	// WindowDays bounds how far back to look. Default 7.
	WindowDays int
	// NoDMs / NoMentions switch those legs off.
	NoDMs, NoMentions bool
	handle            string // yours, from auth.test (set by Fetch)
	// NoGroupMentions leaves out @here / @channel / @everyone from channels you
	// are in (on by default, since those ask everyone, you included).
	NoGroupMentions bool
	// Channels to watch for any unanswered message, not only mentions.
	Channels []string
	// ChannelNames maps watched channel ids to names.
	ChannelNames map[string]string

	mu    sync.Mutex
	names map[string]string
}

type slackReaction struct {
	Name  string   `json:"name"`
	Users []string `json:"users"`
}

type slackMessage struct {
	User       string          `json:"user"`
	Text       string          `json:"text"`
	TS         string          `json:"ts"`
	ThreadTS   string          `json:"thread_ts"`
	BotID      string          `json:"bot_id"`
	Subtype    string          `json:"subtype"`
	ReplyCount int             `json:"reply_count"`
	Reactions  []slackReaction `json:"reactions"`
}

func (s *Slack) call(ctx context.Context, token, method string, params url.Values, out any) error {
	base := s.Base
	if base == "" {
		base = "https://slack.com/api"
	}
	hc := s.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	var res *http.Response
	// Slack rate-limits per method; it says how long to wait (Retry-After).
	// Waiting and trying again, a few times, beats losing the whole pass.
	for attempt := 0; ; attempt++ {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/"+method+"?"+params.Encode(), nil)
		req.Header.Set("Authorization", "Bearer "+token)
		var err error
		res, err = hc.Do(req)
		if err != nil {
			return err
		}
		if res.StatusCode != http.StatusTooManyRequests {
			break
		}
		res.Body.Close()
		if attempt >= 4 {
			return fmt.Errorf("Slack %s: rate limited", method)
		}
		wait, _ := strconv.Atoi(res.Header.Get("Retry-After"))
		if wait <= 0 {
			wait = 1 << attempt
		}
		if wait > 30 {
			wait = 30
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(wait) * time.Second):
		}
	}
	defer res.Body.Close()
	var raw json.RawMessage
	if err := json.NewDecoder(res.Body).Decode(&raw); err != nil {
		return err
	}
	var head struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &head)
	if !head.OK {
		return fmt.Errorf("Slack %s: %s", method, head.Error)
	}
	return json.Unmarshal(raw, out)
}

var autoPrefixes = []string{"[ALERT]", "[AUTO]", "[BOT]", "[DEPLOY]", "[CI]", "[CD]"}

func isBotOrAutomation(m slackMessage) bool {
	if m.BotID != "" || m.Subtype == "bot_message" {
		return true
	}
	for _, p := range autoPrefixes {
		if strings.HasPrefix(m.Text, p) {
			return true
		}
	}
	return false
}

func hasUserReacted(m slackMessage, userID string) bool {
	for _, r := range m.Reactions {
		for _, u := range r.Users {
			if u == userID {
				return true
			}
		}
	}
	return false
}

func tsTime(ts string) time.Time {
	f, _ := strconv.ParseFloat(ts, 64)
	sec := int64(f)
	return time.Unix(sec, int64((f-float64(sec))*1e9)).UTC()
}

// Fetch returns DMs and mentions waiting on you.
func (s *Slack) Fetch(ctx context.Context) ([]store.InboxItem, bool, error) {
	toks, err := s.Token()
	if err != nil {
		return nil, false, err
	}
	token := toks.AccessToken
	if token == "" {
		return nil, false, fmt.Errorf("Slack needs a user token; connect again")
	}
	if s.UserID == "" {
		return nil, false, fmt.Errorf("Slack user id unknown; connect again")
	}
	days := s.WindowDays
	if days <= 0 {
		days = 7
	}
	since := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	workspace := "https://app.slack.com"
	var auth struct {
		URL  string `json:"url"`
		User string `json:"user"`
	}
	if err := s.call(ctx, token, "auth.test", url.Values{}, &auth); err != nil {
		return nil, false, err
	}
	if auth.URL != "" {
		workspace = strings.TrimRight(auth.URL, "/")
	}
	// Your handle, as Slack uses it in group DM names ("mpdm-you--jay-1").
	s.handle = auth.User

	var items []store.InboxItem
	complete := true
	if !s.NoDMs {
		dms, ok := s.dms(ctx, token, since, workspace)
		items = append(items, dms...)
		complete = complete && ok
	}
	// Only channels you are in: Slack's search also covers public channels
	// you never joined (an @channel there is not for you).
	joined := s.joinedChannels(ctx, token)
	seen := map[string]bool{}
	if !s.NoMentions {
		mentions, ok := s.mentions(ctx, token, since, workspace)
		mentions = onlyJoined(mentions, joined)
		for _, m := range mentions {
			seen[m.ID] = true
		}
		items = append(items, mentions...)
		complete = complete && ok
	}
	if !s.NoGroupMentions {
		groups, ok := s.groupMentions(ctx, token, since, workspace, seen)
		groups = onlyJoined(groups, joined)
		for _, m := range groups {
			seen[m.ID] = true
		}
		items = append(items, groups...)
		complete = complete && ok
	}
	if len(s.Channels) > 0 {
		watched, ok := s.watched(ctx, token, since, workspace, seen)
		items = append(items, watched...)
		complete = complete && ok
	}
	return items, complete, nil
}

/**
 * watched: in each chosen channel, threads started by someone else that you
 * have not replied to or reacted to. Not in equal-focus (its inbox is strictly
 * mentions); added because a channel you watch is one where you are expected
 * to answer without being tagged, like a support or on-call channel.
 */
func (s *Slack) watched(ctx context.Context, token string, since time.Time, workspace string, seen map[string]bool) ([]store.InboxItem, bool) {
	var out []store.InboxItem
	ok := true
	oldest := strconv.FormatInt(since.Unix(), 10)
	for _, ch := range s.Channels {
		var h struct {
			Messages []slackMessage `json:"messages"`
		}
		if err := s.call(ctx, token, "conversations.history", url.Values{"channel": {ch}, "oldest": {oldest}, "limit": {"100"}}, &h); err != nil {
			ok = false
			continue
		}
		name := s.ChannelNames[ch]
		if name == "" {
			name = ch
		}
		for _, m := range h.Messages {
			if m.User == "" || m.User == s.UserID || isBotOrAutomation(m) || (m.Subtype != "" && m.Subtype != "thread_broadcast") {
				continue
			}
			// A reply sent to the channel too is in the history as its own
			// message, but it belongs to its thread: one item, under the
			// thread's first message.
			root := m.TS
			reply := m.ThreadTS != "" && m.ThreadTS != m.TS
			if reply {
				root = m.ThreadTS
			}
			id := "slack-" + root + "-" + ch
			if seen[id] || (!reply && hasUserReacted(m, s.UserID)) {
				continue
			}
			thread := []slackMessage{m}
			if m.ReplyCount > 0 || reply {
				t, err := s.thread(ctx, token, ch, root)
				if err != nil {
					ok = false
				} else if len(t) > 0 {
					thread = t
				}
			}
			// The item is the thread's first message, unless that one is
			// yours (someone answered your own post): then the reply.
			head := m
			if reply && len(thread) > 0 && thread[0].TS == root && thread[0].User != s.UserID {
				head = thread[0]
			}
			if respondedAfter(thread, head.TS, s.UserID) {
				continue
			}
			seen[id] = true
			var lines []string
			for _, t := range thread {
				who := s.name(ctx, token, t.User)
				if t.User == s.UserID {
					who = "You"
				}
				lines = append(lines, fmt.Sprintf("[%s] %s: %s", tsTime(t.TS).Local().Format("2 Jan 15:04"), who, s.clean(ctx, token, t.Text)))
			}
			latest := thread[len(thread)-1].TS
			text := s.clean(ctx, token, head.Text)
			out = append(out, store.InboxItem{
				ID:          id,
				Source:      "slack",
				Title:       truncate(text, 100),
				Summary:     truncate(text, 280),
				Sender:      s.name(ctx, token, head.User),
				Channel:     "#" + strings.TrimPrefix(name, "#"),
				Folder:      "#" + strings.TrimPrefix(name, "#"),
				Priority:    "medium",
				Group:       "Watched channel",
				ExternalID:  latest,
				ExternalURL: fmt.Sprintf("%s/archives/%s/p%s", workspace, ch, strings.ReplaceAll(head.TS, ".", "")),
				FullContent: strings.Join(lines, "\n\n"),
				SourceTime:  tsTime(latest),
			})
		}
	}
	return out, ok
}

// SlackChannel is one conversation a person can choose to watch.
type SlackChannel struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Private bool   `json:"private"`
	Members int    `json:"members"`
}

// ListChannels lists the public and private channels you are a member of.
func (s *Slack) ListChannels(ctx context.Context) ([]SlackChannel, error) {
	toks, err := s.Token()
	if err != nil {
		return nil, err
	}
	var out []SlackChannel
	cursor := ""
	for page := 0; page < 20; page++ {
		q := url.Values{"types": {"public_channel,private_channel"}, "exclude_archived": {"true"}, "limit": {"200"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var r struct {
			Channels []struct {
				ID         string `json:"id"`
				Name       string `json:"name"`
				IsPrivate  bool   `json:"is_private"`
				NumMembers int    `json:"num_members"`
			} `json:"channels"`
			Meta struct {
				NextCursor string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := s.call(ctx, toks.AccessToken, "users.conversations", q, &r); err != nil {
			return nil, err
		}
		for _, c := range r.Channels {
			out = append(out, SlackChannel{ID: c.ID, Name: c.Name, Private: c.IsPrivate, Members: c.NumMembers})
		}
		cursor = r.Meta.NextCursor
		if cursor == "" {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// SlackPerson is someone you can @mention.
type SlackPerson struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	RealName string `json:"realName,omitempty"`
	Handle   string `json:"handle,omitempty"`
	// Email: with users:read.email; used to find the right person, not shown.
	Email string `json:"-"`
}

// ListPeople lists the workspace's people (not bots, not deactivated), for
// @mentions in replies.
func (s *Slack) ListPeople(ctx context.Context) ([]SlackPerson, error) {
	toks, err := s.Token()
	if err != nil {
		return nil, err
	}
	var out []SlackPerson
	cursor := ""
	for page := 0; page < 20; page++ {
		q := url.Values{"limit": {"200"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var r struct {
			Members []struct {
				ID      string `json:"id"`
				Name    string `json:"name"`
				Deleted bool   `json:"deleted"`
				IsBot   bool   `json:"is_bot"`
				Profile struct {
					DisplayName string `json:"display_name"`
					RealName    string `json:"real_name"`
					Email       string `json:"email"`
				} `json:"profile"`
			} `json:"members"`
			Meta struct {
				NextCursor string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := s.call(ctx, toks.AccessToken, "users.list", q, &r); err != nil {
			return nil, err
		}
		for _, m := range r.Members {
			if m.Deleted || m.IsBot || m.ID == "USLACKBOT" {
				continue
			}
			name := m.Profile.DisplayName
			if name == "" {
				name = m.Profile.RealName
			}
			if name == "" {
				name = m.Name
			}
			out = append(out, SlackPerson{ID: m.ID, Name: name, RealName: m.Profile.RealName, Handle: m.Name, Email: m.Profile.Email})
		}
		cursor = r.Meta.NextCursor
		if cursor == "" {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

func (s *Slack) dms(ctx context.Context, token string, since time.Time, workspace string) ([]store.InboxItem, bool) {
	type dm struct {
		ID     string `json:"id"`
		User   string `json:"user"`
		Name   string `json:"name"`
		IsMPIM bool   `json:"is_mpim"`
		// Updated is the conversation's last activity, in milliseconds.
		Updated float64 `json:"updated"`
	}
	var all []dm
	cursor := ""
	for {
		// im: one-to-one DMs; mpim: group DMs (a few people, no channel name).
		// Both are conversations with you, so what is unanswered in them waits on you.
		q := url.Values{"types": {"im,mpim"}, "limit": {"200"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var r struct {
			Channels []dm `json:"channels"`
			Meta     struct {
				NextCursor string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := s.call(ctx, token, "conversations.list", q, &r); err != nil {
			return nil, false
		}
		all = append(all, r.Channels...)
		cursor = r.Meta.NextCursor
		if cursor == "" {
			break
		}
	}
	// Only conversations with messages in the window: a long-time user has
	// hundreds of old DMs and group DMs, and asking Slack for each one's
	// history got the whole pass rate-limited (and returned none).
	//
	// Which ones had messages comes from search (a few calls for all of
	// them). Not from the list's "updated": for a DM that is when its
	// settings changed, not its last message, and filtering on it hid a
	// DM that had new messages today. If search cannot answer, every
	// conversation is read, as before, slowly but completely.
	if active, ok := s.activeConversations(ctx, token, since); ok {
		recent := all[:0]
		for _, ch := range all {
			if active[ch.ID] {
				recent = append(recent, ch)
			}
		}
		all = recent
	}
	var (
		mu    sync.Mutex
		out   []store.InboxItem
		ok    = true
		wg    sync.WaitGroup
		slots = make(chan struct{}, 4)
	)
	oldest := strconv.FormatInt(since.Unix(), 10)
	for _, ch := range all {
		wg.Add(1)
		slots <- struct{}{}
		go func(ch dm) {
			defer wg.Done()
			defer func() { <-slots }()
			var h struct {
				Messages []slackMessage `json:"messages"`
			}
			if err := s.call(ctx, token, "conversations.history", url.Values{"channel": {ch.ID}, "oldest": {oldest}, "limit": {"100"}}, &h); err != nil {
				mu.Lock()
				ok = false
				mu.Unlock()
				return
			}
			if item, keep := s.dmItem(ctx, token, ch.ID, h.Messages, workspace, ch.IsMPIM, ch.Name); keep {
				mu.Lock()
				out = append(out, item)
				mu.Unlock()
			}
		}(ch)
	}
	wg.Wait()
	return out, ok
}

// dmItem decides whether a DM is waiting on you (history is newest first).
func (s *Slack) dmItem(ctx context.Context, token, channel string, msgs []slackMessage, workspace string, group bool, groupName string) (store.InboxItem, bool) {
	if len(msgs) == 0 {
		return store.InboxItem{}, false
	}
	var theirs []slackMessage
	for _, m := range msgs {
		if m.User != "" && m.User != s.UserID && !isBotOrAutomation(m) {
			theirs = append(theirs, m)
		}
	}
	if len(theirs) == 0 || msgs[0].User == s.UserID || hasUserReacted(theirs[0], s.UserID) {
		return store.InboxItem{}, false
	}
	latest := theirs[0]
	who := s.name(ctx, token, latest.User)
	var lines []string
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		// In a group, each line is its own writer's; in a DM, it is them or you.
		label := who
		if group {
			label = s.name(ctx, token, m.User)
		}
		if m.User == s.UserID {
			label = "You"
		}
		lines = append(lines, fmt.Sprintf("[%s] %s: %s", tsTime(m.TS).Local().Format("2 Jan 15:04"), label, s.clean(ctx, token, m.Text)))
	}
	text := s.clean(ctx, token, latest.Text)
	channelLabel := "Direct message"
	if group {
		channelLabel = groupDMLabel(groupName, s.handle)
	}
	return store.InboxItem{
		ID:          "slack-dm-" + channel,
		Source:      "slack",
		Title:       truncate(text, 100),
		Summary:     truncate(text, 280),
		Sender:      who,
		Channel:     channelLabel,
		Folder:      "Direct messages",
		Priority:    "medium",
		Group:       "Needs Reply",
		ExternalID:  latest.TS,
		ExternalURL: workspace + "/archives/" + channel,
		FullContent: strings.Join(lines, "\n\n"),
		SourceTime:  tsTime(latest.TS),
	}, true
}

func (s *Slack) mentions(ctx context.Context, token string, since time.Time, workspace string) ([]store.InboxItem, bool) {
	return s.searchWaiting(ctx, token, []string{fmt.Sprintf("<@%s> after:%s", s.UserID, since.Format("2006-01-02"))}, workspace, "Mentions", "high", nil, nil)
}

// slackGroupRef is Slack's markup for a group mention: <!here>, <!channel>,
// <!everyone> (with an optional |label).
var slackGroupRef = regexp.MustCompile(`<!(here|channel|everyone)(\|[^>]*)?>`)

/**
 * groupMentions: @here, @channel and @everyone in channels you are in, still
 * waiting (you have not replied or reacted since). Their own folder, since a
 * busy workspace has many and they are rarely as pressing as your name.
 *
 * Search finds them two ways (the raw markup, and the words), so both are
 * asked and the results kept only when the text really has a group mention:
 * a word search for "@channel" also matches messages about channels.
 */
func (s *Slack) groupMentions(ctx context.Context, token string, since time.Time, workspace string, skip map[string]bool) ([]store.InboxItem, bool) {
	after := since.Format("2006-01-02")
	queries := []string{"<!here> after:" + after, "<!channel> after:" + after, "<!everyone> after:" + after, "@here after:" + after, "@channel after:" + after}
	return s.searchWaiting(ctx, token, queries, workspace, "@here / @channel", "medium", skip, func(text string) bool { return slackGroupRef.MatchString(text) })
}

/**
 * searchWaiting runs search queries and keeps each thread whose match you
 * have not answered, as one item. keep, when set, filters matches by their
 * raw text; skip holds item ids already produced elsewhere.
 */
func (s *Slack) searchWaiting(ctx context.Context, token string, queries []string, workspace, folder, priority string, skip map[string]bool, keep func(string) bool) ([]store.InboxItem, bool) {
	var out []store.InboxItem
	seen := map[string]bool{}
	for id := range skip {
		seen[id] = true
	}
	ok := true
	for _, query := range queries {
		for page := 1; page <= 5; page++ {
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
					Paging struct {
						Pages int `json:"pages"`
					} `json:"paging"`
				} `json:"messages"`
			}
			q := url.Values{"query": {query}, "count": {"100"}, "sort": {"timestamp"}, "page": {strconv.Itoa(page)}}
			if err := s.call(ctx, token, "search.messages", q, &r); err != nil {
				return out, false
			}
			for _, m := range r.Messages.Matches {
				ch := m.Channel
				if ch.ID == "" || m.TS == "" || ch.IsIM || ch.IsMPIM || strings.HasPrefix(ch.ID, "D") || m.User == s.UserID {
					continue
				}
				if keep != nil && !keep(m.Text) {
					continue
				}
				// A reply belongs to its thread's item, never to one of its
				// own. Search often leaves thread_ts off a reply, so when it
				// is missing the thread is asked for by the match's own time
				// (which follows a reply back to its first message).
				root := m.ThreadTS
				var thread []slackMessage
				if root == "" {
					t, err := s.thread(ctx, token, ch.ID, m.TS)
					if err != nil {
						ok = false
					}
					thread = t
					root = m.TS
					if len(t) > 0 && t[0].TS != "" && threadHas(t, m.TS) {
						root = t[0].TS
					}
				}
				id := "slack-" + root + "-" + ch.ID
				if seen[id] {
					continue
				}
				if thread == nil {
					t, err := s.thread(ctx, token, ch.ID, root)
					if err != nil {
						ok = false
					}
					thread = t
				}
				if respondedAfter(thread, m.TS, s.UserID) {
					continue
				}
				seen[id] = true
				latestTS := m.TS
				content := fmt.Sprintf("%s: %s", s.name(ctx, token, m.User), s.clean(ctx, token, m.Text))
				if len(thread) > 1 {
					var lines []string
					for _, t := range thread {
						who := s.name(ctx, token, t.User)
						if t.User == s.UserID {
							who = "You"
						}
						lines = append(lines, fmt.Sprintf("[%s] %s: %s", tsTime(t.TS).Local().Format("2 Jan 15:04"), who, s.clean(ctx, token, t.Text)))
					}
					content = strings.Join(lines, "\n\n")
					latestTS = thread[len(thread)-1].TS
				}
				// The card is named for the thread's first message, not for
				// whichever reply the search happened to match.
				head := m
				if len(thread) > 0 && thread[0].TS == root && thread[0].User != "" {
					head.User, head.Text = thread[0].User, thread[0].Text
				}
				text := s.clean(ctx, token, head.Text)
				link := m.Permalink
				if link == "" {
					link = fmt.Sprintf("%s/archives/%s/p%s", workspace, ch.ID, strings.ReplaceAll(root, ".", ""))
				}
				channelName := "#" + ch.Name
				if ch.Name == "" {
					channelName = "#" + ch.ID
				}
				out = append(out, store.InboxItem{
					ID:          id,
					Source:      "slack",
					Title:       truncate(text, 100),
					Summary:     truncate(text, 280),
					Sender:      s.name(ctx, token, head.User),
					Channel:     channelName,
					Folder:      folder,
					Priority:    priority,
					Group:       "Needs Reply",
					ExternalID:  latestTS,
					ExternalURL: link,
					FullContent: content,
					SourceTime:  tsTime(latestTS),
				})
			}
			if page >= r.Messages.Paging.Pages {
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].SourceTime.After(out[j].SourceTime) })
	return out, ok
}

// thread returns a thread's messages oldest first, following Slack's reply-ts quirk.
func (s *Slack) thread(ctx context.Context, token, channel, ts string) ([]slackMessage, error) {
	fetch := func(ts string) ([]slackMessage, error) {
		var r struct {
			Messages []slackMessage `json:"messages"`
		}
		err := s.call(ctx, token, "conversations.replies", url.Values{"channel": {channel}, "ts": {ts}, "limit": {"200"}}, &r)
		return r.Messages, err
	}
	msgs, err := fetch(ts)
	if err == nil && len(msgs) == 1 && msgs[0].ThreadTS != "" && msgs[0].ThreadTS != msgs[0].TS {
		if full, err2 := fetch(msgs[0].ThreadTS); err2 == nil && len(full) > 0 {
			msgs = full
		}
	}
	return msgs, err
}

// threadHas reports whether the thread holds the message with this ts.
func threadHas(thread []slackMessage, ts string) bool {
	for _, m := range thread {
		if m.TS == ts {
			return true
		}
	}
	return false
}

// respondedAfter: you reacted to the mention, or replied or reacted after it.
func respondedAfter(thread []slackMessage, mentionTS, userID string) bool {
	at, _ := strconv.ParseFloat(mentionTS, 64)
	for _, m := range thread {
		t, _ := strconv.ParseFloat(m.TS, 64)
		if t == at && hasUserReacted(m, userID) {
			return true
		}
		if t > at && (m.User == userID || hasUserReacted(m, userID)) {
			return true
		}
	}
	return false
}

func (s *Slack) name(ctx context.Context, token, id string) string {
	if id == "" {
		return "Someone"
	}
	s.mu.Lock()
	if s.names == nil {
		s.names = map[string]string{}
	}
	if n, ok := s.names[id]; ok {
		s.mu.Unlock()
		return n
	}
	s.mu.Unlock()
	var r struct {
		User struct {
			Name     string `json:"name"`
			RealName string `json:"real_name"`
			Profile  struct {
				DisplayName string `json:"display_name"`
				RealName    string `json:"real_name"`
			} `json:"profile"`
		} `json:"user"`
	}
	name := id
	if err := s.call(ctx, token, "users.info", url.Values{"user": {id}}, &r); err == nil {
		for _, n := range []string{r.User.Profile.DisplayName, r.User.RealName, r.User.Profile.RealName, r.User.Name} {
			if n != "" {
				name = n
				break
			}
		}
	}
	s.mu.Lock()
	s.names[id] = name
	s.mu.Unlock()
	return name
}

var (
	slackUserRef    = regexp.MustCompile(`<@([A-Z0-9]+)>`)
	slackChannelRef = regexp.MustCompile(`<#[A-Z0-9]+\|([^>]+)>`)
	slackLinkLabel  = regexp.MustCompile(`<([^|>]+)\|([^>]+)>`)
	slackBareLink   = regexp.MustCompile(`<([^>]+)>`)
)

// clean turns Slack markup into text (equal-focus cleanSlackText).
func (s *Slack) clean(ctx context.Context, token, text string) string {
	text = slackUserRef.ReplaceAllStringFunc(text, func(m string) string {
		return "@" + s.name(ctx, token, slackUserRef.FindStringSubmatch(m)[1])
	})
	text = slackChannelRef.ReplaceAllString(text, "#$1")
	text = slackGroupRef.ReplaceAllString(text, "@$1")
	text = slackLinkLabel.ReplaceAllStringFunc(text, func(m string) string {
		p := slackLinkLabel.FindStringSubmatch(m)
		return linkText(p[1], p[2])
	})
	text = slackBareLink.ReplaceAllString(text, "$1")
	return strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">").Replace(text)
}

/**
 * linkText keeps a link's address with its label. Slack sends <url|label>,
 * and the label is often the address shortened with "…" (a long link pasted
 * in), so keeping only the label lost the link. A label that is the address
 * (or a shortened copy of it) becomes the address itself; a real label
 * becomes "[label](url)", which the reader shows as a link. Only web and
 * mail links: anything else stays its label.
 */
func linkText(url, label string) string {
	url, label = strings.TrimSpace(url), strings.TrimSpace(label)
	lower := strings.ToLower(url)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "mailto:") {
		return label
	}
	if label == "" || sameLink(url, label) {
		return url
	}
	// Brackets in a label would end it early.
	label = strings.NewReplacer("[", "(", "]", ")").Replace(label)
	return "[" + label + "](" + url + ")"
}

// sameLink: the label is the address, maybe without its scheme or cut short.
func sameLink(url, label string) bool {
	strip := func(s string) string {
		s = strings.ToLower(s)
		for _, p := range []string{"https://", "http://", "mailto:", "www."} {
			s = strings.TrimPrefix(s, p)
		}
		return strings.TrimSuffix(s, "/")
	}
	u, l := strip(url), strip(label)
	if u == l {
		return true
	}
	// "claude.ai/artifact/…?sk=B-uz…#…": every piece between the dots is in
	// the address, in order.
	if !strings.Contains(label, "…") {
		return false
	}
	at := 0
	for _, piece := range strings.Split(l, "…") {
		if piece == "" {
			continue
		}
		i := strings.Index(u[at:], piece)
		if i < 0 {
			return false
		}
		at += i + len(piece)
	}
	return true
}

func truncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

/**
 * Replying and reacting from the Inbox, as you (the user token): a message
 * sent here is the same as one typed in Slack.
 *
 * Where to post comes from the item id the connector wrote:
 * `slack-dm-<channel>` is a DM (post to it), `slack-<threadTs>-<channel>` is
 * a thread (reply in it). Reactions go on the newest message from someone
 * else, which is the one waiting on you.
 */

// SlackTarget says where an item lives in Slack.
type SlackTarget struct {
	Channel  string
	ThreadTS string // empty for a DM
}

// ParseSlackItemID recovers the channel and thread from an item id.
func ParseSlackItemID(id string) (SlackTarget, bool) {
	if ch, ok := strings.CutPrefix(id, "slack-dm-"); ok && ch != "" {
		return SlackTarget{Channel: ch}, true
	}
	// A whole channel opened from the chats browser (C1): its history.
	if ch, ok := strings.CutPrefix(id, "slack-ch-"); ok && ch != "" && !strings.Contains(ch, "-") {
		return SlackTarget{Channel: ch}, true
	}
	rest, ok := strings.CutPrefix(id, "slack-")
	if !ok {
		return SlackTarget{}, false
	}
	i := strings.LastIndex(rest, "-")
	if i <= 0 || i == len(rest)-1 {
		return SlackTarget{}, false
	}
	return SlackTarget{ThreadTS: rest[:i], Channel: rest[i+1:]}, true
}

func (s *Slack) post(ctx context.Context, token, method string, body map[string]any, out any) error {
	base := s.Base
	if base == "" {
		base = "https://slack.com/api"
	}
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/"+method, strings.NewReader(string(raw)))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	hc := s.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var head struct {
		OK     bool   `json:"ok"`
		Error  string `json:"error"`
		Needed string `json:"needed"`
	}
	var buf json.RawMessage
	if err := json.NewDecoder(res.Body).Decode(&buf); err != nil {
		return err
	}
	_ = json.Unmarshal(buf, &head)
	if !head.OK {
		if head.Error == "missing_scope" {
			return fmt.Errorf("Slack needs the %s permission for this; reconnect Slack in Preferences → Connectors", orStr(head.Needed, "write"))
		}
		return fmt.Errorf("Slack %s: %s", method, head.Error)
	}
	if out != nil {
		return json.Unmarshal(buf, out)
	}
	return nil
}

func orStr(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

// Reply posts text as you, in the DM or the item's thread. Returns the new ts.
func (s *Slack) Reply(ctx context.Context, t SlackTarget, text string) (string, error) {
	toks, err := s.Token()
	if err != nil {
		return "", err
	}
	body := map[string]any{"channel": t.Channel, "text": s.slackText(ctx, toks.AccessToken, text)}
	if t.ThreadTS != "" {
		body["thread_ts"] = t.ThreadTS
	}
	var r struct {
		TS string `json:"ts"`
	}
	if err := s.post(ctx, toks.AccessToken, "chat.postMessage", body, &r); err != nil {
		return "", err
	}
	return r.TS, nil
}

// React adds an emoji (a name like "white_check_mark") to the newest message from someone else.
func (s *Slack) React(ctx context.Context, t SlackTarget, emoji string) error {
	toks, err := s.Token()
	if err != nil {
		return err
	}
	ts, err := s.latestFromOthers(ctx, toks.AccessToken, t)
	if err != nil {
		return err
	}
	err = s.post(ctx, toks.AccessToken, "reactions.add", map[string]any{"channel": t.Channel, "timestamp": ts, "name": strings.Trim(emoji, ":")}, nil)
	if err != nil && strings.Contains(err.Error(), "already_reacted") {
		return nil
	}
	return err
}

func (s *Slack) latestFromOthers(ctx context.Context, token string, t SlackTarget) (string, error) {
	var msgs []slackMessage
	if t.ThreadTS != "" {
		th, err := s.thread(ctx, token, t.Channel, t.ThreadTS)
		if err != nil {
			return "", err
		}
		msgs = th
	} else {
		var h struct {
			Messages []slackMessage `json:"messages"`
		}
		if err := s.call(ctx, token, "conversations.history", url.Values{"channel": {t.Channel}, "limit": {"20"}}, &h); err != nil {
			return "", err
		}
		// history is newest first; make it oldest first like a thread.
		for i := len(h.Messages) - 1; i >= 0; i-- {
			msgs = append(msgs, h.Messages[i])
		}
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].User != "" && msgs[i].User != s.UserID {
			return msgs[i].TS, nil
		}
	}
	if len(msgs) > 0 {
		return msgs[len(msgs)-1].TS, nil
	}
	return "", fmt.Errorf("nothing to react to")
}

/**
 * The conversation read live for the reader, with files, so what you sent a
 * moment ago and the screenshots people post are there (the synced digest is
 * text only and as old as the last sync).
 */

// SlackFile is an attachment on a message.
type SlackFile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Mimetype string `json:"mimetype"`
	// URL is url_private: it needs your token, so the reader loads it
	// through the Manager (see FetchFile), never directly.
	URL    string `json:"url"`
	Thumb  string `json:"thumb,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// SlackFullMessage is one message as the reader shows it.
type SlackFullMessage struct {
	TS    string      `json:"ts"`
	User  string      `json:"user"`
	Who   string      `json:"who"`
	Mine  bool        `json:"mine"`
	Text  string      `json:"text"`
	Time  string      `json:"time"`
	Files []SlackFile `json:"files,omitempty"`
}

// slackFile is a file as Slack lists it, on a message or inside a shared one.
type slackFile struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Mimetype   string `json:"mimetype"`
	URLPrivate string `json:"url_private"`
	Thumb720   string `json:"thumb_720"`
	Thumb360   string `json:"thumb_360"`
	OriginalW  int    `json:"original_w"`
	OriginalH  int    `json:"original_h"`
}

// sharedFiles are the files of messages shared into this one (a forward
// carries them in its attachment, not on the message).
func sharedFiles(atts []slackAttachment) []slackFile {
	var out []slackFile
	for _, a := range atts {
		out = append(out, a.Files...)
	}
	return out
}

type slackMessageWithFiles struct {
	slackMessage
	Files []slackFile `json:"files"`
	// Bots and integrations: who posted, and text kept in attachments.
	Username   string `json:"username"`
	BotProfile *struct {
		Name string `json:"name"`
	} `json:"bot_profile"`
	Attachments []slackAttachment `json:"attachments"`
}

type slackAttachment struct {
	Title    string `json:"title"`
	Pretext  string `json:"pretext"`
	Text     string `json:"text"`
	Fallback string `json:"fallback"`
	// A shared (forwarded) message: who wrote it, and its files.
	IsShare    bool        `json:"is_share"`
	AuthorName string      `json:"author_name"`
	Files      []slackFile `json:"files"`
	Blocks     []struct {
		Text *struct {
			Text string `json:"text"`
		} `json:"text"`
		Fields []struct {
			Text string `json:"text"`
		} `json:"fields"`
	} `json:"blocks"`
}

// attachmentText is what an integration's message says when its text is
// empty (alerts, GitHub, CloudWatch): titles, text, then block sections.
func attachmentText(atts []slackAttachment) string {
	var parts []string
	for _, a := range atts {
		for _, t := range []string{a.Pretext, a.Title, a.Text} {
			if t = strings.TrimSpace(t); t != "" {
				parts = append(parts, t)
			}
		}
		for _, b := range a.Blocks {
			if b.Text != nil && strings.TrimSpace(b.Text.Text) != "" {
				parts = append(parts, strings.TrimSpace(b.Text.Text))
			}
			for _, f := range b.Fields {
				if t := strings.TrimSpace(f.Text); t != "" {
					parts = append(parts, strings.ReplaceAll(t, "\n", ": "))
				}
			}
		}
		if len(parts) == 0 && a.Fallback != "" && a.Fallback != "[no preview available]" && !(a.IsShare && len(a.Files) > 0) {
			parts = append(parts, a.Fallback)
		}
		if a.IsShare && len(a.Files) > 0 && strings.TrimSpace(a.Text) == "" && a.AuthorName != "" {
			parts = append(parts, "Shared from "+a.AuthorName)
		}
	}
	return strings.Join(parts, "\n")
}

// Conversation reads a DM (recent history) or a thread, oldest first.
func (s *Slack) Conversation(ctx context.Context, t SlackTarget) ([]SlackFullMessage, error) {
	toks, err := s.Token()
	if err != nil {
		return nil, err
	}
	token := toks.AccessToken
	var raw []slackMessageWithFiles
	if t.ThreadTS != "" {
		var r struct {
			Messages []slackMessageWithFiles `json:"messages"`
		}
		if err := s.call(ctx, token, "conversations.replies", url.Values{"channel": {t.Channel}, "ts": {t.ThreadTS}, "limit": {"200"}}, &r); err != nil {
			return nil, err
		}
		raw = r.Messages
	} else {
		var r struct {
			Messages []slackMessageWithFiles `json:"messages"`
		}
		if err := s.call(ctx, token, "conversations.history", url.Values{"channel": {t.Channel}, "limit": {"40"}}, &r); err != nil {
			return nil, err
		}
		for i := len(r.Messages) - 1; i >= 0; i-- {
			raw = append(raw, r.Messages[i])
		}
	}
	out := make([]SlackFullMessage, 0, len(raw))
	for _, m := range raw {
		fm := SlackFullMessage{
			TS: m.TS, User: m.User, Mine: m.User == s.UserID,
			Who: s.name(ctx, token, m.User), Text: s.clean(ctx, token, orStr(m.Text, attachmentText(m.Attachments))),
			Time: tsTime(m.TS).Format(time.RFC3339),
		}
		if fm.Mine {
			fm.Who = "You"
		} else if m.User == "" {
			// An app or integration: its own name.
			fm.Who = "App"
			switch {
			case m.BotProfile != nil && m.BotProfile.Name != "":
				fm.Who = m.BotProfile.Name
			case m.Username != "":
				fm.Who = m.Username
			case m.BotID != "":
				fm.Who = s.botName(ctx, token, m.BotID)
			}
		}
		for _, f := range append(append([]slackFile{}, m.Files...), sharedFiles(m.Attachments)...) {
			thumb := f.Thumb720
			if thumb == "" {
				thumb = f.Thumb360
			}
			fm.Files = append(fm.Files, SlackFile{ID: f.ID, Name: f.Name, Mimetype: f.Mimetype, URL: f.URLPrivate, Thumb: thumb, Width: f.OriginalW, Height: f.OriginalH})
		}
		out = append(out, fm)
	}
	return out, nil
}

// FetchFile downloads a private Slack file with your token. Only Slack's own
// file hosts are allowed, so this cannot be turned into a general proxy.
func (s *Slack) FetchFile(ctx context.Context, rawURL string) (*http.Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || !(u.Host == "files.slack.com" || strings.HasSuffix(u.Host, ".slack-edge.com") || u.Host == "slack-files.com") {
		return nil, fmt.Errorf("not a Slack file")
	}
	toks, err := s.Token()
	if err != nil {
		return nil, err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	req.Header.Set("Authorization", "Bearer "+toks.AccessToken)
	hc := s.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	return hc.Do(req)
}

// groupMarkup turns a typed @here / @channel / @everyone (and @all) into
// Slack's markup, so a reply drafted as plain text (by the assistant) still
// notifies. Already-marked-up text is left alone.
var typedGroup = regexp.MustCompile(`(?i)(^|[^\w<!])@(here|channel|everyone|all)\b`)

func groupMarkup(text string) string {
	return typedGroup.ReplaceAllStringFunc(text, func(m string) string {
		sub := typedGroup.FindStringSubmatch(m)
		g := strings.ToLower(sub[2])
		if g == "all" {
			g = "channel"
		}
		return sub[1] + "<!" + g + ">"
	})
}

// groupDMLabel names a group DM by its people, as Slack does:
// "mpdm-bhargava--ajay--srijan-1" -> "Group: ajay, srijan" (you left out).
func groupDMLabel(name, me string) string {
	name = strings.TrimPrefix(name, "mpdm-")
	if i := strings.LastIndex(name, "-"); i > 0 {
		if _, err := strconv.Atoi(name[i+1:]); err == nil {
			name = name[:i]
		}
	}
	var people []string
	for _, p := range strings.Split(name, "--") {
		p = strings.TrimSpace(p)
		if p == "" || strings.EqualFold(p, me) || (me != "" && strings.HasPrefix(strings.ToLower(me), strings.ToLower(p))) {
			continue
		}
		people = append(people, p)
	}
	switch {
	case len(people) == 0:
		return "Group message"
	case len(people) > 4:
		return fmt.Sprintf("Group: %s +%d", strings.Join(people[:3], ", "), len(people)-3)
	}
	return "Group: " + strings.Join(people, ", ")
}

// activeConversations: the DMs and group DMs with any message since then,
// from search (messages in DMs and group DMs, newest first, a few pages).
func (s *Slack) activeConversations(ctx context.Context, token string, since time.Time) (map[string]bool, bool) {
	active := map[string]bool{}
	after := since.AddDate(0, 0, -1).Format("2006-01-02") // search's "after" is exclusive, by day
	for page := 1; page <= 10; page++ {
		var r struct {
			Messages struct {
				Matches []struct {
					Channel struct {
						ID     string `json:"id"`
						IsIM   bool   `json:"is_im"`
						IsMPIM bool   `json:"is_mpim"`
					} `json:"channel"`
				} `json:"matches"`
				Paging struct {
					Pages int `json:"pages"`
				} `json:"paging"`
			} `json:"messages"`
		}
		q := url.Values{"query": {"is:dm after:" + after}, "count": {"100"}, "sort": {"timestamp"}, "page": {strconv.Itoa(page)}}
		if err := s.call(ctx, token, "search.messages", q, &r); err != nil {
			return nil, false
		}
		for _, m := range r.Messages.Matches {
			if m.Channel.ID != "" {
				active[m.Channel.ID] = true
			}
		}
		if page >= r.Messages.Paging.Pages {
			return active, true
		}
	}
	// More than 1,000 recent DM messages: not a reliable list, read them all.
	return nil, false
}

// SendDM sends text to a person as you, in your direct message with them
// (opened if you have never messaged them). `who` is their Slack user id,
// email, or name as shown in Slack. Returns who it went to.
func (s *Slack) SendDM(ctx context.Context, who, text string) (SlackPerson, error) {
	return s.SendDMFiles(ctx, who, text, nil, "")
}

// SendDMFiles is SendDM with files attached. `self` is your own Slack user id,
// which "me" and "myself" mean, so a file can be sent to yourself.
func (s *Slack) SendDMFiles(ctx context.Context, who, text string, files []SlackUpload, self string) (SlackPerson, error) {
	toks, err := s.Token()
	if err != nil {
		return SlackPerson{}, err
	}
	var p SlackPerson
	if w := strings.ToLower(strings.TrimSpace(who)); (w == "me" || w == "myself") && self != "" {
		p = SlackPerson{ID: self, Name: "you"}
	} else if p, err = s.findPerson(ctx, who); err != nil {
		return SlackPerson{}, err
	}
	var opened struct {
		Channel struct {
			ID string `json:"id"`
		} `json:"channel"`
	}
	if err := s.post(ctx, toks.AccessToken, "conversations.open", map[string]any{"users": p.ID}, &opened); err != nil {
		return p, err
	}
	if err := s.ReplyWithFiles(ctx, SlackTarget{Channel: opened.Channel.ID}, text, files); err != nil {
		return p, err
	}
	return p, nil
}

// findPerson resolves a user id, an email or a name to one person, or says
// who it could be when a name is ambiguous.
func (s *Slack) findPerson(ctx context.Context, who string) (SlackPerson, error) {
	who = strings.TrimSpace(strings.TrimPrefix(who, "@"))
	if who == "" {
		return SlackPerson{}, fmt.Errorf("say who to message")
	}
	people, err := s.ListPeople(ctx)
	if err != nil {
		return SlackPerson{}, err
	}
	lw := strings.ToLower(who)
	var exact, partial []SlackPerson
	for _, p := range people {
		fields := []string{p.ID, p.Name, p.RealName, p.Handle, p.Email}
		for _, f := range fields {
			lf := strings.ToLower(f)
			if lf == "" {
				continue
			}
			if lf == lw {
				exact = append(exact, p)
				break
			}
			if strings.Contains(lf, lw) {
				partial = append(partial, p)
				break
			}
		}
	}
	// An id or email is exact enough on its own; a name is only when no one
	// else's name contains it too ("Saahil" vs "Saahil Kumar").
	pick := exact
	byName := !strings.Contains(who, "@") && !(strings.HasPrefix(who, "U") && strings.ToUpper(who) == who)
	if len(pick) == 0 || (byName && len(partial) > 0) {
		pick = append(exact, partial...)
	}
	switch len(pick) {
	case 1:
		return pick[0], nil
	case 0:
		return SlackPerson{}, fmt.Errorf("no one called %q in Slack", who)
	}
	var names []string
	for _, p := range pick[:min(5, len(pick))] {
		names = append(names, orStr(p.RealName, p.Name)+" ("+orStr(p.Email, p.Handle)+")")
	}
	return SlackPerson{}, fmt.Errorf("%q matches several people: %s; say which", who, strings.Join(names, ", "))
}

// CustomEmoji is the workspace's own emoji: name → image URL (aliases
// resolved). Empty without the emoji:read permission (reconnect to grant it).
func (s *Slack) CustomEmoji(ctx context.Context) (map[string]string, error) {
	toks, err := s.Token()
	if err != nil {
		return nil, err
	}
	var r struct {
		Emoji map[string]string `json:"emoji"`
	}
	if err := s.call(ctx, toks.AccessToken, "emoji.list", url.Values{}, &r); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for name, v := range r.Emoji {
		for i := 0; i < 4 && strings.HasPrefix(v, "alias:"); i++ {
			v = r.Emoji[strings.TrimPrefix(v, "alias:")]
		}
		if strings.HasPrefix(v, "https://") {
			out[name] = v
		}
	}
	return out, nil
}

// botName names an integration by its bot id (cached with people's names).
func (s *Slack) botName(ctx context.Context, token, id string) string {
	key := "bot:" + id
	s.mu.Lock()
	if s.names == nil {
		s.names = map[string]string{}
	}
	if n, ok := s.names[key]; ok {
		s.mu.Unlock()
		return n
	}
	s.mu.Unlock()
	var r struct {
		Bot struct {
			Name string `json:"name"`
		} `json:"bot"`
	}
	name := "App"
	if s.call(ctx, token, "bots.info", url.Values{"bot": {id}}, &r) == nil && r.Bot.Name != "" {
		name = r.Bot.Name
	}
	s.mu.Lock()
	s.names[key] = name
	s.mu.Unlock()
	return name
}

// joinedChannels: the ids of every channel you are a member of (public and
// private), or nil when Slack could not list them (then nothing is left out).
func (s *Slack) joinedChannels(ctx context.Context, token string) map[string]bool {
	out := map[string]bool{}
	cursor := ""
	for page := 0; page < 20; page++ {
		q := url.Values{"types": {"public_channel,private_channel"}, "exclude_archived": {"true"}, "limit": {"200"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var r struct {
			Channels []struct {
				ID string `json:"id"`
			} `json:"channels"`
			Meta struct {
				NextCursor string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := s.call(ctx, token, "users.conversations", q, &r); err != nil {
			return nil
		}
		for _, c := range r.Channels {
			out[c.ID] = true
		}
		if cursor = r.Meta.NextCursor; cursor == "" {
			break
		}
	}
	return out
}

// onlyJoined keeps channel items from channels you are in (ids
// "slack-<ts>-<channel>"). Unknown membership (Slack could not list it, or
// listed none) keeps everything rather than hiding all channels.
func onlyJoined(items []store.InboxItem, joined map[string]bool) []store.InboxItem {
	if len(joined) == 0 {
		return items
	}
	kept := items[:0]
	for _, it := range items {
		id := it.ID
		if i := strings.LastIndex(id, "-"); i >= 0 && joined[id[i+1:]] {
			kept = append(kept, it)
		}
	}
	return kept
}
