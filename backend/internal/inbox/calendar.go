package inbox

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Calendar: today's meetings from the connected accounts, so a meeting's
 * notes can start with its title and attendees already filled in
 * (docs/MEETINGS_PLAN.md, M2 calendar link), and so the pet can offer
 * "Take notes for <meeting>?" as it starts.
 *
 *   Outlook: Graph calendarView (Calendars.Read, already granted at connect).
 *   Google:  Calendar API events (calendar.readonly). Accounts connected
 *            before Dispatch asked for it say "reconnect to see the calendar".
 *
 * Read only; nothing is kept: events are read when asked (a few times a
 * minute at most, by the pet's poll).
 */

// CalendarEvent is one meeting, as the pet and the recorder need it.
type CalendarEvent struct {
	ID        string   `json:"id"`
	Account   string   `json:"account"`
	Title     string   `json:"title"`
	Start     string   `json:"start"`
	End       string   `json:"end"`
	Attendees []string `json:"attendees"`
	// JoinURL: the call link (Teams, Zoom, Meet), when the event has one.
	JoinURL string `json:"joinUrl,omitempty"`
	Online  bool   `json:"online"`
}

// CalendarAccount says whether an account's calendar could be read.
type CalendarAccount struct {
	Conn    string `json:"conn"`
	Account string `json:"account"`
	OK      bool   `json:"ok"`
	Note    string `json:"note,omitempty"`
}

var callLink = regexp.MustCompile(`https://[^\s"<>]*(zoom\.us/j|meet\.google\.com|teams\.microsoft\.com/l/meetup-join|teams\.live\.com)[^\s"<>]*`)

// Calendar reads every connected mail account's events between from and to.
func (s *Service) Calendar(ctx context.Context, from, to time.Time) ([]CalendarEvent, []CalendarAccount, error) {
	conns, err := s.Store.InboxIntegrations(ctx)
	if err != nil {
		return nil, nil, err
	}
	var events []CalendarEvent
	var accounts []CalendarAccount
	for _, c := range conns {
		var got []CalendarEvent
		var err error
		switch store.ConnKind(c.Source) {
		case "outlook":
			got, err = s.outlookCalendar(ctx, c.Source, from, to)
		case "gmail":
			got, err = s.googleCalendar(ctx, c.Source, from, to)
		default:
			continue
		}
		a := CalendarAccount{Conn: c.Source, Account: c.Account, OK: err == nil}
		if err != nil {
			a.Note = err.Error()
		}
		accounts = append(accounts, a)
		for i := range got {
			got[i].Account = c.Account
		}
		events = append(events, got...)
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Start < events[j].Start })
	return dedupeEvents(events), accounts, nil
}

// dedupeEvents: one meeting in two calendars (you were invited on both
// accounts) shows once, with what each copy knows (attendees, call link).
func dedupeEvents(in []CalendarEvent) []CalendarEvent {
	at := map[string]int{}
	var out []CalendarEvent
	for _, e := range in {
		k := strings.ToLower(strings.TrimSpace(e.Title)) + "|" + e.Start
		i, dup := at[k]
		if !dup {
			at[k] = len(out)
			out = append(out, e)
			continue
		}
		have := &out[i]
		if len(e.Attendees) > len(have.Attendees) {
			have.Attendees = e.Attendees
		}
		if have.JoinURL == "" {
			have.JoinURL = e.JoinURL
		}
		have.Online = have.Online || e.Online
	}
	return out
}

func (s *Service) outlookCalendar(ctx context.Context, conn string, from, to time.Time) ([]CalendarEvent, error) {
	m := s.microsoftFor("microsoft"+store.ConnSuffix(conn), s.accountOf(ctx, conn))
	var r struct {
		Value []struct {
			ID          string `json:"id"`
			Subject     string `json:"subject"`
			IsCancelled bool   `json:"isCancelled"`
			IsAllDay    bool   `json:"isAllDay"`
			ShowAs      string `json:"showAs"`
			Start       struct {
				DateTime string `json:"dateTime"`
			} `json:"start"`
			End struct {
				DateTime string `json:"dateTime"`
			} `json:"end"`
			IsOnlineMeeting bool `json:"isOnlineMeeting"`
			OnlineMeeting   *struct {
				JoinURL string `json:"joinUrl"`
			} `json:"onlineMeeting"`
			Location struct {
				DisplayName string `json:"displayName"`
			} `json:"location"`
			BodyPreview string `json:"bodyPreview"`
			Attendees   []struct {
				EmailAddress struct {
					Name    string `json:"name"`
					Address string `json:"address"`
				} `json:"emailAddress"`
			} `json:"attendees"`
		} `json:"value"`
	}
	q := url.Values{
		"startDateTime": {from.UTC().Format(time.RFC3339)},
		"endDateTime":   {to.UTC().Format(time.RFC3339)},
		"$select":       {"id,subject,isCancelled,isAllDay,showAs,start,end,isOnlineMeeting,onlineMeeting,location,bodyPreview,attendees"},
		"$orderby":      {"start/dateTime"},
		"$top":          {"50"},
	}
	// Times in UTC, so they compare with Google's.
	if err := m.getPrefer(ctx, "/me/calendarView", q, &r, `outlook.timezone="UTC"`); err != nil {
		return nil, err
	}
	me := strings.ToLower(s.accountOf(ctx, conn))
	var out []CalendarEvent
	for _, e := range r.Value {
		if e.IsCancelled || e.IsAllDay || e.ShowAs == "free" {
			continue
		}
		ev := CalendarEvent{ID: "outlook:" + e.ID, Title: strings.TrimSpace(e.Subject), Start: graphUTC(e.Start.DateTime), End: graphUTC(e.End.DateTime), Online: e.IsOnlineMeeting}
		if e.OnlineMeeting != nil {
			ev.JoinURL = e.OnlineMeeting.JoinURL
		}
		if ev.JoinURL == "" {
			ev.JoinURL = callLink.FindString(e.Location.DisplayName + " " + e.BodyPreview)
		}
		ev.Online = ev.Online || ev.JoinURL != ""
		for _, a := range e.Attendees {
			if strings.EqualFold(a.EmailAddress.Address, me) {
				continue
			}
			ev.Attendees = append(ev.Attendees, orStr(a.EmailAddress.Name, a.EmailAddress.Address))
		}
		out = append(out, ev)
	}
	return out, nil
}

// graphUTC: Graph's "2026-10-04T09:30:00.0000000" (UTC, as asked) → RFC 3339.
func graphUTC(s string) string {
	if t, err := time.Parse("2006-01-02T15:04:05.0000000", s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	if t, err := time.Parse("2006-01-02T15:04:05", s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return s
}

var googleCalendarAPI = "https://www.googleapis.com/calendar/v3"

// SetGoogleCalendarBaseForTest points calendar calls at a test server.
func SetGoogleCalendarBaseForTest(base string) {
	if base == "" {
		base = "https://www.googleapis.com/calendar/v3"
	}
	googleCalendarAPI = base
}

// ErrCalendarScope: the Google account was connected before Dispatch asked
// to read the calendar.
var ErrCalendarScope = errors.New("reconnect this Google account to let Dispatch see its calendar")

func (s *Service) googleCalendar(ctx context.Context, conn string, from, to time.Time) ([]CalendarEvent, error) {
	g := s.gmailFor(conn)
	token, err := g.Token(ctx)
	if err != nil {
		return nil, err
	}
	var r struct {
		Items []struct {
			ID           string `json:"id"`
			Summary      string `json:"summary"`
			Status       string `json:"status"`
			Transparency string `json:"transparency"`
			HangoutLink  string `json:"hangoutLink"`
			Location     string `json:"location"`
			Description  string `json:"description"`
			Start        struct {
				DateTime string `json:"dateTime"`
			} `json:"start"`
			End struct {
				DateTime string `json:"dateTime"`
			} `json:"end"`
			Attendees []struct {
				Email          string `json:"email"`
				DisplayName    string `json:"displayName"`
				Self           bool   `json:"self"`
				Resource       bool   `json:"resource"`
				ResponseStatus string `json:"responseStatus"`
			} `json:"attendees"`
		} `json:"items"`
	}
	q := url.Values{
		"timeMin":      {from.UTC().Format(time.RFC3339)},
		"timeMax":      {to.UTC().Format(time.RFC3339)},
		"singleEvents": {"true"},
		"orderBy":      {"startTime"},
		"maxResults":   {"50"},
	}
	cal := &Gmail{HTTP: g.HTTP, Base: googleCalendarAPI}
	if err := cal.get(ctx, token, "/calendars/primary/events", q, &r); err != nil {
		if strings.Contains(err.Error(), "HTTP 403") || strings.Contains(err.Error(), "HTTP 401") {
			return nil, ErrCalendarScope
		}
		return nil, err
	}
	var out []CalendarEvent
	for _, e := range r.Items {
		if e.Status == "cancelled" || e.Start.DateTime == "" || e.Transparency == "transparent" {
			continue // all-day, free, or cancelled
		}
		declined := false
		ev := CalendarEvent{ID: "google:" + e.ID, Title: strings.TrimSpace(e.Summary), Start: rfcUTC(e.Start.DateTime), End: rfcUTC(e.End.DateTime), JoinURL: e.HangoutLink}
		for _, a := range e.Attendees {
			if a.Self {
				declined = a.ResponseStatus == "declined"
				continue
			}
			if a.Resource {
				continue
			}
			ev.Attendees = append(ev.Attendees, orStr(a.DisplayName, a.Email))
		}
		if declined {
			continue
		}
		if ev.JoinURL == "" {
			ev.JoinURL = callLink.FindString(e.Location + " " + e.Description)
		}
		ev.Online = ev.JoinURL != ""
		out = append(out, ev)
	}
	return out, nil
}

func rfcUTC(s string) string {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return s
}
