package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

func at(t *testing.T, layout, v string, loc *time.Location) time.Time {
	t.Helper()
	x, err := time.ParseInLocation(layout, v, loc)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// When a view refreshes by itself: daily, weekly and monthly at a time, on the person's own clock.
func TestViewScheduleNextRun(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Kolkata")
	const L = "2006-01-02 15:04"
	cases := []struct {
		name  string
		v     View
		after string
		want  string // "" = never
	}{
		{"off", View{}, "2026-11-05 10:00", ""},
		{"daily later today", View{Schedule: ScheduleDaily, AtTime: "18:30"}, "2026-11-05 10:00", "2026-11-05 18:30"},
		{"daily already passed: tomorrow", View{Schedule: ScheduleDaily, AtTime: "09:00"}, "2026-11-05 10:00", "2026-11-06 09:00"},
		{"daily exactly now is not after: tomorrow", View{Schedule: ScheduleDaily, AtTime: "09:00"}, "2026-11-05 09:00", "2026-11-06 09:00"},
		{"weekly: this coming Monday (Thu 5 Nov)", View{Schedule: ScheduleWeekly, AtTime: "08:15", DayOfWeek: 1}, "2026-11-05 10:00", "2026-11-09 08:15"},
		{"weekly: same weekday later today", View{Schedule: ScheduleWeekly, AtTime: "18:00", DayOfWeek: 4}, "2026-11-05 10:00", "2026-11-05 18:00"},
		{"weekly: same weekday already passed: next week", View{Schedule: ScheduleWeekly, AtTime: "09:00", DayOfWeek: 4}, "2026-11-05 10:00", "2026-11-12 09:00"},
		{"weekly Sunday", View{Schedule: ScheduleWeekly, AtTime: "07:00", DayOfWeek: 0}, "2026-11-05 10:00", "2026-11-08 07:00"},
		{"monthly: later this month", View{Schedule: ScheduleMonthly, AtTime: "09:00", DayOfMonth: 20}, "2026-11-05 10:00", "2026-11-20 09:00"},
		{"monthly: already passed: next month", View{Schedule: ScheduleMonthly, AtTime: "09:00", DayOfMonth: 1}, "2026-11-05 10:00", "2026-12-01 09:00"},
		{"monthly 31st uses the last day of a short month", View{Schedule: ScheduleMonthly, AtTime: "09:00", DayOfMonth: 31}, "2026-11-05 10:00", "2026-11-30 09:00"},
		{"monthly 31st in a month that has one", View{Schedule: ScheduleMonthly, AtTime: "09:00", DayOfMonth: 31}, "2026-12-05 10:00", "2026-12-31 09:00"},
		{"monthly 30th in February (leap-aware)", View{Schedule: ScheduleMonthly, AtTime: "09:00", DayOfMonth: 30}, "2028-02-05 10:00", "2028-02-29 09:00"},
		{"monthly rolls the year", View{Schedule: ScheduleMonthly, AtTime: "09:00", DayOfMonth: 1}, "2026-12-15 10:00", "2027-01-01 09:00"},
	}
	for _, c := range cases {
		after := at(t, L, c.after, loc)
		got := c.v.NextRun(after, loc)
		if c.want == "" {
			if !got.IsZero() {
				t.Errorf("%s: got %v, want none", c.name, got)
			}
			continue
		}
		if want := at(t, L, c.want, loc); !got.Equal(want) {
			t.Errorf("%s: got %s, want %s", c.name, got.In(loc).Format(L), c.want)
		}
	}
}

func TestViewValidation(t *testing.T) {
	ok := View{Brief: "My pipeline", Sources: []string{"mail", "meetings"}, Schedule: ScheduleWeekly, AtTime: "09:00", DayOfWeek: 1}
	if err := ok.Valid(); err != nil {
		t.Fatalf("a good view was refused: %v", err)
	}
	for name, v := range map[string]View{
		"no brief":                   {Brief: "  "},
		"unknown source":             {Brief: "x", Sources: []string{"mail", "bank"}},
		"unknown schedule":           {Brief: "x", Schedule: "hourly"},
		"bad time":                   {Brief: "x", Schedule: ScheduleDaily, AtTime: "9am"},
		"bad weekday":                {Brief: "x", Schedule: ScheduleWeekly, AtTime: "09:00", DayOfWeek: 7},
		"bad day of month":           {Brief: "x", Schedule: ScheduleMonthly, AtTime: "09:00", DayOfMonth: 32},
		"a brief that is a document": {Brief: strings.Repeat("a", ViewBriefMax+1)},
	} {
		if v.Valid() == nil {
			t.Errorf("%s: was accepted", name)
		}
	}
}

func TestViewPinRefreshAndSchedule(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	loc, _ := time.LoadLocation("Asia/Kolkata")
	now := at(t, "2006-01-02 15:04", "2026-11-05 10:00", loc)
	doc, _ := s.SaveDoc(ctx, Doc{Title: "My pipeline", Content: "# v1", By: DocByAgent}, "")

	// A view needs a doc that exists.
	if _, err := s.SaveView(ctx, View{DocID: "nope", Brief: "x"}, now, loc); err == nil {
		t.Fatal("pinned a doc that does not exist")
	}
	v, err := s.SaveView(ctx, View{DocID: doc.ID, Owner: "me", Brief: "Show my accounts", Sources: []string{"mail", "mail", "calendar"}, Schedule: ScheduleDaily, AtTime: "09:00"}, now, loc)
	if err != nil {
		t.Fatal(err)
	}
	if v.Title != "My pipeline" || v.Version != 1 || len(v.Sources) != 2 || v.Position != 1 {
		t.Fatalf("pinned: %+v", v)
	}
	if want := at(t, "2006-01-02 15:04", "2026-11-06 09:00", loc); v.NextRunAt != want.UTC().Format(time.RFC3339) {
		t.Fatalf("next run %s", v.NextRunAt)
	}
	// Pinned again: the same view, the recipe changed, not a second one.
	again, err := s.SaveView(ctx, View{DocID: doc.ID, Owner: "me", Brief: "Show my accounts, stale after 7 days", Schedule: ScheduleOff}, now, loc)
	if err != nil || again.ID != v.ID || !strings.Contains(again.Brief, "7 days") || again.NextRunAt != "" {
		t.Fatalf("re-pin: %+v %v", again, err)
	}
	if list, _ := s.Views(ctx, "me"); len(list) != 1 {
		t.Fatalf("%d views for one doc", len(list))
	}

	// A refresh is single-flight; a stuck one is taken over; finishing records how it ended.
	started, _ := s.StartViewRefresh(ctx, v.ID, now, time.Hour)
	again2, _ := s.StartViewRefresh(ctx, v.ID, now.Add(time.Minute), time.Hour)
	if !started || again2 {
		t.Fatalf("single flight: %v %v", started, again2)
	}
	if cur, _ := s.View(ctx, v.ID); !cur.Refreshing {
		t.Fatal("not marked refreshing")
	}
	if took, _ := s.StartViewRefresh(ctx, v.ID, now.Add(2*time.Hour), time.Hour); !took {
		t.Fatal("a refresh stuck for two hours was never taken over")
	}
	_ = s.FinishViewRefresh(ctx, v.ID, ViewOK, "3 accounts", "fp1", now, loc)
	done, _ := s.View(ctx, v.ID)
	if done.Refreshing || done.LastStatus != ViewOK || done.LastNote != "3 accounts" || done.LastRunAt == "" || done.LastInputs != "fp1" {
		t.Fatalf("finished: %+v", done)
	}
	// A failure keeps the last good fingerprint, so the next refresh is not wrongly skipped.
	_, _ = s.StartViewRefresh(ctx, v.ID, now, time.Hour)
	_ = s.FinishViewRefresh(ctx, v.ID, ViewFailed, "agent down", "", now, loc)
	if f, _ := s.View(ctx, v.ID); f.LastInputs != "fp1" || f.LastStatus != ViewFailed {
		t.Fatalf("failure: %+v", f)
	}

	// Due: only scheduled views whose time has come.
	_, _ = s.SaveView(ctx, View{DocID: doc.ID, Owner: "me", Brief: "x", Schedule: ScheduleDaily, AtTime: "09:00"}, now, loc)
	if due, _ := s.DueViews(ctx, now); len(due) != 0 {
		t.Fatalf("due before its time: %d", len(due))
	}
	if due, _ := s.DueViews(ctx, now.Add(24*time.Hour)); len(due) != 1 {
		t.Fatalf("not due after its time: %d", len(due))
	}
}

func TestViewOrderOwnersAndDocDeletion(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	loc := time.UTC
	now := time.Date(2026, 11, 5, 10, 0, 0, 0, loc)
	mk := func(title, owner string) View {
		d, _ := s.SaveDoc(ctx, Doc{Title: title, Content: "x", By: DocByAgent}, "")
		v, err := s.SaveView(ctx, View{DocID: d.ID, Owner: owner, Brief: title}, now, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	a, b, c := mk("A", "me"), mk("B", "me"), mk("C", "me")
	other := mk("Theirs", "someone")
	titles := func(owner string) string {
		l, _ := s.Views(ctx, owner)
		var out []string
		for _, v := range l {
			out = append(out, v.Title)
		}
		return strings.Join(out, ",")
	}
	// Order is per person (each has their own left bar); the scheduler's list of everyone is only a set.
	all, _ := s.Views(ctx, "")
	if titles("me") != "A,B,C" || titles("someone") != "Theirs" || len(all) != 4 {
		t.Fatalf("lists: %s | %s | %d", titles("me"), titles("someone"), len(all))
	}
	// Moving puts it where asked and keeps the rest in order.
	if err := s.MoveView(ctx, "me", c.ID, 0); err != nil || titles("me") != "C,A,B" {
		t.Fatalf("move to first: %s %v", titles("me"), err)
	}
	_ = s.MoveView(ctx, "me", a.ID, 99)
	if titles("me") != "C,B,A" {
		t.Fatalf("move to last: %s", titles("me"))
	}
	if err := s.MoveView(ctx, "me", other.ID, 0); err == nil {
		t.Fatal("moved someone else's view")
	}
	// Unpinning keeps the doc and all its versions.
	if err := s.DeleteView(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Doc(ctx, b.DocID); err != nil {
		t.Fatalf("unpinning deleted the doc: %v", err)
	}
	if err := s.DeleteView(ctx, b.ID); err == nil {
		t.Fatal("deleted a view twice")
	}
	// Deleting the doc takes its view with it.
	_ = s.DeleteDoc(ctx, a.DocID)
	if _, err := s.ViewForDoc(ctx, a.DocID); err == nil {
		t.Fatal("a view outlived its doc")
	}
	if titles("me") != "C" {
		t.Fatalf("after: %s", titles("me"))
	}
}

// The brief is the person's own text: sealed at rest like the rest of what they write.
func TestViewBriefIsSealedAtRest(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	t.Cleanup(func() { _ = SetContentKey(nil) })
	key, _ := NewContentKey()
	_ = SetContentKey(key)
	d, _ := s.SaveDoc(ctx, Doc{Title: "T", Content: "x", By: DocByAgent}, "")
	v, _ := s.SaveView(ctx, View{DocID: d.ID, Brief: "SECRET-BRIEF-TEXT"}, time.Now(), time.UTC)
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT brief FROM views WHERE id = ?`, v.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, sealPrefix) || strings.Contains(raw, "SECRET-BRIEF-TEXT") {
		t.Fatalf("the brief is not sealed: %q", raw)
	}
	// The note on how the last refresh went is sealed too (it can name a person or a deal).
	_, _ = s.StartViewRefresh(ctx, v.ID, time.Now(), time.Hour)
	_ = s.FinishViewRefresh(ctx, v.ID, ViewOK, "Acme went quiet", "fp", time.Now(), time.UTC)
	var note string
	_ = s.db.QueryRowContext(ctx, `SELECT last_note FROM views WHERE id = ?`, v.ID).Scan(&note)
	if !strings.HasPrefix(note, sealPrefix) {
		t.Fatalf("the refresh note is not sealed: %q", note)
	}
	if got, _ := s.View(ctx, v.ID); got.Brief != "SECRET-BRIEF-TEXT" {
		t.Fatalf("read back %q", got.Brief)
	}
}

// Parsing is where a file is judged, so each limit is enforced there and not left to something further down.
func TestViewFileLimitsAreEnforcedWhereTheFileIsRead(t *testing.T) {
	big := make([]byte, ViewFileMaxBytes+1)
	for i := range big {
		big[i] = 'a'
	}
	if _, err := ParseViewFile(big); err == nil || !strings.Contains(err.Error(), "too big") {
		t.Fatalf("an oversize file: %v", err)
	}
	// Under the file limit but with a snapshot over the document limit: refused with the document's own reason.
	snap := strings.Repeat("a", MaxDocBytes+1)
	raw := `{"kind":"dispatch-view","version":1,"title":"T","snapshot":"` + snap + `","recipe":{"brief":"x"}}`
	if len(raw) > ViewFileMaxBytes {
		t.Fatalf("the test file is already over the file limit (%d)", len(raw))
	}
	if _, err := ParseViewFile([]byte(raw)); err != ErrDocTooBig {
		t.Fatalf("a snapshot over the doc limit: %v", err)
	}
	ok := `{"kind":"dispatch-view","version":1,"title":"T","snapshot":"` + strings.Repeat("a", MaxDocBytes) + `","recipe":{"brief":"x"}}`
	if _, err := ParseViewFile([]byte(ok)); err != nil {
		t.Fatalf("a snapshot exactly at the limit was refused: %v", err)
	}
}

// If the view cannot be made, the document made for it is not left behind.
func TestAFailedImportLeavesNothingBehind(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	f := ViewFile{Kind: ViewFileKind, Version: ViewFileVersion, Title: "T", Snapshot: "# hi"}
	// A recipe that passes ParseViewFile cannot fail SaveView, so break it the way a race would: an unknown source slipped
	// in after parsing.
	f.Recipe.Brief = "x"
	f.Recipe.Sources = []string{"not-a-source"}
	if _, err := s.ImportView(ctx, f, "me", time.Now(), time.UTC); err == nil {
		t.Fatal("imported a recipe that cannot run")
	}
	if docs, _ := s.Docs(ctx, "", ""); len(docs) != 0 {
		t.Fatalf("a failed import left %d docs behind", len(docs))
	}
}
