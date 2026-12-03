package store

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// This file must sort after fieldlog.go: init order follows file names, and 903 alters the voice_log table that 902 creates.
func init() {
	migrations = append(migrations, migration{
		version: 903,
		name:    "voice_intelligence",
		stmts: []string{
			`CREATE TABLE IF NOT EXISTS voice_people (
				id TEXT PRIMARY KEY,
				org TEXT NOT NULL,
				name TEXT NOT NULL,
				role TEXT NOT NULL DEFAULT '',
				lang TEXT NOT NULL DEFAULT 'en',
				focus TEXT NOT NULL DEFAULT '',
				about TEXT NOT NULL DEFAULT ''
			)`,
			`CREATE TABLE IF NOT EXISTS voice_person_stats (
				person TEXT NOT NULL,
				kind TEXT NOT NULL,
				key TEXT NOT NULL,
				count INTEGER NOT NULL DEFAULT 0,
				last_at TEXT NOT NULL,
				PRIMARY KEY (person, kind, key)
			)`,
			`CREATE TABLE IF NOT EXISTS voice_source_feedback (
				doc_id TEXT PRIMARY KEY,
				used INTEGER NOT NULL DEFAULT 0,
				confirmed INTEGER NOT NULL DEFAULT 0,
				cancelled INTEGER NOT NULL DEFAULT 0
			)`,
			`ALTER TABLE voice_log ADD COLUMN person TEXT NOT NULL DEFAULT ''`,
		},
	})
}

type Person struct {
	ID    string `json:"id"`
	Org   string `json:"org"`
	Name  string `json:"name"`
	Role  string `json:"role"`
	Lang  string `json:"lang"`
	Focus string `json:"focus"`
	About string `json:"about"`
}

type StatCount struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

type PersonProfile struct {
	Person    Person      `json:"person"`
	Languages []StatCount `json:"languages"`
	Topics    []StatCount `json:"topics"`
	Recent    []VoiceLine `json:"recent"`
	Turns     int         `json:"turns"`
}

func (s *Store) People(ctx context.Context) ([]Person, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, org, name, role, lang, focus, about FROM voice_people ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Person
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Org, &p.Name, &p.Role, &p.Lang, &p.Focus, &p.About); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) PersonByID(ctx context.Context, id string) (Person, bool) {
	var p Person
	err := s.db.QueryRowContext(ctx, `SELECT id, org, name, role, lang, focus, about FROM voice_people WHERE id = ?`, id).
		Scan(&p.ID, &p.Org, &p.Name, &p.Role, &p.Lang, &p.Focus, &p.About)
	return p, err == nil
}

func (s *Store) BumpPersonStat(ctx context.Context, person, kind, key string) {
	key = strings.TrimSpace(key)
	if person == "" || key == "" {
		return
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO voice_person_stats (person, kind, key, count, last_at) VALUES (?, ?, ?, 1, ?)
		ON CONFLICT(person, kind, key) DO UPDATE SET count = count + 1, last_at = excluded.last_at`, person, kind, key, nowStamp())
}

func (s *Store) personStats(ctx context.Context, person, kind string, limit int) []StatCount {
	rows, err := s.db.QueryContext(ctx, `SELECT key, count FROM voice_person_stats WHERE person = ? AND kind = ? ORDER BY count DESC, last_at DESC LIMIT ?`, person, kind, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []StatCount
	for rows.Next() {
		var c StatCount
		if rows.Scan(&c.Key, &c.Count) == nil {
			out = append(out, c)
		}
	}
	return out
}

func (s *Store) Profile(ctx context.Context, id string) (PersonProfile, bool) {
	p, ok := s.PersonByID(ctx, id)
	if !ok {
		return PersonProfile{}, false
	}
	pr := PersonProfile{Person: p, Languages: s.personStats(ctx, id, "lang", 4), Topics: s.personStats(ctx, id, "topic", 6)}
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM voice_log WHERE person = ? AND role = 'user' AND ` + inPack, id).Scan(&pr.Turns)
	rows, err := s.db.QueryContext(ctx, `SELECT session, role, text, lang, created_at FROM voice_log WHERE person = ? AND role = 'user' AND ` + inPack + ` ORDER BY id DESC LIMIT 5`, id)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var l VoiceLine
			if rows.Scan(&l.Session, &l.Role, &l.Text, &l.Lang, &l.CreatedAt) == nil {
				pr.Recent = append(pr.Recent, l)
			}
		}
	}
	return pr, true
}

func (s *Store) LogVoiceAs(ctx context.Context, session, person, role, text, lang string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if s.VoiceConfig(ctx, "mask_personal") != "off" {
		text = MaskPersonal(text)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO voice_log (session, person, role, text, lang, created_at) VALUES (?, ?, ?, ?, ?, ?)`, session, person, role, text, lang, nowStamp())
	return err
}

type Feedback struct {
	Used      int `json:"used"`
	Confirmed int `json:"confirmed"`
	Cancelled int `json:"cancelled"`
}

// RecordFeedback counts how a source fared: column is used, confirmed or cancelled.
func (s *Store) RecordFeedback(ctx context.Context, ids []string, column string) {
	switch column {
	case "used", "confirmed", "cancelled":
	default:
		return
	}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id == "" {
			continue
		}
		_, _ = s.db.ExecContext(ctx, `INSERT INTO voice_source_feedback (doc_id, `+column+`) VALUES (?, 1)
			ON CONFLICT(doc_id) DO UPDATE SET `+column+` = `+column+` + 1`, id)
	}
}

func (s *Store) FeedbackMap(ctx context.Context) map[string]Feedback {
	out := map[string]Feedback{}
	rows, err := s.db.QueryContext(ctx, `SELECT doc_id, used, confirmed, cancelled FROM voice_source_feedback`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var f Feedback
		if rows.Scan(&id, &f.Used, &f.Confirmed, &f.Cancelled) == nil {
			out[id] = f
		}
	}
	return out
}

// FeedbackBoost is the ranking multiplier a source earns: sources behind confirmed actions rise, cancelled ones sink.
func FeedbackBoost(f Feedback) float64 {
	b := 1 + 0.15*math.Log1p(float64(f.Confirmed)) - 0.12*math.Log1p(float64(f.Cancelled))
	return math.Max(0.6, math.Min(1.6, b))
}

// RecordTexts turns tickets, incidents, work orders and faults into searchable history.
func (s *Store) RecordTexts(ctx context.Context) []TextSource {
	var out []TextSource
	add := func(q, kind string) {
		rows, err := s.db.QueryContext(ctx, q)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var t TextSource
			var target, status string
			if rows.Scan(&t.ID, &t.Title, &t.Body, &target, &status, &t.UpdatedAt) == nil {
				t.Kind, t.Lang, t.Authority = kind, "en", 1
				t.Source = strings.TrimSpace(target + " · " + status)
				t.IndexEN = target
				out = append(out, t)
			}
		}
	}
	add(`SELECT id, title, notes, asset_id, status, created_at FROM field_work_orders`, "record")
	add(`SELECT id, title, notes, '', status, created_at FROM field_tickets`, "record")
	add(`SELECT id, description, code, asset_id, severity, created_at FROM field_faults`, "record")
	return out
}

// LearnFromAction writes what was done, and why, as knowledge the next search can find.
func (s *Store) LearnFromAction(ctx context.Context, org, who string, a VoiceAction, notes string) (FieldDoc, error) {
	body := fmt.Sprintf("On %s, %s: %s", time.Now().Format("2 Jan 2006"), orDefault(who, "a team member"), a.Readback)
	if notes = strings.TrimSpace(notes); notes != "" {
		body += " Notes: " + notes
	}
	if ev := strings.Trim(string(a.Evidence), "[]\""); ev != "" {
		body += " Based on: " + strings.ReplaceAll(ev, `","`, ", ") + "."
	}
	d := FieldDoc{ID: "LRN-" + strings.ToUpper(uuid.NewString()[:6]), Org: org, Kind: "learned", Title: "Learned: " + a.Readback, Lang: "en", Authority: 1, Source: "Learned from a confirmed action", UpdatedAt: nowStamp(), Body: body}
	_, err := s.db.ExecContext(ctx, `INSERT INTO field_docs (id, org, kind, title, lang, authority, source, updated_at, body, index_en) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '')`,
		d.ID, d.Org, d.Kind, d.Title, d.Lang, d.Authority, d.Source, d.UpdatedAt, d.Body)
	return d, err
}

func (s *Store) LearnedDocs(ctx context.Context, limit int) []FieldDoc {
	rows, err := s.db.QueryContext(ctx, `SELECT id, org, kind, title, lang, authority, source, updated_at, body FROM field_docs WHERE kind IN ('learned', 'captured') AND ` + inPack + ` ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []FieldDoc
	for rows.Next() {
		var d FieldDoc
		if rows.Scan(&d.ID, &d.Org, &d.Kind, &d.Title, &d.Lang, &d.Authority, &d.Source, &d.UpdatedAt, &d.Body) == nil {
			out = append(out, d)
		}
	}
	return out
}

type Recurrence struct {
	Key   string   `json:"key"`
	Count int      `json:"count"`
	IDs   []string `json:"ids"`
	First string   `json:"first"`
	Last  string   `json:"last"`
	Open  bool     `json:"open"`
	Note  string   `json:"note"`
}

type Briefing struct {
	Degraded  []FieldAsset  `json:"degraded"`
	LowStock  []FieldStock  `json:"lowStock"`
	Open      []FieldRecord `json:"open"`
	Pending   []VoiceAction `json:"pending"`
	Recurring []Recurrence  `json:"recurring"`
	Learned   []FieldDoc    `json:"learned"`
	Generated string        `json:"generated"`
}

var closedStatus = map[string]bool{"done": true, "closed": true, "resolved": true, "logged": false}

// RecurringProblems groups the last year of records by the pack's watch keys; two or more is a pattern.
func (s *Store) RecurringProblems(ctx context.Context, watch []string, st FieldState) []Recurrence {
	cutoff := time.Now().AddDate(-1, 0, 0)
	all := append(append(append([]FieldRecord{}, st.WorkOrders...), st.Tickets...), st.Faults...)
	degraded := map[string]bool{}
	for _, a := range st.Assets {
		if a.Status == "degraded" || a.Status == "down" {
			degraded[strings.ToLower(a.ID)] = true
		}
	}
	var out []Recurrence
	for _, key := range watch {
		k := strings.ToLower(key)
		r := Recurrence{Key: key}
		for _, rec := range all {
			ts, err := time.Parse(time.RFC3339, rec.CreatedAt)
			if err != nil || ts.Before(cutoff) {
				continue
			}
			hay := strings.ToLower(rec.AssetID + " " + rec.Code + " " + rec.Title + " " + rec.Notes)
			if !strings.Contains(hay, k) {
				continue
			}
			r.Count++
			r.IDs = append(r.IDs, rec.ID)
			d := rec.CreatedAt[:10]
			if r.First == "" || d < r.First {
				r.First = d
			}
			if d > r.Last {
				r.Last = d
			}
			if !closedStatus[rec.Status] {
				r.Open = true
			}
		}
		if degraded[k] {
			r.Open = true
		}
		if r.Count >= 2 {
			r.Note = fmt.Sprintf("%s has come up %d times since %s", key, r.Count, r.First)
			if degraded[k] {
				r.Note += " and is degraded right now"
			}
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out
}

func (s *Store) Briefing(ctx context.Context) (Briefing, error) {
	b := Briefing{Generated: nowStamp()}
	st, err := s.FieldStateAll(ctx)
	if err != nil {
		return b, err
	}
	for _, a := range st.Assets {
		if a.Status != "healthy" && a.Status != "running" {
			b.Degraded = append(b.Degraded, a)
		}
	}
	for _, i := range st.Inventory {
		if i.Unit != "%" && i.Qty <= i.ReorderAt {
			b.LowStock = append(b.LowStock, i)
		}
	}
	for _, list := range [][]FieldRecord{st.WorkOrders, st.Tickets} {
		for _, r := range list {
			if !closedStatus[r.Status] {
				b.Open = append(b.Open, r)
			}
		}
	}
	for _, a := range st.Actions {
		if a.Status == "pending" {
			b.Pending = append(b.Pending, a)
		}
	}
	if pack, ok := PackByID(s.VoicePack(ctx)); ok {
		b.Recurring = s.RecurringProblems(ctx, pack.Watch, st)
	}
	b.Learned = s.LearnedDocs(ctx, 6)
	return b, nil
}
