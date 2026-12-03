package api

import (
	"net/http"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

// GET /api/v1/calendar?days=1: today's meetings (from now's day start to
// the end of the window) across the connected Outlook and Google accounts,
// with whether each account's calendar could be read.
func (s *Server) handleCalendar(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	now := time.Now()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	days := 1
	if d := r.URL.Query().Get("days"); d == "7" {
		days = 7
	}
	events, accounts, err := s.Inbox.Calendar(r.Context(), from, from.AddDate(0, 0, days))
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	if events == nil {
		events = []inbox.CalendarEvent{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"events": events, "accounts": accounts})
}

// GET /api/v1/calendar/now: the meeting starting now (from 5 minutes before
// its start to 10 minutes after), or none. The pet asks this every minute:
// it nudges 5 minutes before (Join · Join + take notes · Ignore) and again at
// the start if you have not joined (no call on the mic, not recording).
func (s *Server) handleCalendarNow(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	now := time.Now()
	events, _, err := s.Inbox.Calendar(r.Context(), now.Add(-10*time.Minute), now.Add(startsWithin))
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"event": startingNow(events, now)})
}

// startsWithin: how early the first nudge comes.
const startsWithin = 5 * time.Minute

// startingNow: the meeting whose start is within [-5 min, +10 min] of now,
// the closest first. A meeting that started long ago is not "starting".
func startingNow(events []inbox.CalendarEvent, now time.Time) *inbox.CalendarEvent {
	var best *inbox.CalendarEvent
	bestGap := time.Duration(1 << 62)
	for i := range events {
		st, err := time.Parse(time.RFC3339, events[i].Start)
		if err != nil {
			continue
		}
		gap := now.Sub(st)
		if gap < -startsWithin || gap > 10*time.Minute {
			continue
		}
		if gap < 0 {
			gap = -gap
		}
		if gap < bestGap {
			best, bestGap = &events[i], gap
		}
	}
	return best
}

// POST /api/v1/calendar/events {account, title, start, end, attendees, description, location, online}: an invite. The provider
// emails the guests, so reaching it from an agent or the pet goes through the held "calendar_create" tool (approved in Dispatch);
// a person using the app is the approval.
func (s *Server) handleCalendarCreate(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body inbox.NewEvent
	if !s.decode(w, r, &body) {
		return
	}
	made, err := s.Inbox.CreateEvent(r.Context(), body)
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"created": true, "event": made})
}
