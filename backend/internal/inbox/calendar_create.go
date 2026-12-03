package inbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Creating a calendar event with guests: an invite. It reaches other people (the provider emails them), so it is a
 * "send": the assistant tool is held until the person approves it in Dispatch, naming the title, the time and who is invited.
 *
 *   Google:  Calendar API events.insert (calendar.events, asked at connect; older accounts say "reconnect").
 *   Outlook: Graph POST /me/events (Calendars.ReadWrite, asked at sign-in and on refresh; older accounts say "reconnect").
 *
 * The provider sends the invitations (sendUpdates=all, Outlook's own), so each guest gets the provider's own invite, with
 * Accept, Maybe and Decline, from the person's own address.
 */

// NewEvent is an invite to make.
type NewEvent struct {
	// Account is the connection to create it in: gmail, outlook~2 and so on (from inbox_accounts).
	Account     string   `json:"account"`
	Title       string   `json:"title"`
	Start       string   `json:"start"` // RFC 3339, with its offset
	End         string   `json:"end"`
	Attendees   []string `json:"attendees"`
	Description string   `json:"description"`
	Location    string   `json:"location"`
	// Online adds a call link (Google Meet, or Teams for Outlook).
	Online bool `json:"online"`
}

// CreatedEvent is what the provider made.
type CreatedEvent struct {
	ID      string `json:"id"`
	Account string `json:"account"`
	Link    string `json:"link,omitempty"`
	JoinURL string `json:"joinUrl,omitempty"`
}

// ErrCalendarWriteScope: the account was connected before Dispatch asked to create events.
func errCalendarWrite(provider string) error {
	return fmt.Errorf("%s did not allow creating events: reconnect this account in Preferences → Connectors to let Dispatch create invites", provider)
}

const maxInviteGuests = 50

// Validate checks an event and returns it with cleaned guests and UTC times.
func (e NewEvent) validate() (NewEvent, time.Time, time.Time, error) {
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" || len(e.Title) > 300 {
		return e, time.Time{}, time.Time{}, errors.New("say what the meeting is called (300 characters at most)")
	}
	if len(e.Description) > 20000 || len(e.Location) > 500 {
		return e, time.Time{}, time.Time{}, errors.New("the description or location is too long")
	}
	start, err := time.Parse(time.RFC3339, strings.TrimSpace(e.Start))
	if err != nil {
		return e, start, start, errors.New("start must be a date and time with its offset, like 2026-11-17T15:00:00+05:30")
	}
	end, err := time.Parse(time.RFC3339, strings.TrimSpace(e.End))
	if err != nil {
		return e, start, end, errors.New("end must be a date and time with its offset, like 2026-11-17T15:30:00+05:30")
	}
	if !end.After(start) || end.Sub(start) > 24*time.Hour {
		return e, start, end, errors.New("the meeting must end after it starts, and last a day at most")
	}
	if start.After(time.Now().AddDate(2, 0, 0)) || start.Before(time.Now().Add(-24*time.Hour)) {
		return e, start, end, errors.New("the start is too far in the past or the future")
	}
	var guests []string
	seen := map[string]bool{}
	for _, a := range e.Attendees {
		p, err := mail.ParseAddress(strings.TrimSpace(a))
		if err != nil {
			return e, start, end, fmt.Errorf("%q is not an email address", a)
		}
		k := strings.ToLower(p.Address)
		if seen[k] {
			continue
		}
		seen[k] = true
		guests = append(guests, p.Address)
	}
	if len(guests) > maxInviteGuests {
		return e, start, end, fmt.Errorf("too many guests (%d at most)", maxInviteGuests)
	}
	e.Attendees = guests
	return e, start.UTC(), end.UTC(), nil
}

// CreateEvent makes the event in the chosen account's calendar and has the provider invite the guests.
func (s *Service) CreateEvent(ctx context.Context, in NewEvent) (CreatedEvent, error) {
	ev, start, end, err := in.validate()
	if err != nil {
		return CreatedEvent{}, err
	}
	conns, err := s.Store.InboxIntegrations(ctx)
	if err != nil {
		return CreatedEvent{}, err
	}
	var conn store.InboxIntegration
	for _, c := range conns {
		if c.Source == in.Account && (store.ConnKind(c.Source) == "gmail" || store.ConnKind(c.Source) == "outlook") {
			conn = c
		}
	}
	if conn.Source == "" {
		return CreatedEvent{}, fmt.Errorf("no Gmail or Outlook account %q: use an id from inbox_accounts", in.Account)
	}
	var out CreatedEvent
	switch store.ConnKind(conn.Source) {
	case "gmail":
		out, err = s.googleCreate(ctx, conn.Source, ev, start, end)
	default:
		out, err = s.outlookCreate(ctx, conn.Source, ev, start, end)
	}
	out.Account = conn.Account
	return out, err
}

func (s *Service) googleCreate(ctx context.Context, conn string, ev NewEvent, start, end time.Time) (CreatedEvent, error) {
	g := s.gmailFor(conn)
	token, err := g.Token(ctx)
	if err != nil {
		return CreatedEvent{}, err
	}
	body := map[string]any{
		"summary":     ev.Title,
		"description": ev.Description,
		"location":    ev.Location,
		"start":       map[string]string{"dateTime": start.Format(time.RFC3339), "timeZone": "UTC"},
		"end":         map[string]string{"dateTime": end.Format(time.RFC3339), "timeZone": "UTC"},
	}
	var guests []map[string]string
	for _, a := range ev.Attendees {
		guests = append(guests, map[string]string{"email": a})
	}
	if len(guests) > 0 {
		body["attendees"] = guests
	}
	if ev.Online {
		rid := make([]byte, 8)
		_, _ = rand.Read(rid)
		body["conferenceData"] = map[string]any{"createRequest": map[string]any{
			"requestId": hex.EncodeToString(rid), "conferenceSolutionKey": map[string]string{"type": "hangoutsMeet"},
		}}
	}
	b, _ := json.Marshal(body)
	q := url.Values{"sendUpdates": {"all"}}
	if ev.Online {
		q.Set("conferenceDataVersion", "1")
	}
	cal := &Gmail{HTTP: g.HTTP, Base: googleCalendarAPI}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, cal.base()+"/calendars/primary/events?"+q.Encode(), bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := cal.client().Do(req)
	if err != nil {
		return CreatedEvent{}, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized {
		return CreatedEvent{}, errCalendarWrite("Google")
	}
	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Error.Message != "" {
			return CreatedEvent{}, fmt.Errorf("Google Calendar: %s", e.Error.Message)
		}
		return CreatedEvent{}, fmt.Errorf("Google Calendar: HTTP %d", res.StatusCode)
	}
	var r struct {
		ID          string `json:"id"`
		HTMLLink    string `json:"htmlLink"`
		HangoutLink string `json:"hangoutLink"`
	}
	_ = json.NewDecoder(res.Body).Decode(&r)
	return CreatedEvent{ID: "google:" + r.ID, Link: r.HTMLLink, JoinURL: r.HangoutLink}, nil
}

func (s *Service) outlookCreate(ctx context.Context, conn string, ev NewEvent, start, end time.Time) (CreatedEvent, error) {
	m := s.microsoftFor("microsoft"+store.ConnSuffix(conn), s.accountOf(ctx, conn))
	body := map[string]any{
		"subject":  ev.Title,
		"body":     map[string]string{"contentType": "text", "content": ev.Description},
		"start":    map[string]string{"dateTime": start.Format("2006-01-02T15:04:05"), "timeZone": "UTC"},
		"end":      map[string]string{"dateTime": end.Format("2006-01-02T15:04:05"), "timeZone": "UTC"},
		"location": map[string]string{"displayName": ev.Location},
	}
	var guests []map[string]any
	for _, a := range ev.Attendees {
		guests = append(guests, map[string]any{"emailAddress": map[string]string{"address": a}, "type": "required"})
	}
	if len(guests) > 0 {
		body["attendees"] = guests
	}
	if ev.Online {
		body["isOnlineMeeting"], body["onlineMeetingProvider"] = true, "teamsForBusiness"
	}
	var r struct {
		ID            string `json:"id"`
		WebLink       string `json:"webLink"`
		OnlineMeeting *struct {
			JoinURL string `json:"joinUrl"`
		} `json:"onlineMeeting"`
	}
	if err := m.do(ctx, http.MethodPost, "/me/events", body, &r); err != nil {
		if errors.Is(err, errForbidden) {
			return CreatedEvent{}, errCalendarWrite("Microsoft")
		}
		return CreatedEvent{}, err
	}
	out := CreatedEvent{ID: "outlook:" + r.ID, Link: r.WebLink}
	if r.OnlineMeeting != nil {
		out.JoinURL = r.OnlineMeeting.JoinURL
	}
	return out, nil
}
