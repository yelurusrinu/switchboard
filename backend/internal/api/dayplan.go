package api

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/dayplan"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Plan my day.
 *
 *   GET  /api/v1/dayplan?day=YYYY-MM-DD&start=09:00&end=18:00
 *        today's meetings (fixed), the person's open tasks with what they set
 *        for the day, and where each unplaced task would go.
 *   PUT  /api/v1/dayplan/{taskId}   {day, start, minutes, priority}
 *        place, size or rank one task for a day ("start" is "HH:MM" or "" to unplace).
 *
 * The plan lives in Dispatch. Nothing here writes to a calendar: the calendar
 * connection is read-only, and moving a block moves only the block.
 */

type planTask struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Project     string `json:"project"`
	Source      string `json:"source"`
	Placed      bool   `json:"placed"`   // the person put it at Start
	Start       string `json:"start"`    // HH:MM, "" when it did not fit
	Minutes     int    `json:"minutes"`  // length it is planned for
	Sized       bool   `json:"sized"`    // the person set the length
	Priority    int    `json:"priority"` // 1 first, 2, 3 later (what is used)
	PrioritySet bool   `json:"prioritySet"`
	Suggested   int    `json:"suggested"`
	Why         string `json:"why,omitempty"`
	Fits        bool   `json:"fits"`
	Clash       bool   `json:"clash,omitempty"`
}

type planMeeting struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Start string `json:"start"`
	End   string `json:"end"`
	Join  string `json:"joinUrl,omitempty"`
}

func (s *Server) handleDayPlan(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	q := r.URL.Query()
	loc := time.Now().Location()
	day := strings.TrimSpace(q.Get("day"))
	if day == "" {
		day = time.Now().In(loc).Format("2006-01-02")
	}
	dayStart, err := time.ParseInLocation("2006-01-02", day, loc)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "day is YYYY-MM-DD.", err)
		return
	}
	ws, we := dayplan.ParseClock(orText(q.Get("start"), "09:00")), dayplan.ParseClock(orText(q.Get("end"), "18:00"))
	if ws < 0 || we < 0 || we <= ws {
		ws, we = 9*60, 18*60
	}
	// The calendar is only read. A calendar that cannot be read is not an error:
	// the plan is shown without meetings, and says so.
	events, accounts, calErr := s.Inbox.Calendar(r.Context(), dayStart, dayStart.AddDate(0, 0, 1))
	var meetings []planMeeting
	var busy []dayplan.Busy
	for _, e := range events {
		st, e1 := time.Parse(time.RFC3339, e.Start)
		en, e2 := time.Parse(time.RFC3339, e.End)
		if e1 != nil || e2 != nil {
			continue
		}
		sm, em, ok := minutesWithin(st.In(loc), en.In(loc), dayStart)
		if !ok {
			continue
		}
		meetings = append(meetings, planMeeting{ID: e.ID, Title: e.Title, Start: dayplan.Clock(sm), End: dayplan.Clock(em % (24 * 60)), Join: e.JoinURL})
		busy = append(busy, dayplan.Busy{Title: e.Title, Start: sm, End: em})
	}
	sort.SliceStable(meetings, func(i, j int) bool { return meetings[i].Start < meetings[j].Start })

	// "Your tasks" is what the Tasks page calls them: every manual task you can see,
	// whether you typed it or it was made from an Inbox message or an agent's session.
	// (Only your own "me:" list would have left out the ones made from messages.)
	caller := userFrom(r.Context())
	all, err := s.visibleManualTasks(r.Context(), caller)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read tasks.", err)
		return
	}
	set, err := s.Store.DayPlan(r.Context(), day)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the plan.", err)
		return
	}
	var items []dayplan.Item
	meta := map[string]*planTask{}
	for i, t := range all {
		if t.Source != store.TaskSourceManual || t.Status != store.TaskOpen {
			continue
		}
		p := set[t.ID]
		sug, why := suggestPriorityText(t.Title + " " + t.Detail)
		pt := &planTask{ID: t.ID, Title: t.Title, Project: t.Project, Source: t.Source, Minutes: p.Minutes, Sized: p.Minutes > 0, Suggested: sug, Why: why, PrioritySet: p.Priority > 0}
		meta[t.ID] = pt
		start := -1
		if _, ok := set[t.ID]; ok && p.StartMin >= 0 {
			start = p.StartMin
		}
		items = append(items, dayplan.Item{ID: t.ID, Priority: p.Priority, Suggested: sug, Minutes: p.Minutes, Start: start, Order: i})
	}
	now := time.Now().In(loc)
	from := ws
	if day == now.Format("2006-01-02") {
		from = now.Hour()*60 + now.Minute()
	}
	entries := dayplan.Plan(busy, items, ws, we, from)
	tasks := make([]planTask, 0, len(entries))
	for _, e := range entries {
		pt := meta[e.ID]
		pt.Start, pt.Minutes, pt.Priority, pt.Fits, pt.Clash = dayplan.Clock(e.Start), e.Minutes, e.Priority, e.Fits, e.Clash
		pt.Placed = set[e.ID].StartMin >= 0 && set[e.ID].TaskID != ""
		tasks = append(tasks, *pt)
	}
	sort.SliceStable(tasks, func(i, j int) bool {
		if (tasks[i].Start == "") != (tasks[j].Start == "") {
			return tasks[j].Start == ""
		}
		return tasks[i].Start < tasks[j].Start
	})
	resp := map[string]any{"day": day, "workStart": dayplan.Clock(ws), "workEnd": dayplan.Clock(we), "meetings": meetings, "tasks": tasks, "calendar": map[string]any{"accounts": accounts, "readOnly": true}}
	if calErr != nil {
		resp["calendarNote"] = calErr.Error()
	}
	if meetings == nil {
		resp["meetings"] = []planMeeting{}
	}
	s.writeJSON(w, http.StatusOK, resp)
}

// suggestPriorityText is a first guess at how important a task is, from its own
// words: a deadline or a blocker means first, "someday" means later. It is not a
// model: the same words always give the same answer, it says why, and the person's own
// choice always wins.
func suggestPriorityText(text string) (int, string) {
	t := strings.ToLower(text)
	has := func(words ...string) string {
		for _, w := range words {
			if strings.Contains(t, w) {
				return w
			}
		}
		return ""
	}
	if w := has("urgent", "asap", "today", "eod", "end of day", "overdue", "blocker", "blocking", "deadline", "by tomorrow", "p0", "p1"); w != "" {
		return 1, "mentions \"" + w + "\""
	}
	if w := has("someday", "when free", "nice to have", "low priority", "later", "if time", "p3"); w != "" {
		return 3, "mentions \"" + w + "\""
	}
	return 0, ""
}

func (s *Server) handleDayPlanSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Day      string  `json:"day"`
		Start    *string `json:"start"`
		Minutes  *int    `json:"minutes"`
		Priority *int    `json:"priority"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	caller := userFrom(r.Context())
	task, err := s.Store.Task(r.Context(), r.PathValue("taskId"))
	if err != nil || task.Source != store.TaskSourceManual || !s.canSeeTask(r.Context(), caller, task) {
		// Only your own (manual) tasks that you can see are planned here.
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such task of yours.", err)
		return
	}
	day := strings.TrimSpace(body.Day)
	if day == "" {
		day = time.Now().Format("2006-01-02")
	}
	cur, _ := s.Store.DayPlan(r.Context(), day)
	e := cur[task.ID]
	if e.TaskID == "" {
		e = store.DayPlanEntry{TaskID: task.ID, Day: day, StartMin: -1}
	}
	if body.Start != nil {
		if strings.TrimSpace(*body.Start) == "" {
			e.StartMin = -1
		} else if m := dayplan.ParseClock(*body.Start); m < 0 {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "start is HH:MM (24 hour), or empty to unplace it.", nil)
			return
		} else {
			e.StartMin = m
		}
	}
	if body.Minutes != nil {
		e.Minutes = *body.Minutes
	}
	if body.Priority != nil {
		e.Priority = *body.Priority
	}
	e.Day = day
	if err := s.Store.SetDayPlan(r.Context(), e); err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"saved": true, "taskId": task.ID, "day": day})
}

// minutesWithin is the part of a meeting that falls on `dayStart`'s day, as minutes
// into that day. A meeting that began yesterday starts at 00:00 today, one that runs
// past midnight ends at 24:00, and one that is not on this day at all is left out
// (ok is false). Reading only the clock times would put yesterday's 22:00 start on today.
func minutesWithin(st, en, dayStart time.Time) (start, end int, ok bool) {
	dayEnd := dayStart.AddDate(0, 0, 1)
	if !en.After(st) || !st.Before(dayEnd) || !en.After(dayStart) {
		return 0, 0, false
	}
	if st.Before(dayStart) {
		st = dayStart
	}
	if en.After(dayEnd) {
		en = dayEnd
	}
	start = st.Hour()*60 + st.Minute()
	end = int(en.Sub(dayStart) / time.Minute)
	if end > 24*60 {
		end = 24 * 60
	}
	return start, end, end > start
}

// canSeeTask: your own list, an Inbox-made task, or a session you may see.
func (s *Server) canSeeTask(ctx context.Context, caller *store.User, t *store.Task) bool {
	// A "me:" list is one person's own: never anyone else's, administrators included.
	if strings.HasPrefix(t.SessionID, "me:") {
		return caller != nil && t.SessionID == "me:"+userID(caller)
	}
	if strings.HasPrefix(t.SessionID, "inbox:") {
		return true
	}
	ok, err := s.Store.CanSeeSession(ctx, caller, "local", t.SessionID)
	return err == nil && ok
}

// visibleManualTasks is every manual task you can see, as the Tasks page lists them.
func (s *Server) visibleManualTasks(ctx context.Context, caller *store.User) ([]*store.Task, error) {
	all, err := s.Store.Tasks(ctx, nil)
	if err != nil {
		return nil, err
	}
	var out []*store.Task
	for _, t := range all {
		if t.Source == store.TaskSourceManual && s.canSeeTask(ctx, caller, t) {
			out = append(out, t)
		}
	}
	return out, nil
}
