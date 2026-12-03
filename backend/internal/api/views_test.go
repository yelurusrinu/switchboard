package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Views: a doc pinned to the Inbox, refreshed by the pet. Manual by default; a schedule is a choice; nothing is spent
 * when nothing changed; AI-off accounts are never read; a refresh writes a new version of the same doc and nothing else.
 */

func viewRig(t *testing.T) (*Server, http.Handler, string, store.Doc) {
	t.Helper()
	srv, h := newTestServer(t)
	tok := adminToken(t, srv)
	d, err := srv.Store.SaveDoc(context.Background(), store.Doc{Title: "My pipeline", Content: "# v1", By: store.DocByPerson}, "")
	if err != nil {
		t.Fatal(err)
	}
	return srv, h, tok, d
}

// pin makes the view through the API, so its owner is the token's person (the way a real one is made).
func pin(t *testing.T, h http.Handler, tok, body string) store.View {
	t.Helper()
	res := do(h, "PUT", "/api/v1/views", tok, body)
	if res.Code != http.StatusOK {
		t.Fatalf("pin: %d %s", res.Code, res.Body.String())
	}
	return viewJSON(t, res.Body)
}

func viewJSON(t *testing.T, rec interface{ Bytes() []byte }) store.View {
	t.Helper()
	var out struct{ View store.View }
	if err := json.Unmarshal(rec.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.View
}

func TestPinAViewAndChangeItsSchedule(t *testing.T) {
	srv, h, tok, d := viewRig(t)
	_ = srv
	res := do(h, "PUT", "/api/v1/views", tok, `{"docId":"`+d.ID+`","brief":"Show my accounts","sources":["mail","meetings"]}`)
	if res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	v := viewJSON(t, res.Body)
	if v.Schedule != "" || v.NextRunAt != "" {
		t.Fatalf("a new view must be manual until a schedule is chosen: %+v", v)
	}
	if v.Title != "My pipeline" || len(v.Sources) != 2 {
		t.Fatalf("%+v", v)
	}
	// Choosing a schedule works the next time out, and clearing it goes back to manual.
	v = viewJSON(t, do(h, "PUT", "/api/v1/views", tok, `{"docId":"`+d.ID+`","brief":"Show my accounts","sources":["mail"],"schedule":"weekly","atTime":"08:30","dayOfWeek":1}`).Body)
	if v.Schedule != "weekly" || v.NextRunAt == "" || v.AtTime != "08:30" {
		t.Fatalf("weekly: %+v", v)
	}
	if next, _ := time.Parse(time.RFC3339, v.NextRunAt); next.In(scheduleLocation).Weekday() != time.Monday || next.In(scheduleLocation).Format("15:04") != "08:30" || !next.After(time.Now()) {
		t.Fatalf("next run %s is not a coming Monday at 08:30", v.NextRunAt)
	}
	v = viewJSON(t, do(h, "PUT", "/api/v1/views", tok, `{"docId":"`+d.ID+`","brief":"Show my accounts","schedule":""}`).Body)
	if v.Schedule != "" || v.NextRunAt != "" {
		t.Fatalf("cleared: %+v", v)
	}
	// Listing gives the views and what a view may read.
	var list struct {
		Views   []store.View
		Sources []map[string]string
	}
	_ = json.Unmarshal(do(h, "GET", "/api/v1/views", tok, "").Body.Bytes(), &list)
	if len(list.Views) != 1 || len(list.Sources) != len(store.ViewSources) {
		t.Fatalf("%+v", list)
	}
	// Bad input is refused with the reason.
	for body, why := range map[string]string{
		`{"docId":"` + d.ID + `","brief":""}`:                                     "brief",
		`{"docId":"` + d.ID + `","brief":"x","sources":["bank"]}`:                 "read",
		`{"docId":"` + d.ID + `","brief":"x","schedule":"hourly"}`:                "daily",
		`{"docId":"` + d.ID + `","brief":"x","schedule":"daily","atTime":"nine"}`: "HH:MM",
		`{"docId":"nope","brief":"x"}`:                                            "",
	} {
		res := do(h, "PUT", "/api/v1/views", tok, body)
		if res.Code < 400 || (why != "" && !strings.Contains(res.Body.String(), why)) {
			t.Errorf("%s -> %d %s", body, res.Code, res.Body.String())
		}
	}
}

func TestRefreshWritesANewVersionOfTheSameDocAndNothingElse(t *testing.T) {
	srv, _, _, d := viewRig(t)
	ctx := context.Background()
	v, _ := srv.Store.SaveView(ctx, store.View{DocID: d.ID, Brief: "Show my accounts", Sources: []string{"tasks"}}, time.Now(), scheduleLocation)
	var prompt string
	viewRefresher = func(_ context.Context, vv store.View, current string) (string, error) {
		prompt = viewPrompt(vv, current)
		return "# Accounts\n- Acme: waiting 3 days", nil
	}
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	got, err := srv.RefreshView(ctx, v.ID, false, time.Now())
	if err != nil || got.LastStatus != store.ViewOK || got.Refreshing {
		t.Fatalf("%+v %v", got, err)
	}
	doc, _ := srv.Store.Doc(ctx, d.ID)
	if doc.Version != 2 || !strings.Contains(doc.Content, "Acme") || doc.By != store.DocByAgent || doc.ID != d.ID || doc.Title != "My pipeline" {
		t.Fatalf("the doc: %+v", doc)
	}
	// The old text is still a version, so a bad refresh is one restore away.
	vs, _ := srv.Store.DocVersions(ctx, d.ID)
	if len(vs) != 2 || vs[1].Content != "# v1" {
		t.Fatalf("versions: %+v", vs)
	}
	// The pet is told what the view is for, what it may read, that it is read-only, and the last text.
	for _, want := range []string{"Show my accounts", "Your tasks", "only read", "# v1"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the pet was not told %q:\n%s", want, prompt)
		}
	}
	// Nothing but the doc changed: no message, task or routine was touched (a refresh has no way to).
	if items, _ := srv.Store.InboxItems(ctx); len(items) != 0 {
		t.Errorf("a refresh made %d inbox items", len(items))
	}
	// A failure leaves the doc as it was and says why.
	viewRefresher = func(context.Context, store.View, string) (string, error) { return "", errors.New("pet unavailable") }
	bad, _ := srv.RefreshView(ctx, v.ID, true, time.Now())
	if bad.LastStatus != store.ViewFailed || !strings.Contains(bad.LastNote, "pet unavailable") || bad.Refreshing {
		t.Fatalf("failure: %+v", bad)
	}
	if again, _ := srv.Store.Doc(ctx, d.ID); again.Version != 2 || !strings.Contains(again.Content, "Acme") {
		t.Fatalf("a failed refresh changed the doc: %+v", again)
	}
	// An empty answer is a failure, not a blank view.
	viewRefresher = func(context.Context, store.View, string) (string, error) { return "   ", nil }
	// (refreshWithPet turns an empty answer into an error; a stub returning blank text must not blank the doc either.)
	out, _ := srv.RefreshView(ctx, v.ID, true, time.Now())
	if after, _ := srv.Store.Doc(ctx, d.ID); strings.TrimSpace(after.Content) == "" {
		t.Fatalf("a blank answer blanked the view (status %s)", out.LastStatus)
	}
}

// Nothing is spent when nothing changed: the same data as last time is "nothing new", no model, no version.
func TestRefreshSkipsTheModelWhenNothingChanged(t *testing.T) {
	srv, _, _, d := viewRig(t)
	ctx := context.Background()
	v, _ := srv.Store.SaveView(ctx, store.View{DocID: d.ID, Brief: "Show my mail", Sources: []string{"mail"}}, time.Now(), scheduleLocation)
	var asked atomic.Int32
	viewRefresher = func(context.Context, store.View, string) (string, error) {
		asked.Add(1)
		return "# Mail\n- one", nil
	}
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-1", Title: "Kit", Sender: "M", ExternalID: "e1", SourceTime: time.Now(), FullContent: "hi"}}, false)
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@x.in"})

	if got, _ := srv.RefreshView(ctx, v.ID, false, time.Now()); got.LastStatus != store.ViewOK || asked.Load() != 1 {
		t.Fatalf("first: %+v asked %d", got, asked.Load())
	}
	// Same data, scheduled (not forced): skipped, and it says so.
	got, _ := srv.RefreshView(ctx, v.ID, false, time.Now())
	if got.LastStatus != store.ViewUnchanged || !strings.Contains(got.LastNote, "Nothing new") || asked.Load() != 1 {
		t.Fatalf("unchanged: %+v asked %d", got, asked.Load())
	}
	if doc, _ := srv.Store.Doc(ctx, d.ID); doc.Version != 2 {
		t.Fatalf("an unchanged refresh added a version: %d", doc.Version)
	}
	// A person pressing Refresh means it: forced runs the pet.
	_, _ = srv.RefreshView(ctx, v.ID, true, time.Now())
	if asked.Load() != 2 {
		t.Fatalf("forced did not ask the pet: %d", asked.Load())
	}
	// A new message changes what the view holds, so the next scheduled refresh does ask.
	time.Sleep(3 * time.Millisecond)
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-2", Title: "New", Sender: "N", ExternalID: "e2", SourceTime: time.Now(), FullContent: "new"}}, false)
	_, _ = srv.RefreshView(ctx, v.ID, false, time.Now())
	if asked.Load() != 3 {
		t.Fatalf("new mail did not trigger a refresh: %d", asked.Load())
	}
	// A message from a source the view does not read changes nothing for it.
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "slack", []store.InboxItem{{ID: "slack-dm-1", Title: "chat", Sender: "S", ExternalID: "s1", SourceTime: time.Now(), FullContent: "hey"}}, false)
	_, _ = srv.RefreshView(ctx, v.ID, false, time.Now())
	if asked.Load() != 3 {
		t.Fatalf("a Slack message woke a mail-only view: %d", asked.Load())
	}
	// A failed refresh is not skipped next time, even with the same data.
	viewRefresher = func(context.Context, store.View, string) (string, error) { return "", errors.New("down") }
	_, _ = srv.RefreshView(ctx, v.ID, true, time.Now())
	viewRefresher = func(context.Context, store.View, string) (string, error) { asked.Add(1); return "# Mail\n- two", nil }
	before := asked.Load()
	_, _ = srv.RefreshView(ctx, v.ID, false, time.Now())
	if asked.Load() != before+1 {
		t.Fatalf("a failed refresh was skipped as unchanged")
	}
}

// AI off for an account: a view that reads only that account has nothing the pet may look at, and its mail is not
// part of the fingerprint either (so a change there cannot even wake it).
func TestViewNeverReadsAnAccountWhereAIIsOff(t *testing.T) {
	srv, h, tok, d := viewRig(t)
	ctx := context.Background()
	v := pin(t, h, tok, `{"docId":"`+d.ID+`","brief":"Mail","sources":["mail"]}`)
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@x.in"})
	_ = srv.Store.PutInboxSettings(ctx, "gmail", store.InboxSettings{NoAI: true})
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-1", Title: "Secret", Sender: "M", ExternalID: "e1", SourceTime: time.Now(), FullContent: "hi"}}, false)
	asked := 0
	viewRefresher = func(context.Context, store.View, string) (string, error) { asked++; return "# x", nil }
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	res := do(h, "POST", "/api/v1/views/"+v.ID+"/refresh", tok, "{}")
	if res.Code != http.StatusForbidden || asked != 0 {
		t.Fatalf("refreshed a view whose only account has AI off: %d asked %d", res.Code, asked)
	}
	// With an account that allows AI as well, it is allowed (and the other account's mail stays out of the fingerprint).
	fpOff := srv.viewFingerprint(ctx, v, time.Now())
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-2", Title: "More secret", Sender: "M", ExternalID: "e2", SourceTime: time.Now(), FullContent: "more"}}, false)
	if srv.viewFingerprint(ctx, v, time.Now()) != fpOff {
		t.Fatal("a message from an account with AI off changed the view's fingerprint")
	}
	// A view of tasks, meetings or the calendar is the person's own and is not blocked.
	own, _ := srv.Store.SaveView(ctx, store.View{DocID: d.ID, Brief: "Tasks", Sources: []string{"tasks"}}, time.Now(), scheduleLocation)
	if !srv.aiAllowedAnywhere(ctx, own) {
		t.Fatal("a tasks-only view was blocked by an account's AI setting")
	}
}

// Single flight: a second press, or the schedule meeting a manual refresh, does not refresh twice at once.
func TestOnlyOneRefreshAtATime(t *testing.T) {
	srv, h, tok, d := viewRig(t)
	ctx := context.Background()
	v := pin(t, h, tok, `{"docId":"`+d.ID+`","brief":"x","sources":["tasks"]}`)
	release := make(chan struct{})
	started := make(chan struct{})
	var runs atomic.Int32
	viewRefresher = func(context.Context, store.View, string) (string, error) {
		runs.Add(1)
		close(started)
		<-release
		return "# done", nil
	}
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	first := make(chan error, 1)
	go func() { _, err := srv.RefreshView(ctx, v.ID, true, time.Now()); first <- err }()
	<-started
	if _, err := srv.RefreshView(ctx, v.ID, true, time.Now()); !errors.Is(err, errViewBusy) {
		t.Fatalf("a second refresh was allowed: %v", err)
	}
	if res := do(h, "POST", "/api/v1/views/"+v.ID+"/refresh", tok, "{}"); res.Code != http.StatusConflict {
		t.Fatalf("a second press: %d", res.Code)
	}
	if cur, _ := srv.Store.View(ctx, v.ID); !cur.Refreshing {
		t.Fatal("not shown as refreshing")
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if runs.Load() != 1 {
		t.Fatalf("ran %d times", runs.Load())
	}
	if cur, _ := srv.Store.View(ctx, v.ID); cur.Refreshing || cur.LastStatus != store.ViewOK {
		t.Fatalf("after: %+v", cur)
	}
}

// The schedule runs views that are due, once, and sets the next time; a manual view never runs by itself.
func TestScheduledViewsRunWhenDueAndManualOnesNever(t *testing.T) {
	srv, _, _, d := viewRig(t)
	ctx := context.Background()
	d2, _ := srv.Store.SaveDoc(ctx, store.Doc{Title: "Manual one", Content: "# m", By: store.DocByPerson}, "")
	now := time.Now()
	sched, _ := srv.Store.SaveView(ctx, store.View{DocID: d.ID, Brief: "Daily", Sources: []string{"tasks"}, Schedule: store.ScheduleDaily, AtTime: "09:00"}, now.Add(-48*time.Hour), scheduleLocation)
	manual, _ := srv.Store.SaveView(ctx, store.View{DocID: d2.ID, Brief: "Manual", Sources: []string{"tasks"}}, now.Add(-48*time.Hour), scheduleLocation)
	var ranFor []string
	viewRefresher = func(_ context.Context, v store.View, _ string) (string, error) {
		ranFor = append(ranFor, v.Title)
		return "# fresh " + v.Title, nil
	}
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	srv.RunDueViews(ctx, now)
	if len(ranFor) != 1 || ranFor[0] != "My pipeline" {
		t.Fatalf("ran %v", ranFor)
	}
	after, _ := srv.Store.View(ctx, sched.ID)
	if next, _ := time.Parse(time.RFC3339, after.NextRunAt); !next.After(now) {
		t.Fatalf("next run %s is not in the future: it would run again at once", after.NextRunAt)
	}
	// Not due now (its next time is in the future): a second tick does nothing.
	srv.RunDueViews(ctx, now.Add(time.Minute))
	if len(ranFor) != 1 {
		t.Fatalf("ran again: %v", ranFor)
	}
	if m, _ := srv.Store.View(ctx, manual.ID); m.LastRunAt != "" {
		t.Fatalf("a manual view refreshed by itself: %+v", m)
	}
}

// Access: another person cannot pin, list, refresh, move or unpin your views; unpinning keeps the doc.
func TestViewsAreYoursAlone(t *testing.T) {
	srv, h := newTestServer(t)
	alice, _, at, bt := twoPeople(t, srv)
	_ = alice
	ctx := context.Background()
	d, _ := srv.Store.SaveDoc(ctx, store.Doc{Title: "Alice's", Content: "# a", By: store.DocByPerson, Owner: alice.ID}, "")
	res := do(h, "PUT", "/api/v1/views", at, `{"docId":"`+d.ID+`","brief":"mine"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("alice pins her own doc: %d %s", res.Code, res.Body.String())
	}
	v := viewJSON(t, res.Body)
	// Bob cannot pin her doc, and every action on her view is a 404.
	if r := do(h, "PUT", "/api/v1/views", bt, `{"docId":"`+d.ID+`","brief":"steal"}`); r.Code != http.StatusNotFound {
		t.Errorf("bob pinned alice's doc: %d", r.Code)
	}
	for _, c := range []struct{ m, p, b string }{
		{"POST", "/api/v1/views/" + v.ID + "/refresh", "{}"},
		{"POST", "/api/v1/views/" + v.ID + "/move", `{"to":0}`},
		{"POST", "/api/v1/views/" + v.ID + "/bookmark", `{"on":true}`},
		{"DELETE", "/api/v1/views/" + v.ID, ""},
	} {
		if r := do(h, c.m, c.p, bt, c.b); r.Code != http.StatusNotFound {
			t.Errorf("bob %s %s = %d, want 404", c.m, c.p, r.Code)
		}
	}
	if got, _ := srv.Store.View(ctx, v.ID); got.Bookmarked {
		t.Error("bob bookmarked alice's view")
	}
	var list struct{ Views []store.View }
	_ = json.Unmarshal(do(h, "GET", "/api/v1/views", bt, "").Body.Bytes(), &list)
	if len(list.Views) != 0 {
		t.Fatalf("bob sees %d of alice's views", len(list.Views))
	}
	_ = json.Unmarshal(do(h, "GET", "/api/v1/views", at, "").Body.Bytes(), &list)
	if len(list.Views) != 1 {
		t.Fatalf("alice sees %d views", len(list.Views))
	}
	// Alice unpins: the doc stays.
	if r := do(h, "DELETE", "/api/v1/views/"+v.ID, at, ""); r.Code != http.StatusOK {
		t.Fatalf("unpin: %d", r.Code)
	}
	if _, err := srv.Store.Doc(ctx, d.ID); err != nil {
		t.Fatalf("unpinning deleted the doc: %v", err)
	}
}

// A calendar view is about today: when the day turns it must refresh even though no message changed.
func TestACalendarViewRefreshesWhenTheDayTurns(t *testing.T) {
	srv, h, tok, d := viewRig(t)
	ctx := context.Background()
	v := pin(t, h, tok, `{"docId":"`+d.ID+`","brief":"Today's meetings","sources":["calendar"]}`)
	var asked atomic.Int32
	viewRefresher = func(context.Context, store.View, string) (string, error) {
		asked.Add(1)
		return "# Day " + time.Now().Format("150405.000000"), nil
	}
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	day1 := time.Date(2026, 11, 5, 9, 0, 0, 0, scheduleLocation)
	_, _ = srv.RefreshView(ctx, v.ID, false, day1)
	_, _ = srv.RefreshView(ctx, v.ID, false, day1.Add(3*time.Hour)) // same day: nothing new
	if asked.Load() != 1 {
		t.Fatalf("same day asked %d times", asked.Load())
	}
	_, _ = srv.RefreshView(ctx, v.ID, false, day1.Add(24*time.Hour)) // next day
	if asked.Load() != 2 {
		t.Fatalf("a new day did not refresh a calendar view: %d", asked.Load())
	}
	// A view that does not read the calendar is not woken by the date.
	d2, _ := srv.Store.SaveDoc(ctx, store.Doc{Title: "Tasks only", Content: "# t", By: store.DocByPerson}, "")
	tv := pin(t, h, tok, `{"docId":"`+d2.ID+`","brief":"tasks","sources":["tasks"]}`)
	asked.Store(0)
	_, _ = srv.RefreshView(ctx, tv.ID, false, day1)
	_, _ = srv.RefreshView(ctx, tv.ID, false, day1.Add(24*time.Hour))
	if asked.Load() != 1 {
		t.Fatalf("the date woke a tasks-only view: %d", asked.Load())
	}
}

// Due views are refreshed once per tick even when the list is long, and a failing one does not stop the others.
func TestADueViewThatFailsDoesNotStopTheOthers(t *testing.T) {
	srv, h, tok, _ := viewRig(t)
	ctx := context.Background()
	mk := func(title string) store.View {
		d, _ := srv.Store.SaveDoc(ctx, store.Doc{Title: title, Content: "# " + title, By: store.DocByPerson}, "")
		return pin(t, h, tok, `{"docId":"`+d.ID+`","brief":"`+title+`","sources":["tasks"],"schedule":"daily","atTime":"09:00"}`)
	}
	a, b := mk("First"), mk("Second")
	// Both are due.
	_ = srv.Store.SetViewNextRunForTest(ctx, a.ID, time.Now().Add(-time.Hour))
	_ = srv.Store.SetViewNextRunForTest(ctx, b.ID, time.Now().Add(-time.Hour))
	var runs []string
	viewRefresher = func(_ context.Context, v store.View, _ string) (string, error) {
		runs = append(runs, v.Title)
		if v.Title == "First" {
			return "", errors.New("pet down")
		}
		return "# ok", nil
	}
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	srv.RunDueViews(ctx, time.Now())
	if len(runs) != 2 {
		t.Fatalf("each due view runs once: %v", runs)
	}
	if got, _ := srv.Store.View(ctx, a.ID); got.LastStatus != store.ViewFailed {
		t.Fatalf("first: %+v", got)
	}
	if got, _ := srv.Store.View(ctx, b.ID); got.LastStatus != store.ViewOK {
		t.Fatalf("second: %+v", got)
	}
}

/**
 * Sharing a view as a file: the recipe and a snapshot, never your messages. The person who gets it runs it on their data.
 */
func exportRig(t *testing.T) (*Server, http.Handler, string, store.View) {
	t.Helper()
	srv, h, tok, d := viewRig(t)
	ctx := context.Background()
	_, _ = srv.Store.SaveDoc(ctx, store.Doc{ID: d.ID, Title: d.Title, Content: "# Accounts\n- [Acme renewal](dispatch:item/gmail-thread-SECRET1) waited 3 days\n- [Globex](dispatch:item/outlook-conv-AAQk=~2) and [a site](https://example.com/x)\nPlain text with brackets [not a link] and (dispatch:item/ in prose).", By: store.DocByAgent}, "")
	v := pin(t, h, tok, `{"docId":"`+d.ID+`","brief":"My accounts, stale after 7 days","sources":["mail","meetings"],"schedule":"daily","atTime":"07:30"}`)
	// Give it a refresh history, which must not travel.
	_, _ = srv.Store.StartViewRefresh(ctx, v.ID, time.Now(), time.Hour)
	_ = srv.Store.FinishViewRefresh(ctx, v.ID, store.ViewOK, "Acme went quiet", "FINGERPRINT-XYZ", time.Now(), scheduleLocation)
	return srv, h, tok, v
}

func TestExportCarriesTheRecipeAndASnapshotButNoMessageIdsOrHistory(t *testing.T) {
	_, h, tok, v := exportRig(t)
	res := do(h, "GET", "/api/v1/views/"+v.ID+"/export", tok, "")
	if res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if cd := res.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, "My-pipeline.dispatch-view.json") {
		t.Fatalf("download header: %q", cd)
	}
	body := res.Body.String()
	// No message id, no link to one, nothing about how it was refreshed, and no ids or owner of the exporter's.
	for _, leak := range []string{"gmail-thread-SECRET1", "outlook-conv", "](dispatch:item/", "FINGERPRINT-XYZ", "Acme went quiet", v.ID, v.DocID, "local-trust", "docId", "owner"} {
		if strings.Contains(body, leak) {
			t.Errorf("the file leaks %q:\n%s", leak, body)
		}
	}
	f, err := store.ParseViewFile(res.Body.Bytes())
	if err != nil {
		t.Fatalf("our own file is refused: %v", err)
	}
	if f.Title != "My pipeline" || f.Recipe.Brief != "My accounts, stale after 7 days" || len(f.Recipe.Sources) != 2 || f.Recipe.Schedule != "daily" || f.Recipe.AtTime != "07:30" {
		t.Fatalf("recipe: %+v", f)
	}
	// The snapshot keeps the words and drops the message links; ordinary links and prose are untouched.
	for _, want := range []string{"Acme renewal waited 3 days", "Globex and [a site](https://example.com/x)", "[not a link]", "(dispatch:item/ in prose)"} {
		if !strings.Contains(f.Snapshot, want) {
			t.Errorf("the snapshot lost %q:\n%s", want, f.Snapshot)
		}
	}
	// Recipe alone: no document text at all.
	bare := do(h, "GET", "/api/v1/views/"+v.ID+"/export?snapshot=0", tok, "")
	if strings.Contains(bare.Body.String(), "Acme") || strings.Contains(bare.Body.String(), "snapshot") {
		t.Fatalf("a recipe-only file carries the document:\n%s", bare.Body.String())
	}
	if g, err := store.ParseViewFile(bare.Body.Bytes()); err != nil || g.Snapshot != "" {
		t.Fatalf("recipe-only: %+v %v", g, err)
	}
}

func TestImportMakesYourOwnViewThatStartsManualAndSaysWhatItIs(t *testing.T) {
	srvA, hA, tokA, v := exportRig(t)
	_ = srvA
	file := do(hA, "GET", "/api/v1/views/"+v.ID+"/export", tokA, "").Body.Bytes()

	// Another person's Dispatch.
	srvB, hB := newTestServer(t)
	tokB := adminToken(t, srvB)
	res := do(hB, "POST", "/api/v1/views/import", tokB, string(file))
	if res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	var out struct {
		View        store.View
		ScheduleWas string
	}
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if out.View.ID == "" || out.View.Title != "My pipeline" || out.View.Brief != "My accounts, stale after 7 days" || len(out.View.Sources) != 2 {
		t.Fatalf("view: %+v", out.View)
	}
	// The sender asked for daily at 07:30. It does NOT start running on the receiver's AI account by itself.
	if out.View.Schedule != "" || out.View.NextRunAt != "" || out.ScheduleWas != "daily" {
		t.Fatalf("an imported view must start manual: %+v (file said %q)", out.View, out.ScheduleWas)
	}
	// A new doc and view of its own, owned by the importer, saying what the text is.
	doc, _ := srvB.Store.Doc(context.Background(), out.View.DocID)
	if doc.Owner == "" || !strings.Contains(doc.Content, "Imported from a file") || !strings.Contains(doc.Content, "Acme renewal waited 3 days") {
		t.Fatalf("doc: %+v", doc)
	}
	if doc.By != store.DocByPerson {
		t.Errorf("the sender's snapshot was signed as an agent's work: %q", doc.By)
	}
	// Importing the same file again makes another, separate view (they are the importer's to keep or delete).
	again := do(hB, "POST", "/api/v1/views/import", tokB, string(file))
	var out2 struct{ View store.View }
	_ = json.Unmarshal(again.Body.Bytes(), &out2)
	if out2.View.ID == out.View.ID || out2.View.DocID == out.View.DocID {
		t.Fatal("a second import reused the first view")
	}
	// Recipe alone: the doc says it has not run yet.
	bare := do(hA, "GET", "/api/v1/views/"+v.ID+"/export?snapshot=0", tokA, "").Body.Bytes()
	third := do(hB, "POST", "/api/v1/views/import", tokB, string(bare))
	var out3 struct{ View store.View }
	_ = json.Unmarshal(third.Body.Bytes(), &out3)
	if d3, _ := srvB.Store.Doc(context.Background(), out3.View.DocID); !strings.Contains(d3.Content, "not been refreshed yet") {
		t.Fatalf("recipe-only import: %q", d3.Content)
	}
}

func TestImportRefusesFilesThatAreNotOursOrWouldNotRun(t *testing.T) {
	srv, h := newTestServer(t)
	tok := adminToken(t, srv)
	good := `{"kind":"dispatch-view","version":1,"title":"T","recipe":{"brief":"x","sources":["mail"]}}`
	if res := do(h, "POST", "/api/v1/views/import", tok, good); res.Code != http.StatusOK {
		t.Fatalf("a minimal good file: %d %s", res.Code, res.Body.String())
	}
	for name, body := range map[string]string{
		"not json":                  `hello`,
		"wrong kind":                `{"kind":"something-else","version":1,"title":"T","recipe":{"brief":"x"}}`,
		"a newer version":           `{"kind":"dispatch-view","version":2,"title":"T","recipe":{"brief":"x"}}`,
		"version zero":              `{"kind":"dispatch-view","version":0,"title":"T","recipe":{"brief":"x"}}`,
		"no title":                  `{"kind":"dispatch-view","version":1,"title":"  ","recipe":{"brief":"x"}}`,
		"no brief":                  `{"kind":"dispatch-view","version":1,"title":"T","recipe":{"brief":""}}`,
		"a source we do not have":   `{"kind":"dispatch-view","version":1,"title":"T","recipe":{"brief":"x","sources":["bank-accounts"]}}`,
		"a schedule we do not have": `{"kind":"dispatch-view","version":1,"title":"T","recipe":{"brief":"x","schedule":"every-second"}}`,
		"a time that is not a time": `{"kind":"dispatch-view","version":1,"title":"T","recipe":{"brief":"x","schedule":"daily","atTime":"25:99"}}`,
		"a long title":              `{"kind":"dispatch-view","version":1,"title":"` + strings.Repeat("a", 300) + `","recipe":{"brief":"x"}}`,
		"a snapshot too big":        `{"kind":"dispatch-view","version":1,"title":"T","snapshot":"` + strings.Repeat("a", store.MaxDocBytes+10) + `","recipe":{"brief":"x"}}`,
		"far too big":               strings.Repeat("a", store.ViewFileMaxBytes+10),
	} {
		res := do(h, "POST", "/api/v1/views/import", tok, body)
		if res.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, res.Code, truncateString(res.Body.String(), 120))
		}
	}
	// Nothing half-made was left behind by the refusals.
	if docs, _ := srv.Store.Docs(context.Background(), "", ""); len(docs) != 1 {
		t.Fatalf("refused files left %d docs (want only the one good import)", len(docs))
	}
	list, _ := srv.Store.Views(context.Background(), "")
	if len(list) != 1 {
		t.Fatalf("refused files left %d views", len(list))
	}
}

// A hostile snapshot is text, never code: an HTML doc is exported as html and still shown sandboxed (docs do that).
// Here: an HTML file keeps its kind, and a file claiming a kind we do not know is plain markdown.
func TestImportedKindsAreOnlyTheOnesDocsKnow(t *testing.T) {
	srv, h := newTestServer(t)
	tok := adminToken(t, srv)
	for kind, want := range map[string]string{"html": store.DocHTML, "markdown": store.DocMarkdown, "javascript": store.DocMarkdown, "": store.DocMarkdown} {
		body := `{"kind":"dispatch-view","version":1,"title":"T-` + kind + `","docKind":"` + kind + `","snapshot":"<p>hi</p>","recipe":{"brief":"x"}}`
		res := do(h, "POST", "/api/v1/views/import", tok, body)
		var out struct{ View store.View }
		_ = json.Unmarshal(res.Body.Bytes(), &out)
		d, _ := srv.Store.Doc(context.Background(), out.View.DocID)
		if d.Kind != want {
			t.Errorf("docKind %q became %q, want %q", kind, d.Kind, want)
		}
	}
}

// Only your own view can be exported.
func TestOnlyTheOwnerExportsAView(t *testing.T) {
	srv, h := newTestServer(t)
	alice, _, at, bt := twoPeople(t, srv)
	d, _ := srv.Store.SaveDoc(context.Background(), store.Doc{Title: "Alice's", Content: "# a", By: store.DocByPerson, Owner: alice.ID}, "")
	v := pin(t, h, at, `{"docId":"`+d.ID+`","brief":"mine"}`)
	if r := do(h, "GET", "/api/v1/views/"+v.ID+"/export", bt, ""); r.Code != http.StatusNotFound {
		t.Fatalf("bob exported alice's view: %d", r.Code)
	}
	if r := do(h, "GET", "/api/v1/views/"+v.ID+"/export", at, ""); r.Code != http.StatusOK {
		t.Fatalf("alice: %d", r.Code)
	}
}

// "New view" in the left bar: the person writes what it is for and lands on a view that fills in by itself. No document to
// start from, so one is made, pinned with that recipe, and the pet writes its first version at once.
func TestANewViewIsMadeFromABriefAndFillsInByItself(t *testing.T) {
	srv, h, tok, _ := viewRig(t)
	ctx := context.Background()
	wrote := make(chan string, 1)
	viewRefresher = func(_ context.Context, vv store.View, current string) (string, error) {
		wrote <- vv.Brief + "|" + current
		return "# Accounts\n- Acme: waiting 3 days", nil
	}
	t.Cleanup(func() { viewRefresher = refreshWithPet })

	res := do(h, "POST", "/api/v1/views/new", tok, `{"title":"My pipeline","brief":"Each account I sell to and who owes a reply","sources":["mail","meetings"]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	v := viewJSON(t, res.Body)
	if v.Title != "My pipeline" || v.Schedule != "" || len(v.Sources) != 2 || v.ID == "" {
		t.Fatalf("view: %+v", v)
	}
	if d, _ := srv.Store.Doc(ctx, v.DocID); d.Kind != store.DocMarkdown || d.SessionID != "" {
		t.Fatalf("the document a new view starts from is a loose markdown doc: %+v", d)
	}
	// The pet is asked at once, and sees the text a new view starts with.
	select {
	case got := <-wrote:
		if !strings.Contains(got, "Each account I sell to") || !strings.Contains(got, "Building this view") {
			t.Fatalf("the pet was asked with: %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the first version was never asked for")
	}
	var doc store.Doc
	for i := 0; i < 100; i++ {
		doc, _ = srv.Store.Doc(ctx, v.DocID)
		if doc.Version == 2 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if doc.Version != 2 || !strings.Contains(doc.Content, "Acme") || doc.By != store.DocByAgent || doc.Title != "My pipeline" {
		t.Fatalf("the doc after the first refresh: %+v", doc)
	}
	// It is in the person's own list, pinned, and manual until they choose a schedule.
	list := do(h, "GET", "/api/v1/views", tok, "").Body.String()
	if !strings.Contains(list, v.ID) {
		t.Fatalf("not in the list: %s", list)
	}
}

func TestANewViewWithoutATitleIsNamedFromItsBrief(t *testing.T) {
	_, h, tok, _ := viewRig(t)
	viewRefresher = func(context.Context, store.View, string) (string, error) { return "# x", nil }
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	res := do(h, "POST", "/api/v1/views/new", tok, `{"brief":"Job applications: where each stands and what to send next\nmore detail","sources":["mail"]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if v := viewJSON(t, res.Body); v.Title != "Job applications: where each stands and what to send next" {
		t.Fatalf("title: %q", v.Title)
	}
}

// A recipe that would not run is refused BEFORE anything is made: no stray document, no view.
func TestARefusedNewViewLeavesNothingBehind(t *testing.T) {
	srv, h, tok, _ := viewRig(t)
	ctx := context.Background()
	before, _ := srv.Store.Docs(ctx, "", "")
	for name, body := range map[string]string{
		"no brief":         `{"title":"x","brief":"   ","sources":["mail"]}`,
		"unknown source":   `{"brief":"b","sources":["bank"]}`,
		"bad schedule":     `{"brief":"b","sources":["mail"],"schedule":"hourly"}`,
		"bad time":         `{"brief":"b","sources":["mail"],"schedule":"daily","atTime":"25:99"}`,
		"too long a brief": `{"brief":"` + strings.Repeat("x", store.ViewBriefMax+1) + `","sources":["mail"]}`,
	} {
		if res := do(h, "POST", "/api/v1/views/new", tok, body); res.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, res.Code, res.Body.String())
		}
	}
	after, _ := srv.Store.Docs(ctx, "", "")
	if len(after) != len(before) {
		t.Fatalf("a refused view left %d document(s) behind", len(after)-len(before))
	}
	if vs, _ := srv.Store.Views(ctx, ""); len(vs) != 0 {
		t.Fatalf("a refused view was pinned: %+v", vs)
	}
}

func TestANewViewCanStartOnASchedule(t *testing.T) {
	_, h, tok, _ := viewRig(t)
	viewRefresher = func(context.Context, store.View, string) (string, error) { return "# x", nil }
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	res := do(h, "POST", "/api/v1/views/new", tok, `{"brief":"b","sources":["tasks"],"schedule":"weekly","dayOfWeek":2,"atTime":"07:30"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if v := viewJSON(t, res.Body); v.Schedule != "weekly" || v.DayOfWeek != 2 || v.AtTime != "07:30" || v.NextRunAt == "" {
		t.Fatalf("%+v", v)
	}
}

// It is yours alone, like a pinned one: another person cannot read or refresh it.
func TestANewViewBelongsToWhoMadeIt(t *testing.T) {
	srv, h, tok, _ := viewRig(t)
	viewRefresher = func(context.Context, store.View, string) (string, error) { return "# x", nil }
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	res := do(h, "POST", "/api/v1/views/new", tok, `{"brief":"b","sources":["tasks"]}`)
	v := viewJSON(t, res.Body)
	if v.Owner == "" {
		t.Fatal("a new view has no owner")
	}
	doc, _ := srv.Store.Doc(context.Background(), v.DocID)
	if doc.Owner != v.Owner {
		t.Fatalf("the document's owner %q is not the view's %q", doc.Owner, v.Owner)
	}
}

// Bookmarks: the person's own choice of which views stay at the top of the left bar.
func TestBookmarkingAViewIsYoursAndSurvivesRefreshAndNeverTravels(t *testing.T) {
	srv, h, tok, d := viewRig(t)
	ctx := context.Background()
	v := pin(t, h, tok, `{"docId":"`+d.ID+`","brief":"Show my accounts","sources":["tasks"]}`)
	if v.Bookmarked {
		t.Fatal("a new view starts unbookmarked")
	}
	res := do(h, "POST", "/api/v1/views/"+v.ID+"/bookmark", tok, `{"on":true}`)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"bookmarked":true`) {
		t.Fatalf("bookmark: %d %s", res.Code, res.Body.String())
	}
	if got, _ := srv.Store.View(ctx, v.ID); !got.Bookmarked {
		t.Fatal("not stored")
	}
	// Changing the recipe or refreshing does not drop it.
	do(h, "PUT", "/api/v1/views", tok, `{"docId":"`+d.ID+`","brief":"Changed","sources":["tasks"]}`)
	viewRefresher = func(context.Context, store.View, string) (string, error) { return "# n", nil }
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	_, _ = srv.RefreshView(ctx, v.ID, true, time.Now())
	if got, _ := srv.Store.View(ctx, v.ID); !got.Bookmarked || got.Brief != "Changed" {
		t.Fatalf("a recipe change or a refresh dropped the bookmark: %+v", got)
	}
	// What is exported and imported is the recipe, never the bookmark: a shared view is the receiver's to place.
	exp := do(h, "GET", "/api/v1/views/"+v.ID+"/export", tok, "")
	if strings.Contains(strings.ToLower(exp.Body.String()), "bookmark") {
		t.Fatalf("the export carries the bookmark: %s", exp.Body.String())
	}
	imp := do(h, "POST", "/api/v1/views/import", tok, exp.Body.String())
	if imp.Code != http.StatusOK {
		t.Fatalf("import: %d %s", imp.Code, imp.Body.String())
	}
	var out struct{ View store.View }
	_ = json.Unmarshal(imp.Body.Bytes(), &out)
	if out.View.Bookmarked {
		t.Fatal("an imported view arrived bookmarked")
	}
	// Off again.
	res = do(h, "POST", "/api/v1/views/"+v.ID+"/bookmark", tok, `{"on":false}`)
	if got, _ := srv.Store.View(ctx, v.ID); got.Bookmarked {
		t.Fatalf("not taken off: %s", res.Body.String())
	}
}

func TestOnlyTheOwnerBookmarksAView(t *testing.T) {
	srv, h, tok, d := viewRig(t)
	v := pin(t, h, tok, `{"docId":"`+d.ID+`","brief":"b","sources":["tasks"]}`)
	if err := srv.Store.BookmarkView(context.Background(), "someone-else", v.ID, true); err == nil {
		t.Fatal("another person bookmarked it")
	}
	if got, _ := srv.Store.View(context.Background(), v.ID); got.Bookmarked {
		t.Fatal("it was bookmarked anyway")
	}
	if res := do(h, "POST", "/api/v1/views/nope/bookmark", tok, `{"on":true}`); res.Code != http.StatusNotFound {
		t.Fatalf("a view that is not there: %d", res.Code)
	}
}

func TestANewViewIsAlicesAloneToo(t *testing.T) {
	srv, h := newTestServer(t)
	alice, _, at, bt := twoPeople(t, srv)
	viewRefresher = func(context.Context, store.View, string) (string, error) { return "# x", nil }
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	res := do(h, "POST", "/api/v1/views/new", at, `{"brief":"my accounts","sources":["tasks"]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	v := viewJSON(t, res.Body)
	if v.Owner != alice.ID {
		t.Fatalf("owner %q, want alice %q", v.Owner, alice.ID)
	}
	var list struct{ Views []store.View }
	_ = json.Unmarshal(do(h, "GET", "/api/v1/views", bt, "").Body.Bytes(), &list)
	if len(list.Views) != 0 {
		t.Fatalf("bob sees alice's new view: %+v", list.Views)
	}
	if r := do(h, "POST", "/api/v1/views/"+v.ID+"/refresh", bt, "{}"); r.Code != http.StatusNotFound {
		t.Fatalf("bob refreshed it: %d", r.Code)
	}
}
