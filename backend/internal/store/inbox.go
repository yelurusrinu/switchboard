package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

/**
 * The Inbox store (ROADMAP I1), ported from equal-focus's upsert rules
 * (services/sync.ts): a sync writes what the source says, and never
 * overwrites what a person decided, except when the source shows new
 * activity, which reopens the item.
 */

// Inbox item statuses, as equal-focus names them.
const (
	InboxPending = "pending"
	InboxSnoozed = "snoozed"
	InboxDone    = "done"
)

// InboxItem is one thing that needs a reply, from one source.
type InboxItem struct {
	ID          string    `json:"id"`
	Source      string    `json:"source"`
	Title       string    `json:"title"`
	Summary     string    `json:"summary"`
	Sender      string    `json:"sender,omitempty"`
	Channel     string    `json:"channel,omitempty"`
	Folder      string    `json:"folder,omitempty"`
	Priority    string    `json:"priority"`
	Group       string    `json:"group,omitempty"`
	Status      string    `json:"status"`
	Read        bool      `json:"read"`
	SnoozeUntil string    `json:"snoozeUntil,omitempty"`
	ExternalID  string    `json:"-"`
	ExternalURL string    `json:"externalUrl,omitempty"`
	FullContent string    `json:"fullContent,omitempty"`
	SourceTime  time.Time `json:"sourceTime"`
	TaskID      string    `json:"taskId,omitempty"`
	SessionID   string    `json:"sessionId,omitempty"`
	// Mentioned and Kind are worked out when the list is served (rules in
	// inbox.Categorize), so a change to the rules applies to everything.
	Mentioned bool `json:"mentioned,omitempty"`
	// Addressed: the sender spoke to you by name in what they wrote (inbox.AddressedYou).
	Addressed bool `json:"addressed,omitempty"`
	// AlwaysForYou: the sender is one you chose to always see under For you (inbox.SenderKey), so it counts as yours.
	AlwaysForYou bool   `json:"alwaysForYou,omitempty"`
	Kind         string `json:"kind,omitempty"`
	// Triage is the triage agent's read (I2), attached when served.
	Triage *InboxTriage `json:"triage,omitempty"`
	// Routine is which routine took this mail, or that none did (attached when served; see api/routine_match.go).
	Routine *RoutineOutcome `json:"routine,omitempty"`
	// Space is the group and sub-group it is filed under (attached when
	// served; see api/spaces.go).
	Space *InboxSpace `json:"space,omitempty"`
	// AwaitingSince: you wrote last at this time and they have not answered
	// (the "Sent, awaiting reply" view). Zero when the ball is with you.
	AwaitingSince *time.Time `json:"awaitingSince,omitempty"`
	// Answered is set by a sync when you wrote last: the ball is with them.
	// Such an item is moved to done (and not added if it is new).
	Answered bool `json:"-"`
	// Conn is the connection (account) it came from: "gmail" for the first
	// Gmail account, "gmail~2" for another.
	Conn string `json:"conn"`
	// HasDraft: an unsent reply is saved on the thread (shown in the list).
	HasDraft bool `json:"hasDraft,omitempty"`
	// Starred: starred (Gmail) or flagged (Outlook) from here.
	Starred bool `json:"starred,omitempty"`
	// RemindIfNoReply: comes back at SnoozeUntil if they still have not
	// answered (E1).
	RemindIfNoReply bool      `json:"remindIfNoReply,omitempty"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

const inboxColumns = `id, source, title, summary, sender, channel, folder, priority, grp, status, read, snooze_until,
	external_id, external_url, full_content, source_time, task_id, session_id, created_at, updated_at, has_draft, conn, awaiting_since, starred, remind_if_no_reply`

func scanInboxItem(row interface{ Scan(...any) error }) (*InboxItem, error) {
	var it InboxItem
	var read, draft, starred, remind int
	var sourceTime, created, updated, awaiting string
	if err := row.Scan(&it.ID, &it.Source, &it.Title, &it.Summary, &it.Sender, &it.Channel, &it.Folder, &it.Priority, &it.Group,
		&it.Status, &read, &it.SnoozeUntil, &it.ExternalID, &it.ExternalURL, &it.FullContent, &sourceTime,
		&it.TaskID, &it.SessionID, &created, &updated, &draft, &it.Conn, &awaiting, &starred, &remind); err != nil {
		return nil, err
	}
	it.Title, it.Summary, it.FullContent = open(it.Title), open(it.Summary), open(it.FullContent)
	if awaiting != "" {
		if t, err := time.Parse(time.RFC3339Nano, awaiting); err == nil {
			it.AwaitingSince = &t
		}
	}
	it.Read = read != 0
	it.Starred = starred != 0
	it.RemindIfNoReply = remind != 0
	it.HasDraft = draft != 0
	it.SourceTime, _ = time.Parse(time.RFC3339Nano, sourceTime)
	it.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	it.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return &it, nil
}

/**
 * UpsertInboxItems writes one sync's worth of items from a source.
 *
 * New items are inserted pending. Known items get the source's fields
 * refreshed (title, summary, content, priority, time) and keep the person's
 * (status, read, snooze, task and session links), unless `external_id`
 * changed: that is new activity, so the item comes back to pending and
 * unread (equal-focus's reactivation rule; a new Slack reply to a thread you
 * marked done brings it back).
 *
 * Items of that source not in this sync are marked gone: the source no
 * longer considers them waiting (you replied elsewhere). Pass complete=false
 * for a partial sync, where absence proves nothing.
 */
func (s *Store) UpsertInboxItems(ctx context.Context, conn string, items []InboxItem, complete bool) (added, reopened int, err error) {
	source := ConnKind(conn)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	// Catch-up cut-off: an item first seen now whose last message is older
	// than two days before the previous sync was not missed news, only a
	// wider read finding it (Inbox v2 A5). It is kept as done, searchable,
	// instead of flooding Waiting with old mail.
	var lastSync string
	_ = tx.QueryRowContext(ctx, `SELECT last_sync_at FROM inbox_integrations WHERE source = ?`, conn).Scan(&lastSync)
	catchUp := time.Time{}
	if t, err := time.Parse(time.RFC3339, lastSync); err == nil {
		catchUp = t.Add(-48 * time.Hour)
	}
	seen := map[string]bool{}
	for _, it := range items {
		// A row kept only from browsing a folder is not the person's: the
		// sync decides afresh, so new mail is never hidden by it.
		if _, err := tx.ExecContext(ctx, `DELETE FROM inbox_items WHERE id = ? AND grp = ?`, it.ID, browsedGroup); err != nil {
			return 0, 0, err
		}
		if !catchUp.IsZero() && it.SourceTime.Before(catchUp) {
			var exists int
			_ = tx.QueryRowContext(ctx, `SELECT 1 FROM inbox_items WHERE id = ?`, it.ID).Scan(&exists)
			if exists == 0 {
				it.Answered = false
				if _, err := tx.ExecContext(ctx, `INSERT INTO inbox_items (id, source, title, summary, sender, channel, folder, priority, grp,
					status, read, external_id, external_url, full_content, source_time, created_at, updated_at, has_draft, conn)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'done', 1, ?, ?, ?, ?, ?, ?, ?, ?)`,
					it.ID, source, seal(it.Title), seal(it.Summary), it.Sender, it.Channel, it.Folder, orDefault(it.Priority, "medium"), it.Group,
					it.ExternalID, it.ExternalURL, seal(it.FullContent), it.SourceTime.UTC().Format(time.RFC3339Nano), now, now, boolInt(it.HasDraft), conn); err != nil {
					return 0, 0, err
				}
				seen[it.ID] = true
				continue
			}
		}
		seen[it.ID] = true
		var prevExternal, prevStatus string
		err := tx.QueryRowContext(ctx, `SELECT external_id, status FROM inbox_items WHERE id = ?`, it.ID).Scan(&prevExternal, &prevStatus)
		sourceTime := it.SourceTime.UTC().Format(time.RFC3339Nano)
		switch {
		case errors.Is(err, sql.ErrNoRows) && it.Answered:
			// Nothing waiting on you: kept as done, awaiting their reply, so
			// "Sent, awaiting reply" lists it; never in Waiting on you.
			if _, err := tx.ExecContext(ctx, `INSERT INTO inbox_items (id, source, title, summary, sender, channel, folder, priority, grp,
				status, read, external_id, external_url, full_content, source_time, created_at, updated_at, has_draft, conn, awaiting_since)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'done', 1, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				it.ID, source, seal(it.Title), seal(it.Summary), it.Sender, it.Channel, it.Folder, orDefault(it.Priority, "medium"), it.Group,
				it.ExternalID, it.ExternalURL, seal(it.FullContent), sourceTime, now, now, boolInt(it.HasDraft), conn, sourceTime); err != nil {
				return 0, 0, err
			}
		case errors.Is(err, sql.ErrNoRows):
			if _, err := tx.ExecContext(ctx, `INSERT INTO inbox_items (id, source, title, summary, sender, channel, folder, priority, grp,
				status, read, external_id, external_url, full_content, source_time, created_at, updated_at, has_draft, conn)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', 0, ?, ?, ?, ?, ?, ?, ?, ?)`,
				it.ID, source, seal(it.Title), seal(it.Summary), it.Sender, it.Channel, it.Folder, orDefault(it.Priority, "medium"), it.Group,
				it.ExternalID, it.ExternalURL, seal(it.FullContent), sourceTime, now, now, boolInt(it.HasDraft), conn); err != nil {
				return 0, 0, err
			}
			added++
		case err != nil:
			return 0, 0, err
		default:
			reactivate := it.ExternalID != "" && it.ExternalID != prevExternal && prevStatus != InboxPending
			q := `UPDATE inbox_items SET title = ?, summary = ?, sender = ?, channel = ?, folder = ?, priority = ?, grp = ?,
				external_id = ?, external_url = ?, full_content = ?, source_time = ?, gone = 0, updated_at = ?, has_draft = ?`
			args := []any{seal(it.Title), seal(it.Summary), it.Sender, it.Channel, it.Folder, orDefault(it.Priority, "medium"), it.Group,
				it.ExternalID, it.ExternalURL, seal(it.FullContent), sourceTime, now, boolInt(it.HasDraft)}
			if it.Answered {
				// You replied: done, with the thread as it now stands. A later
				// message from them changes external_id and reopens it.
				if prevStatus == InboxPending {
					q += `, status = 'done'`
				}
				q += `, awaiting_since = ?`
				args = append(args, sourceTime)
			} else if reactivate {
				q += `, status = 'pending', read = 0, snooze_until = '', awaiting_since = ''`
				reopened++
			} else if it.ExternalID != prevExternal {
				q += `, read = 0, awaiting_since = ''`
			} else {
				q += `, awaiting_since = ''`
			}
			q += ` WHERE id = ?`
			args = append(args, it.ID)
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return 0, 0, err
			}
		}
	}
	if complete {
		rows, err := tx.QueryContext(ctx, `SELECT id FROM inbox_items WHERE conn = ? AND gone = 0 AND status = 'pending'`, conn)
		if err != nil {
			return 0, 0, err
		}
		var stale []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err == nil && !seen[id] {
				stale = append(stale, id)
			}
		}
		rows.Close()
		for _, id := range stale {
			if _, err := tx.ExecContext(ctx, `UPDATE inbox_items SET gone = 1, updated_at = ? WHERE id = ?`, now, id); err != nil {
				return 0, 0, err
			}
		}
	}
	return added, reopened, tx.Commit()
}

// WakeSnoozedInboxItems moves snoozed items whose time has come back to pending.
func (s *Store) WakeSnoozedInboxItems(ctx context.Context, now time.Time) (int, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE inbox_items SET status = 'pending', snooze_until = '', updated_at = ?
		WHERE status = 'snoozed' AND snooze_until <> '' AND snooze_until <= ?`,
		now.UTC().Format(time.RFC3339Nano), now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// InboxItems lists items that are still waiting in their source, newest first.
func (s *Store) InboxItems(ctx context.Context) ([]*InboxItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+inboxColumns+` FROM inbox_items WHERE gone = 0 ORDER BY source_time DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*InboxItem{}
	for rows.Next() {
		it, err := scanInboxItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// InboxItem reads one item.
func (s *Store) InboxItem(ctx context.Context, id string) (*InboxItem, error) {
	return scanInboxItem(s.db.QueryRowContext(ctx, `SELECT `+inboxColumns+` FROM inbox_items WHERE id = ?`, id))
}

// InboxPatch is a person's change to an item. Nil fields are left alone.
type InboxPatch struct {
	Status      *string `json:"status,omitempty"`
	Read        *bool   `json:"read,omitempty"`
	SnoozeUntil *string `json:"snoozeUntil,omitempty"`
	TaskID      *string `json:"-"`
	SessionID   *string `json:"-"`
}

// PatchInboxItem applies a person's change.
func (s *Store) PatchInboxItem(ctx context.Context, id string, p InboxPatch) (*InboxItem, error) {
	sets := []string{"updated_at = ?"}
	args := []any{time.Now().UTC().Format(time.RFC3339Nano)}
	if p.Status != nil {
		switch *p.Status {
		case InboxPending, InboxSnoozed, InboxDone:
		default:
			return nil, errors.New("unknown status")
		}
		sets = append(sets, "status = ?")
		args = append(args, *p.Status)
		// Snoozing or reopening mail found in a folder makes it the
		// person's: listed like any other from now on.
		if *p.Status != InboxDone {
			sets = append(sets, "gone = CASE WHEN grp = '"+browsedGroup+"' THEN 0 ELSE gone END", "grp = CASE WHEN grp = '"+browsedGroup+"' THEN '' ELSE grp END")
		}
		if *p.Status != InboxSnoozed {
			sets = append(sets, "snooze_until = ''")
		}
	}
	if p.SnoozeUntil != nil {
		sets = append(sets, "snooze_until = ?")
		args = append(args, *p.SnoozeUntil)
	}
	if p.Read != nil {
		sets = append(sets, "read = ?")
		args = append(args, boolInt(*p.Read))
	}
	if p.TaskID != nil {
		sets = append(sets, "task_id = ?")
		args = append(args, *p.TaskID)
	}
	if p.SessionID != nil {
		sets = append(sets, "session_id = ?")
		args = append(args, *p.SessionID)
	}
	args = append(args, id)
	res, err := s.db.ExecContext(ctx, `UPDATE inbox_items SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, sql.ErrNoRows
	}
	return s.InboxItem(ctx, id)
}

// InboxIntegration is a connected source, without its tokens.
type InboxIntegration struct {
	Source        string            `json:"source"`
	Account       string            `json:"account"`
	Config        map[string]string `json:"config"`
	Settings      InboxSettings     `json:"settings"`
	Status        string            `json:"status"`
	Error         string            `json:"error,omitempty"`
	LastSyncAt    string            `json:"lastSyncAt,omitempty"`
	LastSyncCount int               `json:"lastSyncCount"`
	ConnectedAt   string            `json:"connectedAt"`
	// LastComplete: the last sync read its whole window. LastCompleteAt:
	// when one last did (Inbox v2 A5, "nothing missed").
	LastComplete   bool   `json:"lastComplete"`
	LastCompleteAt string `json:"lastCompleteAt,omitempty"`
}

// PutInboxIntegration records a connection (tokens go to the keychain, not here).
func (s *Store) PutInboxIntegration(ctx context.Context, in InboxIntegration) error {
	cfg, _ := json.Marshal(in.Config)
	_, err := s.db.ExecContext(ctx, `INSERT INTO inbox_integrations (source, account, config, status, error, connected_at)
		VALUES (?, ?, ?, 'connected', '', ?)
		ON CONFLICT(source) DO UPDATE SET account = excluded.account, config = excluded.config, status = 'connected', error = ''`,
		in.Source, in.Account, string(cfg), time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return err
	}
	// Reconnecting an account that was disconnected: bring back what it had
	// (leave-out rules, labels, channels). Only into a row with no settings
	// of its own, so a live connection's choices are never overwritten.
	_, err = s.db.ExecContext(ctx, `UPDATE inbox_integrations SET settings = (
			SELECT settings FROM inbox_saved_settings WHERE kind = ? AND account = ?)
		WHERE source = ? AND settings IN ('', '{}', 'null')
			AND EXISTS (SELECT 1 FROM inbox_saved_settings WHERE kind = ? AND account = ?)`,
		ConnKind(in.Source), savedAccount(in.Account), in.Source, ConnKind(in.Source), savedAccount(in.Account))
	return err
}

func savedAccount(account string) string { return strings.ToLower(strings.TrimSpace(account)) }

// InboxIntegrations lists connected sources.
func (s *Store) InboxIntegrations(ctx context.Context) ([]InboxIntegration, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT source, account, config, settings, status, error, last_sync_at, last_sync_count, connected_at, last_complete, last_complete_at FROM inbox_integrations ORDER BY source`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InboxIntegration{}
	for rows.Next() {
		var in InboxIntegration
		var cfg, settings string
		var complete int
		if err := rows.Scan(&in.Source, &in.Account, &cfg, &settings, &in.Status, &in.Error, &in.LastSyncAt, &in.LastSyncCount, &in.ConnectedAt, &complete, &in.LastCompleteAt); err != nil {
			return nil, err
		}
		in.Config = map[string]string{}
		_ = json.Unmarshal([]byte(cfg), &in.Config)
		_ = json.Unmarshal([]byte(settings), &in.Settings)
		in.LastComplete = complete != 0
		out = append(out, in)
	}
	return out, rows.Err()
}

// RecordInboxCompleteness notes whether a successful sync read its whole
// window (the "nothing missed" check).
func (s *Store) RecordInboxCompleteness(ctx context.Context, source string, complete bool) error {
	if complete {
		_, err := s.db.ExecContext(ctx, `UPDATE inbox_integrations SET last_complete = 1, last_complete_at = ? WHERE source = ?`, time.Now().UTC().Format(time.RFC3339), source)
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE inbox_integrations SET last_complete = 0 WHERE source = ?`, source)
	return err
}

// RecordInboxSync stores a sync's outcome for a source.
func (s *Store) RecordInboxSync(ctx context.Context, source string, count int, syncErr error) error {
	status, msg := "connected", ""
	if syncErr != nil {
		status, msg = "error", syncErr.Error()
	}
	_, err := s.db.ExecContext(ctx, `UPDATE inbox_integrations SET status = ?, error = ?,
		last_sync_at = CASE WHEN ? = '' THEN ? ELSE last_sync_at END,
		last_sync_count = CASE WHEN ? = '' THEN ? ELSE last_sync_count END WHERE source = ?`,
		status, msg, msg, time.Now().UTC().Format(time.RFC3339), msg, count, source)
	return err
}

// DeleteInboxIntegration disconnects one connection and drops its items.
func (s *Store) DeleteInboxIntegration(ctx context.Context, source string) error {
	// Keep its settings for when the same account comes back.
	var account, settings string
	if err := s.db.QueryRowContext(ctx, `SELECT account, settings FROM inbox_integrations WHERE source = ?`, source).Scan(&account, &settings); err == nil &&
		savedAccount(account) != "" && settings != "" && settings != "{}" && settings != "null" {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO inbox_saved_settings (kind, account, settings, saved_at) VALUES (?, ?, ?, ?)
			ON CONFLICT(kind, account) DO UPDATE SET settings = excluded.settings, saved_at = excluded.saved_at`,
			ConnKind(source), savedAccount(account), settings, time.Now().UTC().Format(time.RFC3339)); err != nil {
			return err
		}
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM inbox_items WHERE conn = ?`, source); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM inbox_integrations WHERE source = ?`, source)
	return err
}

func orDefault(v, d string) string {
	if strings.TrimSpace(v) == "" {
		return d
	}
	return v
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

/**
 * InboxSettings is what a person chose to sync from a source.
 *
 * Zero values are the defaults, so a source connected before settings
 * existed behaves as it did: Gmail's inbox only; Slack DMs and mentions on.
 */
type InboxSettings struct {
	// Gmail label ids to pull from. Empty means ["INBOX"].
	Labels []string `json:"labels,omitempty"`
	// Slack: leave out direct messages / @mentions. Off-switches, so the
	// zero value keeps both on.
	NoDMs      bool `json:"noDMs,omitempty"`
	NoMentions bool `json:"noMentions,omitempty"`
	// Slack: leave out @here / @channel / @everyone (on by default).
	NoGroupMentions bool `json:"noGroupMentions,omitempty"`
	// Slack channel ids to watch: any message nobody answered, not only
	// mentions of you.
	Channels []string `json:"channels,omitempty"`
	// Names for the chosen labels and channels, so the rail can show them
	// without asking the source.
	Names map[string]string `json:"names,omitempty"`
	// How far back to look, 1 to 30 days. Zero means 7.
	WindowDays int `json:"windowDays,omitempty"`
	// Senders or channels whose items are hidden (lower-case match on the
	// sender name, email address or channel name).
	Muted []string `json:"muted,omitempty"`
	// NoAI keeps this account's message text away from the AI provider:
	// no triage, summaries or drafts, and the assistant sees senders and
	// subjects only (Inbox v2 privacy rule P5). Off by default.
	NoAI bool `json:"noAI,omitempty"`
	// KeepDays: how long this Mac keeps the account's messages (0 = 90).
	// Older done items are deleted locally; nothing is deleted at the source.
	KeepDays int `json:"keepDays,omitempty"`
	// ArchiveOnDone: marking an item done here also archives the thread in
	// Gmail or moves the message to Archive in Outlook (two-way, A4). Off
	// by default; reopening it here moves it back to the inbox.
	ArchiveOnDone bool `json:"archiveOnDone,omitempty"`
	// Signature: added below new emails and replies from this account
	// (plain text; editable in the composer before sending).
	Signature string `json:"signature,omitempty"`
	// Pinned: Gmail labels or Outlook folders (ids; names in Names) shown
	// next to Inbox in the left bar and read live when opened. Not synced
	// into Waiting on you, so a busy label does not fill the inbox.
	Pinned []string `json:"pinned,omitempty"`
}

// PutInboxSettings stores a source's settings.
func (s *Store) PutInboxSettings(ctx context.Context, source string, st InboxSettings) error {
	raw, _ := json.Marshal(st)
	res, err := s.db.ExecContext(ctx, `UPDATE inbox_integrations SET settings = ? WHERE source = ?`, string(raw), source)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// InboxSettingsFor reads a source's settings (defaults when not connected).
func (s *Store) InboxSettingsFor(ctx context.Context, source string) InboxSettings {
	var raw string
	var st InboxSettings
	if err := s.db.QueryRowContext(ctx, `SELECT settings FROM inbox_integrations WHERE source = ?`, source).Scan(&raw); err == nil {
		_ = json.Unmarshal([]byte(raw), &st)
	}
	return st
}

// DoneInboxItems marks items done in bulk (a folder's "mark all done").
func (s *Store) DoneInboxItems(ctx context.Context, ids []string) (int, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	n := 0
	for _, id := range ids {
		res, err := s.db.ExecContext(ctx, `UPDATE inbox_items SET status = 'done', snooze_until = '', updated_at = ? WHERE id = ? AND status <> 'done'`, now, id)
		if err != nil {
			return n, err
		}
		k, _ := res.RowsAffected()
		n += int(k)
	}
	return n, nil
}

// ConnKind is a connection's source kind: "gmail~2" → "gmail".
func ConnKind(conn string) string {
	if i := strings.IndexByte(conn, '~'); i >= 0 {
		return conn[:i]
	}
	return conn
}

// ConnSuffix is what a connection adds to ids and keys: "gmail~2" → "~2",
// the first account → "".
func ConnSuffix(conn string) string {
	if i := strings.IndexByte(conn, '~'); i >= 0 {
		return conn[i:]
	}
	return ""
}

// SplitItemID separates an item id from its connection suffix:
// "gmail-thread-abc~2" → ("gmail-thread-abc", "~2").
func SplitItemID(id string) (base, suffix string) {
	if i := strings.LastIndexByte(id, '~'); i >= 0 {
		return id[:i], id[i:]
	}
	return id, ""
}

// PurgeInboxItems deletes one connection's items locally, with their
// summaries and triage reads: all of them (olderThan zero), or only done
// ones whose last message is older. Nothing is deleted at the source.
func (s *Store) PurgeInboxItems(ctx context.Context, conn string, olderThan time.Time) (int, error) {
	where := `(conn = ? OR (conn = '' AND source = ?))`
	args := []any{conn, conn}
	if !olderThan.IsZero() {
		where += ` AND status = 'done' AND task_id = '' AND source_time < ?`
		args = append(args, olderThan.UTC().Format(time.RFC3339Nano))
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, t := range []string{"inbox_summaries", "inbox_triage"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+t+` WHERE item_id IN (SELECT id FROM inbox_items WHERE `+where+`)`, args...); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM inbox_items WHERE `+where, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), tx.Commit()
}

// SetInboxExternalID records the source's new id for an item's latest
// message (Outlook gives a moved message a new id).
func (s *Store) SetInboxExternalID(ctx context.Context, id, external string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE inbox_items SET external_id = ? WHERE id = ?`, external, id)
	return err
}

// SetInboxStarred records a star made here.
func (s *Store) SetInboxStarred(ctx context.Context, id string, starred bool) error {
	// Saving something found by browsing makes it the person's: listed
	// (under Saved and Done) like any other from now on.
	if starred {
		_, err := s.db.ExecContext(ctx, `UPDATE inbox_items SET starred = 1, gone = CASE WHEN grp = '`+browsedGroup+`' THEN 0 ELSE gone END,
			grp = CASE WHEN grp = '`+browsedGroup+`' THEN '' ELSE grp END WHERE id = ?`, id)
		return err
	}
	// A chat saved from the browser and unsaved again goes back to being
	// only browsed (out of Done). Rows the browser made have no stored
	// conversation (a sync always writes one); a task or session link means
	// the person made it theirs, so it stays.
	if _, err := s.db.ExecContext(ctx, `UPDATE inbox_items SET starred = 0, gone = 1, grp = '`+browsedGroup+`'
		WHERE id = ? AND status = 'done' AND source IN ('slack', 'teams') AND full_content = ''
		AND task_id = '' AND session_id = ''`, id); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE inbox_items SET starred = ? WHERE id = ?`, boolInt(starred), id)
	return err
}

// SetInboxGone hides an item that was archived or deleted at the source (or
// brings it back), without changing what the person decided about it.
func (s *Store) SetInboxGone(ctx context.Context, id string, gone bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE inbox_items SET gone = ?, updated_at = ? WHERE id = ?`, boolInt(gone), time.Now().UTC().Format(time.RFC3339Nano), id)
	return err
}

// AllInboxItems lists everything stored, archived and deleted ones too
// (search), newest first.
func (s *Store) AllInboxItems(ctx context.Context) ([]*InboxItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+inboxColumns+` FROM inbox_items ORDER BY source_time DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*InboxItem
	for rows.Next() {
		it, err := scanInboxItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// browsedGroup marks rows kept only from browsing a folder.
const browsedGroup = "browsed"

// KeepBrowsedItems stores items listed from a folder (Inbox v2, B2) that are
// not stored yet, so opening one works like any other (source actions,
// search). They are kept out of Waiting and Done (gone), and are removed
// with the account's other done items by Keep days. Items already stored
// are left as the person has them, apart from the star.
func (s *Store) KeepBrowsedItems(ctx context.Context, items []InboxItem) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, it := range items {
		res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO inbox_items (id, source, title, summary, sender, channel, folder, priority, grp,
			status, read, external_id, external_url, full_content, source_time, created_at, updated_at, has_draft, conn, gone, starred)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'done', ?, ?, ?, '', ?, ?, ?, ?, ?, 1, ?)`,
			it.ID, it.Source, seal(it.Title), seal(it.Summary), it.Sender, it.Channel, it.Folder, orDefault(it.Priority, "medium"), browsedGroup,
			boolInt(it.Read), it.ExternalID, it.ExternalURL, it.SourceTime.UTC().Format(time.RFC3339Nano), now, now, boolInt(it.HasDraft), it.Conn, boolInt(it.Starred))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			if _, err := s.db.ExecContext(ctx, `UPDATE inbox_items SET starred = ? WHERE id = ?`, boolInt(it.Starred), it.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// WakeUnansweredInboxItems (Inbox v2, E1): an item you asked to be reminded
// about if nobody answered (snoozed with remind-if-no-reply) comes back as
// waiting at its time only if they still have not answered: awaiting_since
// still set. If they replied, the sync already made it pending (reactivated),
// so there is nothing to do.
func (s *Store) WakeUnansweredInboxItems(ctx context.Context, now time.Time) (int, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE inbox_items SET status = 'pending', snooze_until = '', remind_if_no_reply = 0, updated_at = ?
		WHERE remind_if_no_reply = 1 AND snooze_until <> '' AND snooze_until <= ? AND status = 'done' AND awaiting_since <> ''`,
		now.UTC().Format(time.RFC3339Nano), now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	// A reminder whose time came after they replied is spent.
	_, _ = s.db.ExecContext(ctx, `UPDATE inbox_items SET remind_if_no_reply = 0, snooze_until = '' WHERE remind_if_no_reply = 1 AND snooze_until <> '' AND snooze_until <= ?`, now.UTC().Format(time.RFC3339Nano))
	return int(n), nil
}

// SetReplyReminder asks for an item to come back at `at` if still unanswered
// (empty clears it). The item stays out of Waiting until then.
func (s *Store) SetReplyReminder(ctx context.Context, id string, at time.Time) error {
	if at.IsZero() {
		_, err := s.db.ExecContext(ctx, `UPDATE inbox_items SET remind_if_no_reply = 0, snooze_until = CASE WHEN status = 'snoozed' THEN snooze_until ELSE '' END WHERE id = ?`, id)
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE inbox_items SET remind_if_no_reply = 1, snooze_until = ?, updated_at = ? WHERE id = ?`,
		at.UTC().Format(time.RFC3339Nano), time.Now().UTC().Format(time.RFC3339Nano), id)
	return err
}
