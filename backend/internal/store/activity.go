package store

import (
	"context"
	"strings"
	"time"
)

/**
 * InboxActivity is one thing the person did with an Inbox item: marked it
 * done, snoozed it, replied (and how: typed, drafted by the assistant), handed
 * it to an agent (and which session), made a task, muted the sender.
 *
 * It is what the pet learns from: which senders and kinds of mail are done at
 * once, which go to an agent and to which one, which wait. Kept on this
 * machine with the rest of the Inbox; only the person's own actions.
 */
type InboxActivity struct {
	ID           int64     `json:"id"`
	ItemID       string    `json:"itemId"`
	Source       string    `json:"source"`
	Action       string    `json:"action"`
	Sender       string    `json:"sender,omitempty"`
	SenderDomain string    `json:"senderDomain,omitempty"`
	Folder       string    `json:"folder,omitempty"`
	Category     string    `json:"category,omitempty"`
	Subject      string    `json:"subject,omitempty"`
	SessionID    string    `json:"sessionId,omitempty"`
	Via          string    `json:"via,omitempty"`
	SecondsOpen  int       `json:"secondsOpen,omitempty"`
	Note         string    `json:"note,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

// Actions the Inbox records.
var InboxActions = map[string]bool{
	"done": true, "reopen": true, "snooze": true, "read": true, "unread": true, "task": true, "reply": true,
	"forward": true, "handover": true, "mute": true, "summary": true, "open": true, "why": true,
}

// AddInboxActivity records an action.
func (s *Store) AddInboxActivity(ctx context.Context, a InboxActivity) error {
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now()
	}
	if a.SenderDomain == "" {
		a.SenderDomain = DomainOf(a.Sender)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO inbox_activity (item_id, source, action, sender, sender_domain, folder, category, subject, session_id, via, seconds_open, note, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ItemID, a.Source, a.Action, a.Sender, a.SenderDomain, a.Folder, a.Category, seal(truncateText(a.Subject, 300)), a.SessionID, a.Via, a.SecondsOpen, seal(truncateText(a.Note, 2000)),
		a.CreatedAt.UTC().Format(time.RFC3339Nano))
	return err
}

// InboxActivitySince lists actions newest first.
func (s *Store) InboxActivitySince(ctx context.Context, since time.Time, limit int) ([]InboxActivity, error) {
	if limit <= 0 || limit > 5000 {
		limit = 500
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, item_id, source, action, sender, sender_domain, folder, category, subject, session_id, via, seconds_open, note, created_at
		FROM inbox_activity WHERE created_at >= ? ORDER BY created_at DESC LIMIT ?`, since.UTC().Format(time.RFC3339Nano), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []InboxActivity
	for rows.Next() {
		var a InboxActivity
		var at string
		if err := rows.Scan(&a.ID, &a.ItemID, &a.Source, &a.Action, &a.Sender, &a.SenderDomain, &a.Folder, &a.Category, &a.Subject, &a.SessionID, &a.Via, &a.SecondsOpen, &a.Note, &at); err != nil {
			return nil, err
		}
		a.Subject, a.Note = open(a.Subject), open(a.Note)
		a.CreatedAt, _ = time.Parse(time.RFC3339Nano, at)
		out = append(out, a)
	}
	return out, rows.Err()
}

// DomainOf is the part after @ in an address found in s ("Rajvi <r@hdfc.bank.in>" -> "hdfc.bank.in").
func DomainOf(s string) string {
	at := strings.LastIndex(s, "@")
	if at < 0 {
		return ""
	}
	d := s[at+1:]
	if end := strings.IndexAny(d, "> \t,"); end >= 0 {
		d = d[:end]
	}
	return strings.ToLower(strings.TrimSpace(d))
}

func truncateText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
