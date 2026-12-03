package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// rewrite sends every request (Graph, Google) to one fake server.
type rewrite struct{ to *url.URL }

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	req.URL.Scheme, req.URL.Host = r.to.Scheme, r.to.Host
	req.Host = r.to.Host
	return http.DefaultTransport.RoundTrip(req)
}

// Today's meetings from Outlook (Graph) and Google, merged: cancelled, free,
// all-day and declined left out, you not listed as an attendee, one meeting
// in both calendars once; an account without the calendar permission says
// to reconnect; the one starting now is picked for the pet.
func TestCalendarMergesOutlookAndGoogle(t *testing.T) {
	srv, h := mcpTestServer(t)
	now := time.Now().UTC().Truncate(time.Minute)
	at := func(d time.Duration) string { return now.Add(d).Format("2006-01-02T15:04:05.0000000") }
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/me/calendarView"):
			if !strings.Contains(r.Header.Get("Prefer"), "UTC") {
				t.Errorf("no UTC prefer: %q", r.Header.Get("Prefer"))
			}
			_, _ = w.Write([]byte(`{"value":[
				{"id":"a","subject":"HDFC weekly sync","start":{"dateTime":"` + at(2*time.Minute) + `"},"end":{"dateTime":"` + at(32*time.Minute) + `"},"isOnlineMeeting":true,"onlineMeeting":{"joinUrl":"https://teams.microsoft.com/l/meetup-join/x"},"attendees":[{"emailAddress":{"name":"Priya","address":"priya@hdfc.com"}},{"emailAddress":{"name":"Me","address":"me@x.in"}}]},
				{"id":"b","subject":"Cancelled thing","isCancelled":true,"start":{"dateTime":"` + at(time.Hour) + `"},"end":{"dateTime":"` + at(2*time.Hour) + `"}},
				{"id":"c","subject":"Focus time","showAs":"free","start":{"dateTime":"` + at(3*time.Hour) + `"},"end":{"dateTime":"` + at(4*time.Hour) + `"}}
			]}`))
		case strings.HasSuffix(r.URL.Path, "/calendars/primary/events"):
			_, _ = w.Write([]byte(`{"items":[
				{"id":"g1","summary":"HDFC weekly sync","start":{"dateTime":"` + now.Add(2*time.Minute).Format(time.RFC3339) + `"},"end":{"dateTime":"` + now.Add(32*time.Minute).Format(time.RFC3339) + `"}},
				{"id":"g2","summary":"Interview: backend","start":{"dateTime":"` + now.Add(5*time.Hour).Format(time.RFC3339) + `"},"end":{"dateTime":"` + now.Add(6*time.Hour).Format(time.RFC3339) + `"},"hangoutLink":"https://meet.google.com/abc","attendees":[{"email":"me@g.in","self":true,"responseStatus":"accepted"},{"email":"c@x.in","displayName":"Candidate"},{"email":"room@r","resource":true}]},
				{"id":"g3","summary":"Declined","start":{"dateTime":"` + now.Add(7*time.Hour).Format(time.RFC3339) + `"},"end":{"dateTime":"` + now.Add(8*time.Hour).Format(time.RFC3339) + `"},"attendees":[{"email":"me@g.in","self":true,"responseStatus":"declined"}]},
				{"id":"g4","summary":"Holiday","start":{"date":"2026-10-05"},"end":{"date":"2026-10-06"}}
			]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()
	u, _ := url.Parse(fake.URL)
	srv.Inbox.HTTP = &http.Client{Transport: rewrite{u}}
	ctx := context.Background()
	exp := time.Now().Add(time.Hour).Format(time.RFC3339)
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "microsoft", inbox.Tokens{AccessToken: "m", RefreshToken: "r", ExpiresAt: exp})
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "g", RefreshToken: "r", ExpiresAt: exp})
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "outlook", Account: "me@x.in", Status: "connected"})
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@g.in", Status: "connected"})

	res := do(h, "GET", "/api/v1/calendar", "", "")
	body := res.Body.String()
	if res.Code != 200 {
		t.Fatalf("calendar: %d %s", res.Code, body)
	}
	for _, want := range []string{"HDFC weekly sync", "Interview: backend", `"Priya"`, `"Candidate"`, "meetup-join", "meet.google.com/abc"} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in %s", want, body)
		}
	}
	for _, not := range []string{"Cancelled thing", "Focus time", "Declined", "Holiday", "me@x.in\"]", "room@r"} {
		if strings.Contains(body, not) {
			t.Fatalf("should leave out %s: %s", not, body)
		}
	}
	if strings.Count(body, "HDFC weekly sync") != 1 {
		t.Fatalf("one meeting in two calendars should show once: %s", body)
	}
	res = do(h, "GET", "/api/v1/calendar/now", "", "")
	if !strings.Contains(res.Body.String(), "HDFC weekly sync") {
		t.Fatalf("now: %s", res.Body.String())
	}
}

// A Google account connected before the calendar permission: reconnect.
func TestCalendarSaysReconnectWithoutScope(t *testing.T) {
	srv, h := mcpTestServer(t)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer fake.Close()
	u, _ := url.Parse(fake.URL)
	srv.Inbox.HTTP = &http.Client{Transport: rewrite{u}}
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "g", RefreshToken: "r", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	_ = srv.Store.PutInboxIntegration(context.Background(), store.InboxIntegration{Source: "gmail", Account: "me@g.in", Status: "connected"})
	res := do(h, "GET", "/api/v1/calendar", "", "")
	if res.Code != 200 || !strings.Contains(res.Body.String(), "reconnect this Google account") || !strings.Contains(res.Body.String(), `"ok":false`) {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
}

func TestStartingNowWindow(t *testing.T) {
	now := time.Now()
	ev := func(title string, d time.Duration) inbox.CalendarEvent {
		return inbox.CalendarEvent{Title: title, Start: now.Add(d).UTC().Format(time.RFC3339)}
	}
	got := startingNow([]inbox.CalendarEvent{ev("long ago", -40*time.Minute), ev("soon", 2*time.Minute), ev("later", 20*time.Minute)}, now)
	if got == nil || got.Title != "soon" {
		t.Fatalf("got %+v", got)
	}
	if startingNow([]inbox.CalendarEvent{ev("later", 20*time.Minute)}, now) != nil {
		t.Fatal("a meeting 20 minutes away is not starting")
	}
	// The first nudge comes 5 minutes before.
	if got := startingNow([]inbox.CalendarEvent{ev("in five", 4*time.Minute+50*time.Second)}, now); got == nil {
		t.Fatal("a meeting under 5 minutes away should be offered")
	}
	if startingNow([]inbox.CalendarEvent{ev("in six", 6*time.Minute)}, now) != nil {
		t.Fatal("6 minutes away is too early")
	}
}
