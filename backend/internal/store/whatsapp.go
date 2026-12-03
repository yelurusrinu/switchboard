package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"time"
)

/**
 * WhatsApp, read from WhatsApp Web in a window of the Mac app (docs/PLAN-whatsapp.md).
 *
 * The window is a normal WhatsApp Web page that the person signed in to themselves. Dispatch only READS text that is
 * already on that page and sends nothing, clicks nothing and opens no chat. What it saw is kept here, only for the
 * chats the person picked:
 *
 *   wa_seen      the names of the chats seen in the list (no text), so the person can pick which to bring in
 *   wa_chat      the latest line, unread count and who spoke last, per picked chat
 *   wa_messages  the messages that were on screen while the person had a picked chat open
 *
 * Text is sealed at rest like the rest of the Inbox. Nothing is kept for a chat that was not picked, and a picked chat
 * that is un-picked is forgotten at the next write.
 */

// WAChat is what was last seen of one picked chat.
type WAChat struct {
	Name      string `json:"name"`
	Preview   string `json:"preview"`
	Sender    string `json:"sender,omitempty"` // who wrote the latest line, when it said
	FromMe    bool   `json:"fromMe"`
	Unread    int    `json:"unread"`
	ShownAt   string `json:"shownAt,omitempty"` // the time WhatsApp printed beside it ("10:15 AM", "Yesterday")
	ChangedAt string `json:"changedAt"`         // when Dispatch saw it change
}

// WAMessage is one message of a picked chat: one that was on screen while the chat was open here, or a latest line seen
// in the chat list (so the thread grows as messages arrive, like Slack's).
type WAMessage struct {
	Who    string `json:"who"`
	When   string `json:"when"` // as WhatsApp printed it
	Text   string `json:"text"`
	FromMe bool   `json:"fromMe"`
	SeenAt string `json:"seenAt"`
	// At is when it was said, as well as it can be told (RFC 3339), worked out when it was seen: "Yesterday" is not kept
	// as "Yesterday". HasTime is false when only the day is known. Src is "open" or "list". Set by the store.
	At      string `json:"at,omitempty"`
	HasTime bool   `json:"hasTime,omitempty"`
	Src     string `json:"src,omitempty"`
	// Photo: the message had a picture. Image is its small preview (a data:image/jpeg address) as the reader sends it, and is
	// never returned to the page in a thread: Key and the photo endpoint serve it. Key is the stored id of the message.
	// Quote is the message this one replies to, as the reader saw it. Never stored: used only to remove a row an earlier version
	// kept, which took the quote for the sender's own words.
	Quote string `json:"quote,omitempty"`
	Photo bool   `json:"photo,omitempty"`
	Image string `json:"image,omitempty"`
	Key   string `json:"key,omitempty"`
}

// WASnapshot is what the reader found on one look at the page.
type WASnapshot struct {
	State string   `json:"state"` // loading | qr | ready | unsupported
	Names []string `json:"names"` // every chat title in the list (names only)
	Rows  int      `json:"rows"`  // list rows found, to tell "empty" from "cannot read the page"
	Chats []WAChat `json:"chats"` // only picked chats are kept
	Open  *struct {
		Name     string      `json:"name"`
		Messages []WAMessage `json:"messages"`
	} `json:"open,omitempty"`
}

const (
	waNamesMax = 500
	// Per chat. Loading older messages (the person asks for it) can bring in a long history, so this is large; it only ever
	// trims the oldest-kept rows, never a chat's recent ones.
	waMessagesMax = 5000
	waTextMax     = 4000
	// A photo's preview as the reader sends it: a JPEG data address. Larger is dropped, not clipped (a clipped image is broken).
	waImageMax = 200000
	// Per chat, only the newest previews are kept; older messages keep their words and the note that there was a photo.
	waImagesKept  = 60
	waImagePrefix = "data:image/jpeg;base64,"
)

// waPlaceholder is WhatsApp's own "Loading..." shown in a bubble while a photo or other media is drawn: not a message.
func waPlaceholder(t string) bool {
	t = strings.ToLower(strings.TrimSpace(t))
	t = strings.TrimRight(t, ".\u2026 ")
	return t == "loading"
}

func waKey(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(h[:12])
}

// WAApply stores one snapshot, for the chats in picked only. It reports whether anything a person would see changed
// (a new latest line, a new unread count, new messages), so the caller syncs the Inbox only then.
func (s *Store) WAApply(ctx context.Context, snap WASnapshot, picked []string) (changed bool, err error) {
	want := map[string]bool{}
	for _, p := range picked {
		if p = strings.TrimSpace(p); p != "" {
			want[p] = true
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	ref := waNow().In(time.Local)
	touched := map[string]bool{}
	n := 0
	for _, name := range snap.Names {
		name = strings.TrimSpace(name)
		if name == "" || len([]rune(name)) > 200 {
			continue
		}
		if n++; n > waNamesMax {
			break
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO wa_seen (name, seen_at) VALUES (?, ?) ON CONFLICT(name) DO UPDATE SET seen_at = excluded.seen_at`, name, now); err != nil {
			return false, err
		}
	}

	for _, c := range snap.Chats {
		name := strings.TrimSpace(c.Name)
		if !want[name] {
			continue // never kept
		}
		preview := clipRunes(strings.TrimSpace(c.Preview), waTextMax)
		var prevPreview, prevShown, prevChanged string
		var prevUnread int
		var prevFromMe int
		err := tx.QueryRowContext(ctx, `SELECT preview, unread, from_me, shown_at, changed_at FROM wa_chat WHERE name = ?`, name).Scan(&prevPreview, &prevUnread, &prevFromMe, &prevShown, &prevChanged)
		prevPreview = open(prevPreview)
		isNew := err != nil
		// The same line read two ways (an older reader left icon names and the time in it) is the same line: a change in
		// how it was read is not a new message, and must not bring a done chat back. The same words with a LATER time are
		// a new message ("ok" said twice), but "10:15 AM" turning into "Yesterday" overnight is the same message: the
		// printed times are compared as dates, each worked out as of when it was seen.
		samePreview := !isNew && waSameLine(prevPreview, prevShown) == waSameLine(preview, c.ShownAt) && waSameShown(prevShown, prevChanged, c.ShownAt, ref)
		same := samePreview && prevUnread == c.Unread && (prevFromMe == 1) == c.FromMe
		if same {
			continue
		}
		// "changed" is what a person would notice: a different latest line or more unread. Clearing the badge (they read
		// it on the phone) is stored but is not news.
		if isNew || !samePreview || c.Unread > prevUnread {
			changed = true
		}
		changedAt := now
		prevSender := ""
		if !isNew && samePreview {
			// Same line, only the badge moved: the line is no newer than before, and its stored form is kept (so what the
			// Inbox item is keyed on does not move).
			_ = tx.QueryRowContext(ctx, `SELECT changed_at FROM wa_chat WHERE name = ?`, name).Scan(&changedAt)
			preview, c.ShownAt = prevPreview, prevShown
			_ = tx.QueryRowContext(ctx, `SELECT sender FROM wa_chat WHERE name = ?`, name).Scan(&prevSender)
			if prevSender = open(prevSender); prevSender != "" {
				c.Sender = prevSender
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO wa_chat (name, preview, sender, from_me, unread, shown_at, changed_at) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(name) DO UPDATE SET preview = excluded.preview, sender = excluded.sender, from_me = excluded.from_me,
				unread = excluded.unread, shown_at = excluded.shown_at, changed_at = excluded.changed_at`,
			name, seal(preview), seal(clipRunes(strings.TrimSpace(c.Sender), 120)), boolInt(c.FromMe), c.Unread, clipRunes(strings.TrimSpace(c.ShownAt), 40), changedAt); err != nil {
			return false, err
		}
		// A new latest line is a new message in the thread: kept, dated, so the thread grows as lines arrive. The line
		// the thread already holds (it was on screen while the chat was open) is not added a second time.
		if isNew || !samePreview {
			if line := waCleanLine(preview, c.ShownAt); line != "" && !waDraftOrTyping(line) {
				if added, err := waKeepListLine(ctx, tx, name, c, line, ref); err != nil {
					return false, err
				} else if added {
					changed = true
				}
			}
			touched[name] = true
		}
	}

	if snap.Open != nil {
		name := strings.TrimSpace(snap.Open.Name)
		if want[name] {
			order := waDateOrder(snap.Open.Messages)
			photoSeq := map[string]int{}
			for _, m := range snap.Open.Messages {
				text := clipRunes(strings.TrimSpace(m.Text), waTextMax)
				if waPlaceholder(text) {
					text = ""
				}
				if text == "" && !m.Photo {
					continue
				}
				who := clipRunes(strings.TrimSpace(m.Who), 120)
				if m.FromMe {
					who = "You"
				} else if who == "" {
					// A one-to-one chat shows no name above a message: the other person is the chat.
					who = clipRunes(name, 120)
				}
				if q := clipRunes(strings.TrimSpace(m.Quote), waTextMax); q != "" && q != text {
					if err := waDropMisreadQuote(ctx, tx, name, strings.TrimSpace(m.When), who, q); err != nil {
						return false, err
					}
				}
				key := waKey(name, m.When, who, text)
				if text == "" {
					// Two photos sent in the same minute by the same person have no words to tell them apart: the order they
					// appear in does.
					pk := m.When + "\x1f" + who
					photoSeq[pk]++
					key = waKey(name, m.When, who, "", "photo", strconv.Itoa(photoSeq[pk]))
				}
				at, hasTime := "", 0
				if t, has, ok := waResolveOrdered(m.When, ref, order); ok {
					at, hasTime = t.UTC().Format(time.RFC3339), boolInt(has)
				}
				res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO wa_messages (chat, mkey, who, shown_at, body, from_me, seen_at, msg_at, has_time, src, photo) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'open', ?)`,
					name, key, seal(who), clipRunes(strings.TrimSpace(m.When), 40), seal(text), boolInt(m.FromMe), now, at, hasTime, boolInt(m.Photo))
				if err != nil {
					return false, err
				}
				// The preview of a photo is filled in once, by the first look that could read it (the message was kept
				// earlier without it when the picture was still being drawn).
				if m.Photo && strings.HasPrefix(m.Image, waImagePrefix) && len(m.Image) <= waImageMax {
					if up, err := tx.ExecContext(ctx, `UPDATE wa_messages SET image = ?, photo = 1 WHERE chat = ? AND mkey = ? AND image = ''`, seal(m.Image), name, key); err != nil {
						return false, err
					} else if k, _ := up.RowsAffected(); k > 0 {
						changed = true
					}
				}
				// The list copy of a message already kept from the open chat goes whether or not the open copy is new now: an
				// earlier version left the pair behind.
				if k, _ := res.RowsAffected(); k == 0 {
					if err := waDropListCopy(ctx, tx, name, text, m.FromMe, at, hasTime); err != nil {
						return false, err
					}
				}
				if k, _ := res.RowsAffected(); k > 0 {
					changed = true
					// The same words seen earlier as a latest line in the list are this message: the open copy has the real
					// time and sender, so the list copy goes.
					if err := waDropListCopy(ctx, tx, name, text, m.FromMe, at, hasTime); err != nil {
						return false, err
					}
				}
			}
			touched[name] = true
		}
	}
	for name := range touched {
		if _, err := tx.ExecContext(ctx, `UPDATE wa_messages SET image = '' WHERE chat = ? AND image <> '' AND rowid NOT IN (SELECT rowid FROM wa_messages WHERE chat = ? AND image <> '' ORDER BY rowid DESC LIMIT ?)`, name, name, waImagesKept); err != nil {
			return false, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM wa_messages WHERE chat = ? AND rowid NOT IN (SELECT rowid FROM wa_messages WHERE chat = ? ORDER BY rowid DESC LIMIT ?)`, name, name, waMessagesMax); err != nil {
			return false, err
		}
	}

	// A chat that is no longer picked is forgotten. (A chat that was never picked was not written above, so this only
	// ever removes what an earlier pick had kept.)
	rows, err := tx.QueryContext(ctx, `SELECT name FROM wa_chat`)
	if err != nil {
		return false, err
	}
	var drop []string
	for rows.Next() {
		var nm string
		if rows.Scan(&nm) == nil && !want[nm] {
			drop = append(drop, nm)
		}
	}
	rows.Close()
	for _, nm := range drop {
		if _, err := tx.ExecContext(ctx, `DELETE FROM wa_chat WHERE name = ?`, nm); err != nil {
			return false, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM wa_messages WHERE chat = ?`, nm); err != nil {
			return false, err
		}
	}
	return changed, tx.Commit()
}

// waKeepListLine keeps a new latest line seen in the chat list as a message of the thread. The thread already holds
// the same words when the chat was open while they arrived (the open copy has the real time and sender): then nothing
// is added. Returns whether a message was added.
func waKeepListLine(ctx context.Context, tx *sql.Tx, chat string, c WAChat, line string, ref time.Time) (bool, error) {
	who := "Someone"
	switch {
	case c.FromMe:
		who = "You"
	case strings.TrimSpace(c.Sender) != "":
		who = clipRunes(strings.TrimSpace(c.Sender), 120)
	case strings.TrimSpace(chat) != "":
		// A one-to-one chat: the chat's name is the other person.
		who = clipRunes(strings.TrimSpace(chat), 120)
	}
	line = clipRunes(line, waTextMax)
	at, hasTime := "", 0
	var when time.Time
	if t, has, ok := waResolve(c.ShownAt, ref); ok {
		when = t
		at, hasTime = t.UTC().Format(time.RFC3339), boolInt(has)
	} else {
		when = ref
		at, hasTime = ref.UTC().Format(time.RFC3339), 1
	}
	// Already there from an open reading? The same words, on the same side, at about the same time: the open copy has
	// the real time and sender, so the list copy is not added. Same words at another time ("ok" twice) are two messages.
	rows, err := tx.QueryContext(ctx, `SELECT body, msg_at, has_time FROM wa_messages WHERE chat = ? AND from_me = ?`, chat, boolInt(c.FromMe))
	if err != nil {
		return false, err
	}
	dup := false
	want := strings.ToLower(strings.Join(strings.Fields(line), " "))
	for rows.Next() {
		var b, mAt string
		var mHas int
		if rows.Scan(&b, &mAt, &mHas) != nil {
			continue
		}
		have := strings.ToLower(strings.Join(strings.Fields(open(b)), " "))
		if have != want && !(len(want) > 12 && strings.HasSuffix(have, want)) {
			continue
		}
		if waSameStamp(mAt, mHas, when, hasTime) {
			dup = true
			break
		}
	}
	rows.Close()
	if dup {
		return false, nil
	}
	key := waKey(chat, "list", at, who, line)
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO wa_messages (chat, mkey, who, shown_at, body, from_me, seen_at, msg_at, has_time, src) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'list')`,
		chat, key, seal(who), clipRunes(strings.TrimSpace(c.ShownAt), 40), seal(line), boolInt(c.FromMe), ref.UTC().Format(time.RFC3339Nano), at, hasTime)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// waDropMisreadQuote removes the row an earlier reader stored for a reply: the quoted message, kept as if the replier had said it
// (same chat, same printed time, same sender, and the words of the quote). Only that exact row; anything else the sender said
// in that minute stays.
func waDropMisreadQuote(ctx context.Context, tx *sql.Tx, chat, when, who, quote string) error {
	rows, err := tx.QueryContext(ctx, `SELECT mkey, who, body FROM wa_messages WHERE chat = ? AND shown_at = ? AND src = 'open' AND photo = 0`, chat, when)
	if err != nil {
		return err
	}
	var drop []string
	want := strings.ToLower(strings.Join(strings.Fields(quote), " "))
	for rows.Next() {
		var k, w, b string
		if rows.Scan(&k, &w, &b) == nil && open(w) == who && strings.ToLower(strings.Join(strings.Fields(open(b)), " ")) == want {
			drop = append(drop, k)
		}
	}
	rows.Close()
	for _, k := range drop {
		if _, err := tx.ExecContext(ctx, `DELETE FROM wa_messages WHERE chat = ? AND mkey = ?`, chat, k); err != nil {
			return err
		}
	}
	return nil
}

// waDropListCopy removes a latest line kept from the chat list when the same words now arrive from the open chat.
func waDropListCopy(ctx context.Context, tx *sql.Tx, chat, text string, fromMe bool, at string, hasTime int) error {
	rows, err := tx.QueryContext(ctx, `SELECT mkey, body, msg_at, has_time FROM wa_messages WHERE chat = ? AND src = 'list' AND from_me = ?`, chat, boolInt(fromMe))
	if err != nil {
		return err
	}
	var drop []string
	want := strings.ToLower(strings.Join(strings.Fields(text), " "))
	for rows.Next() {
		var k, b, lAt string
		var lHas int
		if rows.Scan(&k, &b, &lAt, &lHas) == nil && strings.ToLower(strings.Join(strings.Fields(open(b)), " ")) == want {
			// Only when it is the same message: the same words said at another time stay.
			if t, err := time.Parse(time.RFC3339, at); err != nil || waSameStamp(lAt, lHas, t, hasTime) {
				drop = append(drop, k)
			}
		}
	}
	rows.Close()
	for _, k := range drop {
		if _, err := tx.ExecContext(ctx, `DELETE FROM wa_messages WHERE chat = ? AND mkey = ?`, chat, k); err != nil {
			return err
		}
	}
	return nil
}

// WASeenChats lists the chat names seen in WhatsApp's list, for the picker.
func (s *Store) WASeenChats(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM wa_seen`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err == nil {
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out, rows.Err()
}

// WAChats returns what was last seen of the given picked chats.
func (s *Store) WAChats(ctx context.Context) ([]WAChat, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, preview, sender, from_me, unread, shown_at, changed_at FROM wa_chat`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WAChat
	for rows.Next() {
		var c WAChat
		var fromMe int
		if err := rows.Scan(&c.Name, &c.Preview, &c.Sender, &fromMe, &c.Unread, &c.ShownAt, &c.ChangedAt); err != nil {
			return nil, err
		}
		c.Preview, c.Sender, c.FromMe = open(c.Preview), open(c.Sender), fromMe == 1
		out = append(out, c)
	}
	return out, rows.Err()
}

// WAMessages returns the messages kept for a chat, oldest first.
func (s *Store) WAMessages(ctx context.Context, chat string) ([]WAMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT who, shown_at, body, from_me, seen_at, msg_at, has_time, src, photo, mkey, image <> '' FROM wa_messages WHERE chat = ? ORDER BY rowid`, chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WAMessage
	for rows.Next() {
		var m WAMessage
		var fromMe, hasTime, photo, hasImage int
		if err := rows.Scan(&m.Who, &m.When, &m.Text, &fromMe, &m.SeenAt, &m.At, &hasTime, &m.Src, &photo, &m.Key, &hasImage); err != nil {
			return nil, err
		}
		m.Who, m.Text, m.FromMe, m.HasTime = open(m.Who), open(m.Text), fromMe == 1, hasTime == 1
		m.Photo = photo == 1
		// Placeholders kept by an earlier version are not shown.
		if !m.Photo && waPlaceholder(m.Text) {
			continue
		}
		if m.Photo && waPlaceholder(m.Text) {
			m.Text = ""
		}
		// Only whether a preview is held: its bytes are served on their own (WAPhoto), never carried in a thread.
		if hasImage != 1 {
			m.Key = ""
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// WAPhoto returns the preview kept for one photo message of a chat, as JPEG bytes. Only a picked chat has any.
func (s *Store) WAPhoto(ctx context.Context, chat, key string) ([]byte, error) {
	var img string
	if err := s.db.QueryRowContext(ctx, `SELECT image FROM wa_messages WHERE chat = ? AND mkey = ? AND image <> ''`, chat, key).Scan(&img); err != nil {
		return nil, err
	}
	img = open(img)
	if !strings.HasPrefix(img, waImagePrefix) {
		return nil, sql.ErrNoRows
	}
	return base64.StdEncoding.DecodeString(strings.TrimPrefix(img, waImagePrefix))
}

// WAOpenCount is how many messages of a chat were read from the open conversation (not the one-line previews of the chat
// list). Loading older messages asks it after each step to know whether it has what the person asked for.
func (s *Store) WAOpenCount(ctx context.Context, chat string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM wa_messages WHERE chat = ? AND src = 'open'`, chat).Scan(&n)
	return n, err
}

// WAClear forgets everything WhatsApp left here (disconnecting).
func (s *Store) WAClear(ctx context.Context) error {
	for _, t := range []string{"wa_seen", "wa_chat", "wa_messages"} {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM `+t); err != nil {
			return err
		}
	}
	return nil
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
