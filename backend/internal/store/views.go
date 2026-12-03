package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

/**
 * Views: a Doc pinned to the Inbox with the recipe that makes it again (docs/PLAN-custom-views.md).
 *
 * The doc is the view. It keeps its versions, its sharing and its export. A View row adds only what refreshing needs:
 * the brief (what the person agreed with an agent), the sources it may read, where it sits in the left bar, and when
 * it refreshes by itself. Refreshing writes a new version of the SAME doc, so a bad refresh is one restore away.
 *
 * Refresh is manual unless a schedule is set: off, daily, weekly or monthly at a time. The schedule is the person's
 * own local clock, like the scheduled prompts.
 */

const (
	ScheduleOff     = ""
	ScheduleDaily   = "daily"
	ScheduleWeekly  = "weekly"
	ScheduleMonthly = "monthly"

	// How a refresh ended.
	ViewOK        = "ok"
	ViewUnchanged = "unchanged" // nothing new since last time: no model was asked, no version was added
	ViewFailed    = "failed"

	// ViewBriefMax and ViewSourcesMax keep a recipe a few lines long, not a document.
	ViewBriefMax = 4000

	// ViewDocNote is the note on the first version of a document made for a view (from a brief): how a view knows it made its doc.
	ViewDocNote = "Started from a brief"
)

// ViewSources are what a refresh may read. A view reads nothing else, and cannot change anything.
var ViewSources = map[string]string{
	"mail":     "Email (Gmail, Outlook)",
	"chat":     "Slack and Teams",
	"github":   "GitHub",
	"tickets":  "Support tickets",
	"meetings": "Meeting recordings and notes",
	"calendar": "Your calendar",
	"tasks":    "Your tasks",
}

var (
	ErrViewNotFound = errors.New("no such view")
	ErrViewBrief    = errors.New("a view needs a brief: what it should show")
)

// View is a pinned doc and its recipe.
type View struct {
	ID    string `json:"id"`
	DocID string `json:"docId"`
	Owner string `json:"owner,omitempty"`
	// Title is the doc's, filled when listed.
	Title    string   `json:"title,omitempty"`
	Brief    string   `json:"brief"`
	Sources  []string `json:"sources"`
	Position int      `json:"position"`
	// Schedule is "", daily, weekly or monthly. AtTime is "HH:MM" local; DayOfWeek 0 (Sunday) to 6; DayOfMonth 1 to 31
	// (a short month uses its last day).
	Schedule   string `json:"schedule"`
	AtTime     string `json:"atTime"`
	DayOfWeek  int    `json:"dayOfWeek"`
	DayOfMonth int    `json:"dayOfMonth"`
	NextRunAt  string `json:"nextRunAt,omitempty"`
	LastRunAt  string `json:"lastRunAt,omitempty"`
	LastStatus string `json:"lastStatus,omitempty"`
	LastNote   string `json:"lastNote,omitempty"`
	// Refreshing is true while a refresh is running (and for how long, see RefreshingSince).
	Refreshing      bool   `json:"refreshing"`
	RefreshingSince string `json:"refreshingSince,omitempty"`
	// Version is the doc's latest version, filled when listed.
	Version int `json:"version,omitempty"`
	// Format is "plan" (Markdown) or "dashboard" (HTML): the doc's own kind, filled when listed. Never stored on the view.
	Format string `json:"format"`
	// OwnsDoc: the document was made for this view (from a brief), so removing the view can remove it too. A doc that was pinned
	// from Docs belongs to the person and always stays. Worked out from the doc's first version, never stored.
	OwnsDoc   bool   `json:"ownsDoc"`
	CreatedAt string `json:"createdAt"`
	// Bookmarked: kept at the top of the left bar. The person's own choice, never part of an exported view.
	Bookmarked bool `json:"bookmarked"`
	// LastInputs is a fingerprint of what the last refresh read; never sent to the page.
	LastInputs string `json:"-"`
}

// Valid reports why a view's settings cannot run, or nil.
func (v View) Valid() error {
	if strings.TrimSpace(v.Brief) == "" {
		return ErrViewBrief
	}
	if len([]rune(v.Brief)) > ViewBriefMax {
		return errors.New("keep the brief to a few paragraphs")
	}
	for _, src := range v.Sources {
		if _, ok := ViewSources[src]; !ok {
			return errors.New("that is not something a view can read: " + src)
		}
	}
	switch v.Schedule {
	case ScheduleOff:
		return nil
	case ScheduleDaily, ScheduleWeekly, ScheduleMonthly:
	default:
		return errors.New("a schedule is daily, weekly or monthly")
	}
	if _, _, err := parseHM(v.AtTime); err != nil {
		return err
	}
	if v.Schedule == ScheduleWeekly && (v.DayOfWeek < 0 || v.DayOfWeek > 6) {
		return errors.New("days are 0 (Sunday) to 6")
	}
	if v.Schedule == ScheduleMonthly && (v.DayOfMonth < 1 || v.DayOfMonth > 31) {
		return errors.New("the day of the month is 1 to 31")
	}
	return nil
}

// NextRun is the first time after `after` that this view's schedule fires, in loc. The zero time when it has no
// schedule. Monthly on the 31st fires on the last day of a shorter month rather than skipping it.
func (v View) NextRun(after time.Time, loc *time.Location) time.Time {
	if v.Schedule == ScheduleOff {
		return time.Time{}
	}
	hh, mm, err := parseHM(v.AtTime)
	if err != nil {
		return time.Time{}
	}
	t := after.In(loc)
	switch v.Schedule {
	case ScheduleDaily:
		for i := 0; i < 3; i++ {
			c := time.Date(t.Year(), t.Month(), t.Day()+i, hh, mm, 0, 0, loc)
			if c.After(after) {
				return c
			}
		}
	case ScheduleWeekly:
		for i := 0; i < 9; i++ {
			c := time.Date(t.Year(), t.Month(), t.Day()+i, hh, mm, 0, 0, loc)
			if c.After(after) && int(c.Weekday()) == v.DayOfWeek {
				return c
			}
		}
	case ScheduleMonthly:
		for m := 0; m < 3; m++ {
			first := time.Date(t.Year(), t.Month()+time.Month(m), 1, hh, mm, 0, 0, loc)
			last := time.Date(first.Year(), first.Month()+1, 0, hh, mm, 0, 0, loc).Day()
			day := v.DayOfMonth
			if day > last {
				day = last
			}
			c := time.Date(first.Year(), first.Month(), day, hh, mm, 0, 0, loc)
			if c.After(after) {
				return c
			}
		}
	}
	return time.Time{}
}

const viewCols = `v.id, v.doc_id, v.owner, v.brief, v.sources, v.position, v.schedule, v.at_time, v.day_of_week, v.day_of_month,
	v.next_run_at, v.last_run_at, v.last_status, v.last_note, v.last_inputs, v.refreshing_since, v.created_at, v.bookmarked`

func scanView(sc interface{ Scan(...any) error }, v *View) error {
	var sources string
	var bookmarked int
	if err := sc.Scan(&v.ID, &v.DocID, &v.Owner, &v.Brief, &sources, &v.Position, &v.Schedule, &v.AtTime, &v.DayOfWeek, &v.DayOfMonth,
		&v.NextRunAt, &v.LastRunAt, &v.LastStatus, &v.LastNote, &v.LastInputs, &v.RefreshingSince, &v.CreatedAt, &bookmarked); err != nil {
		return err
	}
	v.Bookmarked = bookmarked == 1
	v.Brief, v.LastNote = open(v.Brief), open(v.LastNote)
	v.Sources = []string{}
	for _, p := range strings.Split(sources, ",") {
		if p = strings.TrimSpace(p); p != "" {
			v.Sources = append(v.Sources, p)
		}
	}
	v.Refreshing = v.RefreshingSince != ""
	return nil
}

func joinSources(src []string) string {
	seen := map[string]bool{}
	var out []string
	for _, p := range src {
		if p = strings.TrimSpace(p); p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return strings.Join(out, ",")
}

// SaveView pins a doc as a view, or changes the recipe of one already pinned (id set). A doc is pinned once. The
// schedule's next run is worked out here from `now`, so changing it takes effect at once.
func (s *Store) SaveView(ctx context.Context, v View, now time.Time, loc *time.Location) (View, error) {
	v.Brief = strings.TrimSpace(v.Brief)
	if v.AtTime == "" {
		v.AtTime = "09:00"
	}
	if v.DayOfWeek == 0 && v.Schedule != ScheduleWeekly {
		v.DayOfWeek = 1
	}
	if v.DayOfMonth == 0 {
		v.DayOfMonth = 1
	}
	if err := v.Valid(); err != nil {
		return View{}, err
	}
	if _, err := s.Doc(ctx, v.DocID); err != nil {
		return View{}, ErrDocNotFound
	}
	next := ""
	if n := v.NextRun(now, loc); !n.IsZero() {
		next = n.UTC().Format(time.RFC3339)
	}
	if v.ID == "" {
		// One view per doc: pinning a doc again changes its recipe.
		var existing string
		if err := s.db.QueryRowContext(ctx, `SELECT id FROM views WHERE doc_id = ?`, v.DocID).Scan(&existing); err == nil {
			v.ID = existing
		}
	}
	if v.ID == "" {
		v.ID = uuid.NewString()
		v.CreatedAt = now.UTC().Format(time.RFC3339Nano)
		var pos int
		_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), 0) + 1 FROM views WHERE owner = ?`, v.Owner).Scan(&pos)
		_, err := s.db.ExecContext(ctx, `INSERT INTO views (id, doc_id, owner, brief, sources, position, schedule, at_time, day_of_week, day_of_month, next_run_at, created_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, v.ID, v.DocID, v.Owner, seal(v.Brief), joinSources(v.Sources), pos, v.Schedule, v.AtTime, v.DayOfWeek, v.DayOfMonth, next, v.CreatedAt)
		if err != nil {
			return View{}, err
		}
		return s.View(ctx, v.ID)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE views SET brief = ?, sources = ?, schedule = ?, at_time = ?, day_of_week = ?, day_of_month = ?, next_run_at = ? WHERE id = ?`,
		seal(v.Brief), joinSources(v.Sources), v.Schedule, v.AtTime, v.DayOfWeek, v.DayOfMonth, next, v.ID)
	if err != nil {
		return View{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return View{}, ErrViewNotFound
	}
	return s.View(ctx, v.ID)
}

// View reads one view, with its doc's title and version.
func (s *Store) View(ctx context.Context, id string) (View, error) {
	var v View
	err := scanView(s.db.QueryRowContext(ctx, `SELECT `+viewCols+` FROM views v WHERE v.id = ?`, id), &v)
	if errors.Is(err, sql.ErrNoRows) {
		return View{}, ErrViewNotFound
	}
	if err != nil {
		return View{}, err
	}
	s.fillView(ctx, &v)
	return v, nil
}

func (s *Store) fillView(ctx context.Context, v *View) {
	var title, kind string
	var ver int
	var first string
	if err := s.db.QueryRowContext(ctx, `SELECT note FROM doc_versions WHERE doc_id = ? AND version = 1`, v.DocID).Scan(&first); err == nil {
		v.OwnsDoc = first == ViewDocNote
	}
	v.Format = "plan"
	if err := s.db.QueryRowContext(ctx, `SELECT title, version, kind FROM docs WHERE id = ?`, v.DocID).Scan(&title, &ver, &kind); err == nil {
		v.Title, v.Version = title, ver
		if strings.EqualFold(kind, DocHTML) {
			v.Format = "dashboard"
		}
	}
}

// ViewForDoc finds the view a doc is pinned as, if any.
func (s *Store) ViewForDoc(ctx context.Context, docID string) (View, error) {
	var id string
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM views WHERE doc_id = ?`, docID).Scan(&id); err != nil {
		return View{}, ErrViewNotFound
	}
	return s.View(ctx, id)
}

// Views lists the owner's views in the order of the left bar. An empty owner lists everyone's (the scheduler).
func (s *Store) Views(ctx context.Context, owner string) ([]View, error) {
	q := `SELECT ` + viewCols + ` FROM views v`
	var args []any
	if owner != "" {
		q += ` WHERE v.owner = ?`
		args = append(args, owner)
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY v.position, v.created_at`, args...)
	if err != nil {
		return nil, err
	}
	var out []View
	for rows.Next() {
		var v View
		if err := scanView(rows, &v); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, v)
	}
	rows.Close()
	for i := range out {
		s.fillView(ctx, &out[i])
	}
	return out, rows.Err()
}

// DeleteView unpins: the doc stays, with all its versions. Deleting the doc deletes its view too (DeleteDoc).
func (s *Store) DeleteView(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM views WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrViewNotFound
	}
	return nil
}

// MoveView puts a view at a place in the left bar (0 is first); the others keep their order.
func (s *Store) MoveView(ctx context.Context, owner, id string, to int) error {
	list, err := s.Views(ctx, owner)
	if err != nil {
		return err
	}
	var ids []string
	found := false
	for _, v := range list {
		if v.ID == id {
			found = true
			continue
		}
		ids = append(ids, v.ID)
	}
	if !found {
		return ErrViewNotFound
	}
	if to < 0 {
		to = 0
	}
	if to > len(ids) {
		to = len(ids)
	}
	ids = append(ids[:to], append([]string{id}, ids[to:]...)...)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, vid := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE views SET position = ? WHERE id = ?`, i+1, vid); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// StartViewRefresh marks a view as refreshing. False when one is already running (a second press, or the scheduler
// meeting a manual refresh), so a view is never refreshed twice at once. A refresh that never finished (the app was
// closed) is taken over after maxAge.
func (s *Store) StartViewRefresh(ctx context.Context, id string, now time.Time, maxAge time.Duration) (bool, error) {
	cutoff := now.Add(-maxAge).UTC().Format(time.RFC3339Nano)
	res, err := s.db.ExecContext(ctx, `UPDATE views SET refreshing_since = ? WHERE id = ? AND (refreshing_since = '' OR refreshing_since < ?)`,
		now.UTC().Format(time.RFC3339Nano), id, cutoff)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// FinishViewRefresh records how a refresh ended and when the next scheduled one is. inputs is the fingerprint of what
// was read, kept so the next refresh can tell that nothing changed.
func (s *Store) FinishViewRefresh(ctx context.Context, id, status, note, inputs string, now time.Time, loc *time.Location) error {
	v, err := s.View(ctx, id)
	if err != nil {
		return err
	}
	next := ""
	if n := v.NextRun(now, loc); !n.IsZero() {
		next = n.UTC().Format(time.RFC3339)
	}
	keep := v.LastInputs
	if status == ViewOK || status == ViewUnchanged {
		keep = inputs
	}
	_, err = s.db.ExecContext(ctx, `UPDATE views SET refreshing_since = '', last_run_at = ?, last_status = ?, last_note = ?, last_inputs = ?, next_run_at = ? WHERE id = ?`,
		now.UTC().Format(time.RFC3339Nano), status, seal(note), keep, next, id)
	return err
}

// DueViews lists the views whose schedule says they should refresh now.
func (s *Store) DueViews(ctx context.Context, now time.Time) ([]View, error) {
	all, err := s.Views(ctx, "")
	if err != nil {
		return nil, err
	}
	var out []View
	for _, v := range all {
		if v.Schedule == ScheduleOff || v.NextRunAt == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, v.NextRunAt)
		if err == nil && !t.After(now) {
			out = append(out, v)
		}
	}
	return out, nil
}

// SetViewNextRunForTest moves a view's next scheduled time (tests, to make a view due without waiting for a clock).
func (s *Store) SetViewNextRunForTest(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE views SET next_run_at = ? WHERE id = ?`, at.UTC().Format(time.RFC3339), id)
	return err
}

/**
 * A view as a file you can send to anyone (docs/PLAN-custom-views.md, section 4.3: share the recipe, not the data).
 *
 * The file carries the recipe (title, brief, what it may read, the schedule) and a snapshot of the document as it was
 * when exported, so the person who gets it sees something at once and can then run it on THEIR data. It never carries
 * messages, ids, links to messages, owners, the fingerprint or how the last refresh went.
 */
const (
	ViewFileKind    = "dispatch-view"
	ViewFileVersion = 1
	// A file is a few kilobytes of recipe plus one document; this bounds what an import will read.
	ViewFileMaxBytes = MaxDocBytes + 64*1024
)

// ViewFile is the portable form.
type ViewFile struct {
	Kind    string `json:"kind"`
	Version int    `json:"version"`
	// Title and Snapshot: the document as it was exported. The snapshot is for looking at before the first run: it holds
	// the exporter's own text, so the exporter is told so before saving it, and can leave it out.
	Title    string `json:"title"`
	DocKind  string `json:"docKind,omitempty"`
	Snapshot string `json:"snapshot,omitempty"`
	Recipe   struct {
		Brief      string   `json:"brief"`
		Sources    []string `json:"sources"`
		Schedule   string   `json:"schedule,omitempty"`
		AtTime     string   `json:"atTime,omitempty"`
		DayOfWeek  int      `json:"dayOfWeek,omitempty"`
		DayOfMonth int      `json:"dayOfMonth,omitempty"`
	} `json:"recipe"`
	ExportedAt string `json:"exportedAt"`
}

// ExportView builds the file for a view. includeSnapshot false leaves the document's text out (the recipe alone).
func (s *Store) ExportView(ctx context.Context, id string, includeSnapshot bool, now time.Time) (ViewFile, error) {
	v, err := s.View(ctx, id)
	if err != nil {
		return ViewFile{}, err
	}
	d, err := s.Doc(ctx, v.DocID)
	if err != nil {
		return ViewFile{}, err
	}
	var f ViewFile
	f.Kind, f.Version, f.Title, f.ExportedAt = ViewFileKind, ViewFileVersion, d.Title, now.UTC().Format(time.RFC3339)
	f.Recipe.Brief, f.Recipe.Sources = v.Brief, v.Sources
	f.Recipe.Schedule, f.Recipe.AtTime, f.Recipe.DayOfWeek, f.Recipe.DayOfMonth = v.Schedule, v.AtTime, v.DayOfWeek, v.DayOfMonth
	if includeSnapshot {
		f.DocKind, f.Snapshot = d.Kind, stripMessageLinks(d.Content)
	}
	return f, nil
}

// stripMessageLinks turns [title](dispatch:item/<id>) into the plain title: the ids mean nothing on another person's
// Dispatch and must not leave this one.
func stripMessageLinks(text string) string {
	var out strings.Builder
	for i := 0; i < len(text); {
		if text[i] == '[' {
			if end := strings.Index(text[i:], "](dispatch:item/"); end > 0 && !strings.ContainsAny(text[i+1:i+end], "[]\n") {
				if close := strings.IndexByte(text[i+end:], ')'); close > 0 {
					out.WriteString(text[i+1 : i+end])
					i += end + close + 1
					continue
				}
			}
		}
		out.WriteByte(text[i])
		i++
	}
	return out.String()
}

// ParseViewFile reads and checks a file. It refuses what is not one of ours, a newer version, anything too big, and a
// recipe that would not run (the same checks as pinning by hand), so nothing odd is imported.
func ParseViewFile(raw []byte) (ViewFile, error) {
	if len(raw) > ViewFileMaxBytes {
		return ViewFile{}, errors.New("that file is too big to be a view")
	}
	var f ViewFile
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	if err := dec.Decode(&f); err != nil {
		return ViewFile{}, errors.New("that is not a Dispatch view file")
	}
	if f.Kind != ViewFileKind {
		return ViewFile{}, errors.New("that is not a Dispatch view file")
	}
	if f.Version < 1 || f.Version > ViewFileVersion {
		return ViewFile{}, errors.New("that view was made by a newer Dispatch: update the app to open it")
	}
	f.Title = strings.TrimSpace(f.Title)
	if f.Title == "" {
		return ViewFile{}, errors.New("the file has no title")
	}
	if len([]rune(f.Title)) > 200 {
		return ViewFile{}, errors.New("the title is too long")
	}
	if len(f.Snapshot) > MaxDocBytes {
		return ViewFile{}, ErrDocTooBig
	}
	probe := View{Brief: f.Recipe.Brief, Sources: f.Recipe.Sources, Schedule: f.Recipe.Schedule, AtTime: f.Recipe.AtTime, DayOfWeek: f.Recipe.DayOfWeek, DayOfMonth: f.Recipe.DayOfMonth}
	if probe.AtTime == "" {
		probe.AtTime = "09:00"
	}
	if probe.DayOfMonth == 0 {
		probe.DayOfMonth = 1
	}
	if err := probe.Valid(); err != nil {
		return ViewFile{}, err
	}
	return f, nil
}

// ImportView makes the doc and the view from a file, for this person. The imported view starts MANUAL whatever the file
// says: a view someone sent does not start spending your AI account on a schedule until you turn that on. The snapshot is
// the first version of the doc; with none, the doc says that the view has not run yet.
func (s *Store) ImportView(ctx context.Context, f ViewFile, owner string, now time.Time, loc *time.Location) (View, error) {
	body := strings.TrimSpace(f.Snapshot)
	if body == "" {
		body = "# " + f.Title + "\n\nThis view has not been refreshed yet. Press Refresh to build it from your own data."
	} else {
		body = "> Imported from a file: this is the sender's snapshot, not your data. Press Refresh to rebuild it from yours.\n\n" + body
	}
	kind := DocMarkdown
	if f.DocKind == DocHTML {
		kind = DocHTML
		body = f.Snapshot
	}
	doc, err := s.SaveDoc(ctx, Doc{Title: f.Title, Content: body, Kind: kind, By: DocByPerson, Owner: owner}, "Imported from a view file")
	if err != nil {
		return View{}, err
	}
	v, err := s.SaveView(ctx, View{DocID: doc.ID, Owner: owner, Brief: f.Recipe.Brief, Sources: f.Recipe.Sources, Schedule: ScheduleOff}, now, loc)
	if err != nil {
		_ = s.DeleteDoc(ctx, doc.ID)
		return View{}, err
	}
	return v, nil
}

// BookmarkView puts a view at the top of the left bar, or takes it off. Only the owner's own view.
func (s *Store) BookmarkView(ctx context.Context, owner, id string, on bool) error {
	v, err := s.View(ctx, id)
	if err != nil {
		return err
	}
	if owner != "" && v.Owner != owner {
		return ErrViewNotFound
	}
	n := 0
	if on {
		n = 1
	}
	_, err = s.db.ExecContext(ctx, `UPDATE views SET bookmarked = ? WHERE id = ?`, n, id)
	return err
}
