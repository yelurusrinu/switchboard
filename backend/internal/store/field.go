package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Versions in the 900s stay clear of the upstream sequence, which is in the 50s.
func init() {
	migrations = append(migrations, migration{
		version: 901,
		name:    "field_ops_and_voice",
		stmts: []string{
			`CREATE TABLE IF NOT EXISTS field_docs (
				id TEXT PRIMARY KEY,
				org TEXT NOT NULL,
				kind TEXT NOT NULL,
				title TEXT NOT NULL,
				lang TEXT NOT NULL DEFAULT 'en',
				authority INTEGER NOT NULL DEFAULT 1,
				source TEXT NOT NULL DEFAULT '',
				updated_at TEXT NOT NULL,
				body TEXT NOT NULL,
				index_en TEXT NOT NULL DEFAULT ''
			)`,
			`CREATE TABLE IF NOT EXISTS field_assets (
				id TEXT PRIMARY KEY,
				org TEXT NOT NULL,
				name TEXT NOT NULL,
				location TEXT NOT NULL DEFAULT '',
				status TEXT NOT NULL DEFAULT 'running',
				notes TEXT NOT NULL DEFAULT ''
			)`,
			`CREATE TABLE IF NOT EXISTS field_inventory (
				sku TEXT PRIMARY KEY,
				org TEXT NOT NULL,
				name TEXT NOT NULL,
				location TEXT NOT NULL DEFAULT '',
				qty INTEGER NOT NULL DEFAULT 0,
				unit TEXT NOT NULL DEFAULT 'pcs',
				reorder_at INTEGER NOT NULL DEFAULT 0,
				updated_at TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS field_work_orders (
				id TEXT PRIMARY KEY,
				org TEXT NOT NULL,
				asset_id TEXT NOT NULL DEFAULT '',
				title TEXT NOT NULL,
				priority TEXT NOT NULL DEFAULT 'medium',
				status TEXT NOT NULL DEFAULT 'open',
				notes TEXT NOT NULL DEFAULT '',
				evidence TEXT NOT NULL DEFAULT '[]',
				created_at TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS field_tickets (
				id TEXT PRIMARY KEY,
				org TEXT NOT NULL,
				title TEXT NOT NULL,
				priority TEXT NOT NULL DEFAULT 'medium',
				status TEXT NOT NULL DEFAULT 'open',
				notes TEXT NOT NULL DEFAULT '',
				evidence TEXT NOT NULL DEFAULT '[]',
				created_at TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS field_faults (
				id TEXT PRIMARY KEY,
				org TEXT NOT NULL,
				asset_id TEXT NOT NULL DEFAULT '',
				code TEXT NOT NULL DEFAULT '',
				description TEXT NOT NULL,
				severity TEXT NOT NULL DEFAULT 'medium',
				created_at TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS field_customers (
				id TEXT PRIMARY KEY,
				org TEXT NOT NULL,
				name TEXT NOT NULL,
				phone TEXT NOT NULL DEFAULT '',
				city TEXT NOT NULL DEFAULT '',
				product TEXT NOT NULL DEFAULT '',
				warranty_until TEXT NOT NULL DEFAULT '',
				last_visit TEXT NOT NULL DEFAULT '',
				notes TEXT NOT NULL DEFAULT '',
				updated_at TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS voice_actions (
				id TEXT PRIMARY KEY,
				kind TEXT NOT NULL,
				args TEXT NOT NULL DEFAULT '{}',
				readback TEXT NOT NULL DEFAULT '',
				status TEXT NOT NULL DEFAULT 'pending',
				result TEXT NOT NULL DEFAULT '',
				evidence TEXT NOT NULL DEFAULT '[]',
				created_at TEXT NOT NULL,
				done_at TEXT NOT NULL DEFAULT ''
			)`,
			`CREATE TABLE IF NOT EXISTS voice_turns (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				first_audio_ms INTEGER NOT NULL DEFAULT 0,
				tool_ms INTEGER NOT NULL DEFAULT 0,
				tools TEXT NOT NULL DEFAULT '',
				in_tokens INTEGER NOT NULL DEFAULT 0,
				out_tokens INTEGER NOT NULL DEFAULT 0,
				lang TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS voice_config (
				key TEXT PRIMARY KEY,
				value TEXT NOT NULL
			)`,
		},
	})
}

type FieldDoc struct {
	ID        string `json:"id"`
	Org       string `json:"org"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Lang      string `json:"lang"`
	Authority int    `json:"authority"`
	Source    string `json:"source"`
	UpdatedAt string `json:"updatedAt"`
	Body      string `json:"body"`
}

type FieldAsset struct {
	ID       string `json:"id"`
	Org      string `json:"org"`
	Name     string `json:"name"`
	Location string `json:"location"`
	Status   string `json:"status"`
	Notes    string `json:"notes"`
}

type FieldStock struct {
	SKU       string `json:"sku"`
	Org       string `json:"org"`
	Name      string `json:"name"`
	Location  string `json:"location"`
	Qty       int    `json:"qty"`
	Unit      string `json:"unit"`
	ReorderAt int    `json:"reorderAt"`
	UpdatedAt string `json:"updatedAt"`
}

type FieldRecord struct {
	ID        string `json:"id"`
	Org       string `json:"org"`
	AssetID   string `json:"assetId,omitempty"`
	Code      string `json:"code,omitempty"`
	Title     string `json:"title"`
	Priority  string `json:"priority"`
	Status    string `json:"status"`
	Notes     string `json:"notes,omitempty"`
	Evidence  string `json:"evidence,omitempty"`
	CreatedAt string `json:"createdAt"`
}

type FieldCustomer struct {
	ID            string `json:"id"`
	Org           string `json:"org"`
	Name          string `json:"name"`
	Phone         string `json:"phone"`
	City          string `json:"city"`
	Product       string `json:"product"`
	WarrantyUntil string `json:"warrantyUntil"`
	LastVisit     string `json:"lastVisit"`
	Notes         string `json:"notes"`
	UpdatedAt     string `json:"updatedAt"`
}

type VoiceAction struct {
	ID        string          `json:"id"`
	Kind      string          `json:"kind"`
	Args      json.RawMessage `json:"args"`
	Readback  string          `json:"readback"`
	Status    string          `json:"status"`
	Result    string          `json:"result"`
	Evidence  json.RawMessage `json:"evidence"`
	CreatedAt string          `json:"createdAt"`
	DoneAt    string          `json:"doneAt,omitempty"`
	Requester string          `json:"requestedBy,omitempty"`
	Approver  string          `json:"approver,omitempty"`
}

type FieldState struct {
	Pack       string          `json:"pack"`
	Assets     []FieldAsset    `json:"assets"`
	Inventory  []FieldStock    `json:"inventory"`
	WorkOrders []FieldRecord   `json:"workOrders"`
	Tickets    []FieldRecord   `json:"tickets"`
	Faults     []FieldRecord   `json:"faults"`
	Customers  []FieldCustomer `json:"customers"`
	Actions    []VoiceAction   `json:"actions"`
}

type VoiceTurn struct {
	FirstAudioMs int
	ToolMs       int
	Tools        string
	InTokens     int
	OutTokens    int
	Lang         string
}

type VoiceMetrics struct {
	Turns         int      `json:"turns"`
	P50FirstAudio int      `json:"p50FirstAudioMs"`
	P90FirstAudio int      `json:"p90FirstAudioMs"`
	AvgToolMs     int      `json:"avgToolMs"`
	ActionsDone   int      `json:"actionsDone"`
	ActionsTotal  int      `json:"actionsTotal"`
	InTokens      int      `json:"inTokens"`
	OutTokens     int      `json:"outTokens"`
	Languages     []string `json:"languages"`
}

// TextSource is anything the voice agent may cite: inbox items, meetings and field documents share one shape.
type TextSource struct {
	ID        string
	Kind      string
	Title     string
	Lang      string
	Authority int
	Source    string
	UpdatedAt string
	Body      string
	IndexEN   string
}

func nowStamp() string { return time.Now().UTC().Format(time.RFC3339) }

func (s *Store) FieldDocs(ctx context.Context) ([]TextSource, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, title, lang, authority, source, updated_at, body, index_en FROM field_docs WHERE ` + inPack)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TextSource
	for rows.Next() {
		var t TextSource
		if err := rows.Scan(&t.ID, &t.Kind, &t.Title, &t.Lang, &t.Authority, &t.Source, &t.UpdatedAt, &t.Body, &t.IndexEN); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// WorkTexts are the inbox items and meeting notes the person already has, newest first.
func (s *Store) WorkTexts(ctx context.Context, limit int) ([]TextSource, error) {
	var out []TextSource
	rows, err := s.db.QueryContext(ctx, `SELECT id, source, title, sender, CASE WHEN full_content != '' THEN full_content ELSE summary END, source_time
		FROM inbox_items WHERE gone = 0 ORDER BY source_time DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t TextSource
		var sender string
		if err := rows.Scan(&t.ID, &t.Kind, &t.Title, &sender, &t.Body, &t.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		t.Source = sender
		t.Authority = 1
		out = append(out, t)
	}
	rows.Close()
	mrows, err := s.db.QueryContext(ctx, `SELECT id, title, notes || char(10) || transcript, started_at FROM meetings ORDER BY started_at DESC LIMIT ?`, limit)
	if err != nil {
		return out, nil
	}
	defer mrows.Close()
	for mrows.Next() {
		t := TextSource{Kind: "meeting", Authority: 1}
		if err := mrows.Scan(&t.ID, &t.Title, &t.Body, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, mrows.Err()
}

func likeAny(col string, terms []string) (string, []any) {
	var parts []string
	var args []any
	for _, t := range terms {
		parts = append(parts, col+` LIKE ?`)
		args = append(args, "%"+t+"%")
	}
	if len(parts) == 0 {
		return "1=1", nil
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}

func terms(q string) []string {
	var out []string
	for _, w := range strings.Fields(strings.ToLower(q)) {
		w = strings.Trim(w, ".,?!;:'\"()")
		if len(w) >= 2 {
			out = append(out, w)
		}
	}
	return out
}

func (s *Store) FindStock(ctx context.Context, query string) ([]FieldStock, error) {
	where, args := likeAny(`lower(name || ' ' || sku || ' ' || location)`, terms(query))
	rows, err := s.db.QueryContext(ctx, `SELECT sku, org, name, location, qty, unit, reorder_at, updated_at FROM field_inventory WHERE `+where+` ORDER BY qty DESC LIMIT 8`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FieldStock
	for rows.Next() {
		var f FieldStock
		if err := rows.Scan(&f.SKU, &f.Org, &f.Name, &f.Location, &f.Qty, &f.Unit, &f.ReorderAt, &f.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) AdjustStock(ctx context.Context, sku string, delta int) (FieldStock, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE field_inventory SET qty = MAX(0, qty + ?), updated_at = ? WHERE sku = ?`, delta, nowStamp(), sku)
	if err != nil {
		return FieldStock{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return FieldStock{}, fmt.Errorf("no stock item with SKU %q", sku)
	}
	var f FieldStock
	err = s.db.QueryRowContext(ctx, `SELECT sku, org, name, location, qty, unit, reorder_at, updated_at FROM field_inventory WHERE sku = ?`, sku).
		Scan(&f.SKU, &f.Org, &f.Name, &f.Location, &f.Qty, &f.Unit, &f.ReorderAt, &f.UpdatedAt)
	return f, err
}

func (s *Store) SetFlag(ctx context.Context, key string, percent int) (FieldStock, error) {
	percent = max(0, min(100, percent))
	res, err := s.db.ExecContext(ctx, `UPDATE field_inventory SET qty = ?, updated_at = ? WHERE sku = ?`, percent, nowStamp(), key)
	if err != nil {
		return FieldStock{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return FieldStock{}, fmt.Errorf("no feature flag %q", key)
	}
	var f FieldStock
	err = s.db.QueryRowContext(ctx, `SELECT sku, org, name, location, qty, unit, reorder_at, updated_at FROM field_inventory WHERE sku = ?`, key).
		Scan(&f.SKU, &f.Org, &f.Name, &f.Location, &f.Qty, &f.Unit, &f.ReorderAt, &f.UpdatedAt)
	return f, err
}

func (s *Store) FindServices(ctx context.Context, query string) ([]FieldAsset, error) {
	where, args := likeAny(`lower(id || ' ' || name || ' ' || location || ' ' || notes)`, terms(query))
	rows, err := s.db.QueryContext(ctx, `SELECT id, org, name, location, status, notes FROM field_assets WHERE `+where+` LIMIT 5`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FieldAsset
	for rows.Next() {
		var a FieldAsset
		if err := rows.Scan(&a.ID, &a.Org, &a.Name, &a.Location, &a.Status, &a.Notes); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func prefix(org, software, other string) string {
	if org == "eng" || org == "support" {
		return software
	}
	return other
}

func (s *Store) nextID(ctx context.Context, table, prefix string) string {
	var n int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM `+table).Scan(&n)
	return fmt.Sprintf("%s-%d", prefix, 1001+n)
}

func (s *Store) CreateWorkOrder(ctx context.Context, org, assetID, title, priority, notes, evidence string) (FieldRecord, error) {
	r := FieldRecord{ID: s.nextID(ctx, "field_work_orders", prefix(org, "INC", "WO")), Org: org, AssetID: assetID, Title: title, Priority: orDefault(priority, "medium"), Status: "open", Notes: notes, Evidence: orDefault(evidence, "[]"), CreatedAt: nowStamp()}
	_, err := s.db.ExecContext(ctx, `INSERT INTO field_work_orders (id, org, asset_id, title, priority, status, notes, evidence, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Org, r.AssetID, r.Title, r.Priority, r.Status, r.Notes, r.Evidence, r.CreatedAt)
	return r, err
}

func (s *Store) CreateTicket(ctx context.Context, org, title, priority, notes, evidence string) (FieldRecord, error) {
	r := FieldRecord{ID: s.nextID(ctx, "field_tickets", prefix(org, "ENG", "TKT")), Org: org, Title: title, Priority: orDefault(priority, "medium"), Status: "open", Notes: notes, Evidence: orDefault(evidence, "[]"), CreatedAt: nowStamp()}
	_, err := s.db.ExecContext(ctx, `INSERT INTO field_tickets (id, org, title, priority, status, notes, evidence, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Org, r.Title, r.Priority, r.Status, r.Notes, r.Evidence, r.CreatedAt)
	return r, err
}

func (s *Store) LogFault(ctx context.Context, org, assetID, code, description, severity string) (FieldRecord, error) {
	r := FieldRecord{ID: s.nextID(ctx, "field_faults", prefix(org, "PAGE", "FLT")), Org: org, AssetID: assetID, Code: code, Title: description, Priority: orDefault(severity, "medium"), Status: "logged", CreatedAt: nowStamp()}
	_, err := s.db.ExecContext(ctx, `INSERT INTO field_faults (id, org, asset_id, code, description, severity, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Org, r.AssetID, r.Code, r.Title, r.Priority, r.CreatedAt)
	return r, err
}

func (s *Store) FindCustomers(ctx context.Context, query string) ([]FieldCustomer, error) {
	where, args := likeAny(`lower(id || ' ' || name || ' ' || phone || ' ' || city || ' ' || product)`, terms(query))
	rows, err := s.db.QueryContext(ctx, `SELECT id, org, name, phone, city, product, warranty_until, last_visit, notes, updated_at FROM field_customers WHERE `+where+` LIMIT 5`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FieldCustomer
	for rows.Next() {
		var c FieldCustomer
		if err := rows.Scan(&c.ID, &c.Org, &c.Name, &c.Phone, &c.City, &c.Product, &c.WarrantyUntil, &c.LastVisit, &c.Notes, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) UpdateCustomer(ctx context.Context, id, note, lastVisit string) (FieldCustomer, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE field_customers SET notes = CASE WHEN ? = '' THEN notes WHEN notes = '' THEN ? ELSE notes || char(10) || ? END,
		last_visit = CASE WHEN ? = '' THEN last_visit ELSE ? END, updated_at = ? WHERE id = ?`, note, note, note, lastVisit, lastVisit, nowStamp(), id)
	if err != nil {
		return FieldCustomer{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return FieldCustomer{}, fmt.Errorf("no customer with id %q", id)
	}
	cs, err := s.FindCustomers(ctx, id)
	if err != nil || len(cs) == 0 {
		return FieldCustomer{}, err
	}
	return cs[0], nil
}

func (s *Store) CreateVoiceAction(ctx context.Context, kind string, args json.RawMessage, readback string, evidence json.RawMessage) (VoiceAction, error) {
	if len(evidence) == 0 {
		evidence = json.RawMessage("[]")
	}
	a := VoiceAction{ID: "A" + strings.ToUpper(uuid.NewString()[:6]), Kind: kind, Args: args, Readback: readback, Status: "pending", Evidence: evidence, CreatedAt: nowStamp()}
	_, err := s.db.ExecContext(ctx, `INSERT INTO voice_actions (id, kind, args, readback, status, evidence, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Kind, string(a.Args), a.Readback, a.Status, string(a.Evidence), a.CreatedAt)
	return a, err
}

func (s *Store) VoiceActionByID(ctx context.Context, id string) (VoiceAction, error) {
	var a VoiceAction
	var args, ev string
	err := s.db.QueryRowContext(ctx, `SELECT id, kind, args, readback, status, result, evidence, created_at, done_at, requested_by, approver FROM voice_actions WHERE id = ?`, id).
		Scan(&a.ID, &a.Kind, &args, &a.Readback, &a.Status, &a.Result, &ev, &a.CreatedAt, &a.DoneAt, &a.Requester, &a.Approver)
	if err == sql.ErrNoRows {
		return a, fmt.Errorf("no pending action %q", id)
	}
	a.Args, a.Evidence = json.RawMessage(args), json.RawMessage(ev)
	return a, err
}

func (s *Store) FinishVoiceAction(ctx context.Context, id, status, result string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE voice_actions SET status = ?, result = ?, done_at = ? WHERE id = ?`, status, result, nowStamp(), id)
	return err
}

func (s *Store) RecordVoiceTurn(ctx context.Context, t VoiceTurn) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO voice_turns (first_audio_ms, tool_ms, tools, in_tokens, out_tokens, lang, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		t.FirstAudioMs, t.ToolMs, t.Tools, t.InTokens, t.OutTokens, t.Lang, nowStamp())
	return err
}

func (s *Store) VoiceMetricsSummary(ctx context.Context) (VoiceMetrics, error) {
	var m VoiceMetrics
	rows, err := s.db.QueryContext(ctx, `SELECT first_audio_ms, tool_ms, in_tokens, out_tokens, lang FROM voice_turns WHERE ` + inPack + ` ORDER BY id DESC LIMIT 500`)
	if err != nil {
		return m, err
	}
	var firsts []int
	toolSum, toolN := 0, 0
	langs := map[string]bool{}
	for rows.Next() {
		var f, tm, in, out int
		var lang string
		if err := rows.Scan(&f, &tm, &in, &out, &lang); err != nil {
			rows.Close()
			return m, err
		}
		m.Turns++
		if f > 0 {
			firsts = append(firsts, f)
		}
		if tm > 0 {
			toolSum += tm
			toolN++
		}
		m.InTokens += in
		m.OutTokens += out
		if lang != "" {
			langs[lang] = true
		}
	}
	rows.Close()
	m.P50FirstAudio, m.P90FirstAudio = percentile(firsts, 50), percentile(firsts, 90)
	if toolN > 0 {
		m.AvgToolMs = toolSum / toolN
	}
	for l := range langs {
		m.Languages = append(m.Languages, l)
	}
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(1), COALESCE(SUM(status = 'done'), 0) FROM voice_actions WHERE ` + inPack).Scan(&m.ActionsTotal, &m.ActionsDone)
	return m, nil
}

func percentile(xs []int, p int) int {
	if len(xs) == 0 {
		return 0
	}
	sorted := append([]int(nil), xs...)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j] < sorted[j-1]; j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	return sorted[(len(sorted)-1)*p/100]
}

func (s *Store) VoiceConfig(ctx context.Context, key string) string {
	var v string
	_ = s.db.QueryRowContext(ctx, `SELECT value FROM voice_config WHERE key = ?`, key).Scan(&v)
	return v
}

func (s *Store) SetVoiceConfig(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO voice_config (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (s *Store) FieldStateAll(ctx context.Context) (FieldState, error) {
	var st FieldState
	q := func(query string, scan func(*sql.Rows) error) error {
		rows, err := s.db.QueryContext(ctx, query)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := scan(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	if err := q(`SELECT id, org, name, location, status, notes FROM field_assets ORDER BY org, id`, func(r *sql.Rows) error {
		var a FieldAsset
		err := r.Scan(&a.ID, &a.Org, &a.Name, &a.Location, &a.Status, &a.Notes)
		st.Assets = append(st.Assets, a)
		return err
	}); err != nil {
		return st, err
	}
	if err := q(`SELECT sku, org, name, location, qty, unit, reorder_at, updated_at FROM field_inventory ORDER BY org, name`, func(r *sql.Rows) error {
		var f FieldStock
		err := r.Scan(&f.SKU, &f.Org, &f.Name, &f.Location, &f.Qty, &f.Unit, &f.ReorderAt, &f.UpdatedAt)
		st.Inventory = append(st.Inventory, f)
		return err
	}); err != nil {
		return st, err
	}
	rec := func(dst *[]FieldRecord) func(*sql.Rows) error {
		return func(r *sql.Rows) error {
			var x FieldRecord
			err := r.Scan(&x.ID, &x.Org, &x.AssetID, &x.Code, &x.Title, &x.Priority, &x.Status, &x.Notes, &x.Evidence, &x.CreatedAt)
			*dst = append(*dst, x)
			return err
		}
	}
	if err := q(`SELECT id, org, asset_id, '', title, priority, status, notes, evidence, created_at FROM field_work_orders ORDER BY created_at DESC LIMIT 50`, rec(&st.WorkOrders)); err != nil {
		return st, err
	}
	if err := q(`SELECT id, org, '', '', title, priority, status, notes, evidence, created_at FROM field_tickets ORDER BY created_at DESC LIMIT 50`, rec(&st.Tickets)); err != nil {
		return st, err
	}
	if err := q(`SELECT id, org, asset_id, code, description, severity, 'logged', '', '[]', created_at FROM field_faults ORDER BY created_at DESC LIMIT 50`, rec(&st.Faults)); err != nil {
		return st, err
	}
	if err := q(`SELECT id, org, name, phone, city, product, warranty_until, last_visit, notes, updated_at FROM field_customers ORDER BY org, name`, func(r *sql.Rows) error {
		var c FieldCustomer
		err := r.Scan(&c.ID, &c.Org, &c.Name, &c.Phone, &c.City, &c.Product, &c.WarrantyUntil, &c.LastVisit, &c.Notes, &c.UpdatedAt)
		st.Customers = append(st.Customers, c)
		return err
	}); err != nil {
		return st, err
	}
	err := q(`SELECT id, kind, args, readback, status, result, evidence, created_at, done_at, requested_by, approver FROM voice_actions WHERE ` + inPack + ` ORDER BY created_at DESC LIMIT 30`, func(r *sql.Rows) error {
		var a VoiceAction
		var args, ev string
		err := r.Scan(&a.ID, &a.Kind, &args, &a.Readback, &a.Status, &a.Result, &ev, &a.CreatedAt, &a.DoneAt, &a.Requester, &a.Approver)
		a.Args, a.Evidence = json.RawMessage(args), json.RawMessage(ev)
		st.Actions = append(st.Actions, a)
		return err
	})
	return st, err
}
