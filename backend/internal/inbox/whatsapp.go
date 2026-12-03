package inbox

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * WhatsApp: the chats you picked, as Inbox items, read from WhatsApp Web in a window of the Mac app.
 *
 * Read only, and it stays that way: this file has no way to send, react, mark read or open a chat, because the page
 * is never driven. The Mac app's reader looks at what WhatsApp Web already shows (the chat list, and the messages of
 * a picked chat while the person has it open) and posts it here. Nothing is reached for. A person's number is not put
 * at risk by software that does nothing a person looking at the page does not do.
 *
 *   One item per picked chat, id `whatsapp-<hash of the chat name>`. Waiting on you when the latest line is not yours
 *   and the chat is unread, or has a new line since you last dealt with it; a line you wrote last moves it to done.
 *   The ball is with you when someone else spoke last. External id is the latest line + its time, so a new line brings
 *   a done chat back, and a changed unread count alone does not.
 *
 *   The conversation is the messages that were on screen while the chat was open here, plus the latest line from the
 *   list. WhatsApp's own history is longer: this is what Dispatch has seen, and the reader says so.
 */

// WhatsAppConn is the one connection: WhatsApp has no accounts here, the window is signed in to one number.
const WhatsAppConn = "whatsapp"

func waItemID(name string) string { return "whatsapp-" + waKeyOf(name) }

// waKeyOf is short and stable (not the name itself, which would end up in links and ids), and does not care about
// case or spaces at the ends.
func waKeyOf(name string) string {
	h := uint64(1469598103934665603)
	for _, b := range []byte(strings.ToLower(strings.TrimSpace(name))) {
		h ^= uint64(b)
		h *= 1099511628211
	}
	return fmt.Sprintf("%016x", h)
}

// WAState is what the Mac app last said about the page.
type WAState struct {
	State string    `json:"state"`
	At    time.Time `json:"at"`
	Rows  int       `json:"rows"`
}

// WhatsAppSetState records the page state (loading, qr, ready, unsupported).
func (s *Service) WhatsAppSetState(state string, rows int) {
	s.mu.Lock()
	s.waState = WAState{State: state, At: time.Now(), Rows: rows}
	s.mu.Unlock()
}

// WhatsAppState is the last state the reader reported.
func (s *Service) WhatsAppState() WAState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.waState
}

// WhatsAppConnect records the connection (nothing to keep in the keychain: the sign-in lives in the window).
func (s *Service) WhatsAppConnect(ctx context.Context) error {
	if s.Shared {
		return errors.New("WhatsApp is read in the Mac app, where the window is yours")
	}
	return s.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: WhatsAppConn, Account: "WhatsApp Web", Config: map[string]string{}})
}

// WhatsAppIngest stores one look at the page for the chats the person picked, and syncs when something changed.
func (s *Service) WhatsAppIngest(ctx context.Context, snap store.WASnapshot) error {
	if !s.waConnected(ctx) {
		return errors.New("WhatsApp is not connected")
	}
	s.WhatsAppSetState(snap.State, snap.Rows)
	if snap.State != "ready" {
		return nil
	}
	picked := s.Store.InboxSettingsFor(ctx, WhatsAppConn).Channels
	changed, err := s.Store.WAApply(ctx, snap, picked)
	if err != nil {
		return err
	}
	if changed {
		go s.SyncSource(context.Background(), WhatsAppConn)
	}
	return nil
}

func (s *Service) waConnected(ctx context.Context) bool {
	conns, _ := s.Store.InboxIntegrations(ctx)
	for _, c := range conns {
		if c.Source == WhatsAppConn {
			return true
		}
	}
	return false
}

// WhatsAppChats is the picker's list: every chat seen in the window, with whether it is picked.
func (s *Service) WhatsAppChats(ctx context.Context) ([]SlackChannel, error) {
	names, err := s.Store.WASeenChats(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SlackChannel, 0, len(names))
	for _, n := range names {
		out = append(out, SlackChannel{ID: n, Name: n})
	}
	return out, nil
}

// whatsappFetch turns the picked chats into items.
func (s *Service) whatsappFetch(ctx context.Context) ([]store.InboxItem, bool, error) {
	chats, err := s.Store.WAChats(ctx)
	if err != nil {
		return nil, false, err
	}
	sort.Slice(chats, func(i, j int) bool { return chats[i].Name < chats[j].Name })
	var out []store.InboxItem
	for _, c := range chats {
		msgs, _ := s.Store.WAMessages(ctx, c.Name)
		when := time.Now()
		if t, err := time.Parse(time.RFC3339Nano, c.ChangedAt); err == nil {
			when = t
		}
		full := WAThread(c, msgs)
		line := store.WACleanLine(c.Preview, c.ShownAt)
		it := store.InboxItem{
			ID:          waItemID(c.Name),
			Source:      "whatsapp",
			Title:       c.Name,
			Summary:     clipSummary(line),
			Sender:      firstNonEmpty(c.Sender, c.Name),
			Channel:     c.Name,
			Folder:      "Chats",
			Priority:    "medium",
			FullContent: full,
			SourceTime:  when,
			// What the item is keyed on: the latest line as stored, and the time WhatsApp printed beside it. EXACTLY as it was
			// before the history existed, so upgrading does not look like a new message in every chat (a changed key reopens
			// a done chat). The store keeps the stored form while the line is the same line, so this only moves for a real
			// new message.
			ExternalID: c.Preview + "|" + c.ShownAt,
			Answered:   c.FromMe,
			Conn:       WhatsAppConn,
		}
		out = append(out, it)
	}
	// Every chat that is picked is listed, so a complete read: one that is no longer picked goes.
	return out, true, nil
}

// WAThread is the chat as one text, a message to a block, the way Slack's threads are written: "[10 Nov 10:12] Who:
// text", oldest first. Every message Dispatch kept is in it: those on screen while the chat was open here, and each
// latest line seen in the chat list as it arrived. The last block says it is what Dispatch saw, so nobody takes it for
// the whole history.
func WAThread(c store.WAChat, msgs []store.WAMessage) string {
	type line struct {
		at      time.Time
		hasTime bool
		label   string
		who     string
		text    string
		seq     int
	}
	// A photo is written into the thread as a line of its own after the words: "[photo:<key>]" when a preview is held, and
	// "[photo]" when it was a photo that could not be read. The page turns the first into the picture.

	var ls []line
	for i, m := range msgs {
		who := strings.TrimSpace(m.Who)
		if who == "" {
			who = "Someone"
		}
		l := line{who: who, text: m.Text, seq: i, label: firstNonEmpty(m.When, "earlier")}
		if m.Photo {
			mark := "[photo]"
			if m.Key != "" {
				mark = "[photo:" + m.Key + "]"
			}
			l.text = strings.TrimSpace(m.Text + "\n" + mark)
		}
		if t, err := time.Parse(time.RFC3339, m.At); err == nil {
			l.at, l.hasTime = t.Local(), m.HasTime
			l.label = store.WALabel(l.at, m.HasTime)
		}
		ls = append(ls, l)
	}
	// Oldest first by when they were said; the ones with no usable time keep the order they were seen in, after the dated
	// ones they follow. A day with no clock sorts before that day's timed lines.
	sort.SliceStable(ls, func(i, j int) bool {
		a, b := ls[i], ls[j]
		if a.at.IsZero() || b.at.IsZero() {
			return a.seq < b.seq
		}
		if !a.at.Equal(b.at) {
			return a.at.Before(b.at)
		}
		return a.seq < b.seq
	})
	var b strings.Builder
	for _, l := range ls {
		fmt.Fprintf(&b, "[%s] %s: %s\n\n", l.label, l.who, l.text)
	}
	// A chat the list has shown but no line was kept for yet (it was picked a moment ago): its latest line, so the item
	// is never empty.
	if len(ls) == 0 {
		if text := store.WACleanLine(c.Preview, c.ShownAt); text != "" {
			who := firstNonEmpty(c.Sender, c.Name, "Someone")
			if c.FromMe {
				who = "You"
			}
			fmt.Fprintf(&b, "[%s] %s: %s\n\n", firstNonEmpty(c.ShownAt, "latest"), who, text)
		}
	}
	return strings.TrimSpace(b.String()) + "\n\n(This is what Dispatch saw in WhatsApp Web. Older messages are only in WhatsApp.)"
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func clipSummary(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > 240 {
		return string(r[:240]) + "…"
	}
	return string(r)
}
