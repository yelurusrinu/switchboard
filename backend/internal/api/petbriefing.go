package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * The pet's morning briefing: at 09:00 (a time you can change, or switch off) it
 * greets you and says what the day holds, in its own voice.
 *
 * What it says is made in two steps so it can never be wrong about the facts:
 *
 *   1. The facts are collected by the server from the same routes the app's own
 *      screens use: today's meetings (read only), your open tasks, what is urgent
 *      or new in the Inbox since last evening, and conversations you are waiting on
 *      others for. Accounts with AI turned off are left out here, as everywhere.
 *   2. The pet writes the briefing from those facts only, in the voice its notes
 *      describe. If the model cannot be reached, a plain briefing is made from the
 *      same facts instead, so the morning is never empty.
 *
 * Once a day, however the app was running: a day with a row is done. If the Mac was
 * asleep at 09:00, the briefing is made when it wakes, up to the end of the morning
 * (the cut-off below); after that the day is skipped rather than greeting you "good
 * morning" at 4 pm. It reads, it never acts: no message is sent and nothing is drafted
 * by the briefing itself.
 */

const (
	briefOnKey   = "pet.briefing.on"   // "false" switches it off; anything else (or unset) is on
	briefTimeKey = "pet.briefing.time" // "HH:MM", default 09:00

	// briefCutoff is how late into the day a missed briefing is still made.
	briefCutoff = 4 * time.Hour
)

// briefDue says whether the morning briefing should be made now. `now` is local
// time, `at` the minutes after midnight it is due, and `have` whether today already
// has one. Pure, so the rules are testable: due once the time has come, never twice,
// and not at all once the cut-off after the time has passed.
func briefDue(now time.Time, atMin int, have bool) bool {
	if have || atMin < 0 || atMin >= 24*60 {
		return false
	}
	mins := now.Hour()*60 + now.Minute()
	return mins >= atMin && mins < atMin+int(briefCutoff/time.Minute)
}

// parseBriefTime reads "HH:MM" into minutes after midnight, -1 when it is not one.
func parseBriefTime(s string) int {
	var h, m int
	if _, err := fmt.Sscanf(strings.TrimSpace(s), "%d:%d", &h, &m); err != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return -1
	}
	return h*60 + m
}

type briefSettings struct {
	On   bool   `json:"on"`
	Time string `json:"time"`
}

func (s *Server) briefSettings(ctx context.Context) briefSettings {
	out := briefSettings{On: true, Time: "09:00"}
	if v, ok, _ := s.Store.Preference(ctx, briefOnKey); ok && strings.Trim(v, `"`) == "false" {
		out.On = false
	}
	if v, ok, _ := s.Store.Preference(ctx, briefTimeKey); ok {
		if t := strings.Trim(v, `"`); parseBriefTime(t) >= 0 {
			out.Time = t
		}
	}
	return out
}

// briefFacts is what the briefing is made from. Nothing here is the model's.
type briefFacts struct {
	Day      string      `json:"day"`
	Weekday  string      `json:"weekday"`
	Meetings []briefLine `json:"meetings"`
	Tasks    []briefLine `json:"tasks"`
	Urgent   []briefLine `json:"urgent"`
	// The true totals. The lists are only the first few, so the pet says "80 urgent, the first
	// are ..." and never mistakes the length of a list for the count.
	UrgentCount  int         `json:"urgentCount"`
	Overnight    int         `json:"overnightCount"`
	Waiting      []briefLine `json:"waitingOnOthers"`
	WaitingCount int         `json:"waitingOnOthersCount"`
	// Unread: calendar or inbox sources that could not be read, said honestly.
	Gaps []string `json:"gaps,omitempty"`
}

type briefLine struct {
	ID    string `json:"id,omitempty"`
	When  string `json:"when,omitempty"`
	Title string `json:"title"`
	From  string `json:"from,omitempty"`
}

// gatherBriefFacts collects the day's facts through the app's own routes, as the person.
func (s *Server) gatherBriefFacts(ctx context.Context, now time.Time) briefFacts {
	f := briefFacts{Day: now.Format("2006-01-02"), Weekday: now.Format("Monday")}
	loc := now.Location()

	var plan struct {
		Meetings []struct{ Title, Start, End string } `json:"meetings"`
		Tasks    []struct {
			Title    string `json:"title"`
			Priority int    `json:"priority"`
		} `json:"tasks"`
		Calendar struct {
			Error string `json:"error"`
		} `json:"calendar"`
	}
	if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/dayplan?day="+f.Day, nil, &plan); err != nil {
		f.Gaps = append(f.Gaps, "today's plan could not be read")
	} else {
		for _, m := range plan.Meetings {
			f.Meetings = append(f.Meetings, briefLine{When: m.Start, Title: clip(m.Title, 100)})
		}
		sort.SliceStable(plan.Tasks, func(i, j int) bool {
			a, b := plan.Tasks[i].Priority, plan.Tasks[j].Priority
			if a == 0 {
				a = 9
			}
			if b == 0 {
				b = 9
			}
			return a < b
		})
		for i, t := range plan.Tasks {
			if i >= 6 {
				break
			}
			f.Tasks = append(f.Tasks, briefLine{Title: clip(t.Title, 100)})
		}
		if plan.Calendar.Error != "" {
			f.Gaps = append(f.Gaps, "the calendar could not be read")
		}
	}

	var inb struct {
		Items []struct {
			ID, Source, Title, Sender, Status, Priority string
			SourceTime                                  string  `json:"sourceTime"`
			AwaitingSince                               *string `json:"awaitingSince"`
			Triage                                      *struct {
				Urgency string `json:"urgency"`
				Stale   bool   `json:"stale"`
			} `json:"triage"`
		} `json:"items"`
	}
	if err := s.routeJSON(ctx, http.MethodGet, "/api/v1/inbox", nil, &inb); err != nil {
		f.Gaps = append(f.Gaps, "the Inbox could not be read")
		return f
	}
	noAI := map[string]bool{}
	if conns, err := s.Store.InboxIntegrations(ctx); err == nil {
		for _, c := range conns {
			noAI[c.Source] = c.Settings.NoAI
		}
	}
	since := time.Date(now.Year(), now.Month(), now.Day()-1, 18, 0, 0, 0, loc)
	for _, it := range inb.Items {
		if noAI[connOfID(it.ID)] {
			continue
		}
		t, _ := time.Parse(time.RFC3339Nano, it.SourceTime)
		if it.Status == "pending" && t.After(since) {
			f.Overnight++
		}
		aiRead := it.Triage != nil && !it.Triage.Stale
		if it.Status == "pending" && ((aiRead && it.Triage.Urgency == "high") || (!aiRead && it.Priority == "high" && it.Source != "gmail")) {
			f.UrgentCount++
			if len(f.Urgent) < 5 {
				f.Urgent = append(f.Urgent, briefLine{ID: it.ID, Title: clip(it.Title, 100), From: clip(it.Sender, 40)})
			}
		}
		if it.Status == "done" && it.AwaitingSince != nil && *it.AwaitingSince != "" {
			if at, err := time.Parse(time.RFC3339Nano, *it.AwaitingSince); err == nil && now.Sub(at) > 48*time.Hour {
				f.WaitingCount++
				if len(f.Waiting) < 4 {
					f.Waiting = append(f.Waiting, briefLine{ID: it.ID, Title: clip(it.Title, 100), From: clip(it.Sender, 40)})
				}
			}
		}
	}
	return f
}

// plainBriefing is the briefing made straight from the facts, with no model. Used when
// the model cannot be reached, so the morning is never empty, and as a floor the written
// one is checked against.
func plainBriefing(name string, f briefFacts) string {
	var b strings.Builder
	greet := "Good morning"
	if name = strings.TrimSpace(name); name != "" {
		greet += ", " + strings.Fields(name)[0]
	}
	fmt.Fprintf(&b, "%s. Here is %s.\n", greet, f.Weekday)
	switch n := len(f.Meetings); {
	case n == 0:
		b.WriteString("\nNo meetings today.\n")
	default:
		fmt.Fprintf(&b, "\n**Meetings (%d)**\n", n)
		for _, m := range f.Meetings {
			fmt.Fprintf(&b, "- %s %s\n", m.When, m.Title)
		}
	}
	if len(f.Urgent) > 0 {
		fmt.Fprintf(&b, "\n**Urgent in your Inbox (%d)**\n", f.UrgentCount)
		for _, u := range f.Urgent {
			fmt.Fprintf(&b, "- %s: %s\n", orText(u.From, "Someone"), u.Title)
		}
		if f.UrgentCount > len(f.Urgent) {
			fmt.Fprintf(&b, "- and %d more\n", f.UrgentCount-len(f.Urgent))
		}
	}
	if f.Overnight > 0 {
		fmt.Fprintf(&b, "\n%d new in your Inbox since last evening.\n", f.Overnight)
	}
	if len(f.Tasks) > 0 {
		b.WriteString("\n**Your tasks**\n")
		for _, t := range f.Tasks {
			fmt.Fprintf(&b, "- %s\n", t.Title)
		}
	}
	if len(f.Waiting) > 0 {
		fmt.Fprintf(&b, "\n**Waiting on others for 2+ days (%d)**\n", f.WaitingCount)
		for _, w := range f.Waiting {
			fmt.Fprintf(&b, "- %s: %s\n", orText(w.From, "Someone"), w.Title)
		}
		if f.WaitingCount > len(f.Waiting) {
			fmt.Fprintf(&b, "- and %d more\n", f.WaitingCount-len(f.Waiting))
		}
	}
	for _, g := range f.Gaps {
		fmt.Fprintf(&b, "\n(Note: %s.)\n", g)
	}
	return strings.TrimSpace(b.String())
}

const briefTask = `Write the user's morning briefing from the FACTS below, in your own voice as their pet: a short, warm greeting by first name, then what matters today. Rules:
- Use ONLY the facts given. Never invent a meeting, a person, a deadline or a number. If something is not in the facts, do not say it.
- The lists are only the first few of each. Say the real total from the fields ending in Count (for example "80 urgent, starting with ..."), never the length of a list as if it were the total.
- Lead with what is urgent or time-bound (the next meetings, urgent mail), then the rest. Keep it to what fits in about 8 short lines. Plain text with "- " bullets, no headings, no emoji unless your notes say they like them.
- If a part of the facts says something could not be read, say so in one short line instead of guessing.
- It only informs. Do not offer to send, reply or do anything on your own here.
Return ONLY the briefing.`

// makeBriefing writes the briefing for the facts: the model in the pet's voice, with the
// plain version as the fallback when the model fails or says nothing.
func (s *Server) makeBriefing(ctx context.Context, name, notes string, f briefFacts) string {
	raw, _ := json.MarshalIndent(f, "", "  ")
	prompt := "You are the user's pet inside Dispatch.\n\n" + briefTask + "\n\nThe user is " + name + "." + notes +
		"\n\n--- FACTS (JSON) ---\n" + string(raw) + "\n--- END ---\n\nWrite it now:"
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	run, err := runAssistant(cctx, "", prompt)
	text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(run.Text), "```"), "```"))
	if err != nil || text == "" {
		return plainBriefing(name, f)
	}
	return text
}

var briefMu sync.Mutex

// RunPetBriefing makes today's briefing if it is due, for the local person (the Mac app).
// `force` is "brief me now": it ignores the time and the day's earlier briefing.
func (s *Server) RunPetBriefing(ctx context.Context, now time.Time, force bool) (*store.PetBriefing, error) {
	briefMu.Lock()
	defer briefMu.Unlock()
	owner := "local-trust"
	day := now.Format("2006-01-02")
	ctx = context.WithValue(ctx, ctxUser, localUser())
	cfg := s.briefSettings(ctx)
	if !force {
		have, err := s.Store.PetBriefingFor(ctx, owner, day)
		if err != nil {
			return nil, err
		}
		if !cfg.On || !briefDue(now, parseBriefTime(cfg.Time), have != nil) {
			return nil, nil
		}
		ok, err := s.Store.StartPetBriefing(ctx, owner, day, "morning")
		if err != nil || !ok {
			return nil, err
		}
	} else if _, err := s.Store.StartPetBriefing(ctx, owner, day, "asked"); err != nil {
		// "Brief me now": if today already has one it stays exactly as it is until the new
		// text is ready (FinishPetBriefing replaces it), and a failed write never frees a day
		// that has text (AbandonPetBriefing only removes an empty claim).
		return nil, err
	}
	facts := s.gatherBriefFacts(ctx, now)
	name := localUser().Name
	notes := ""
	if mems, err := s.Store.PetMemories(ctx, owner); err == nil {
		notes, _ = petNotesBlock(mems)
	}
	text := s.makeBriefing(ctx, name, notes, facts)
	rawFacts, _ := json.Marshal(facts)
	if err := s.Store.FinishPetBriefing(ctx, owner, day, text, string(rawFacts)); err != nil {
		// AbandonPetBriefing frees only a day that has no text, so an earlier briefing survives.
		s.Store.AbandonPetBriefing(ctx, owner, day)
		return nil, err
	}
	if force {
		_ = s.Store.ReopenPetBriefing(ctx, owner, day)
	}
	return s.Store.PetBriefingFor(ctx, owner, day)
}

// StartPetBriefings checks every minute whether the morning briefing is due (desktop only).
func (s *Server) StartPetBriefings(ctx context.Context) {
	if !s.personalFeatures() {
		return
	}
	go func() {
		// A short wait first: the Inbox and calendar take a moment to be readable at start.
		select {
		case <-ctx.Done():
			return
		case <-time.After(45 * time.Second):
		}
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			if _, err := s.RunPetBriefing(ctx, time.Now(), false); err != nil {
				s.Log.Warn("morning briefing failed", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// ---------------------------------------------------------------- HTTP

// GET /api/v1/pet/briefing: today's briefing (or null), whether there is one you have not
// seen, and the settings. The pet asks this when it appears, and shows it once.
func (s *Server) handlePetBriefing(w http.ResponseWriter, r *http.Request) {
	owner := petOwner(userFrom(r.Context()))
	day := time.Now().Format("2006-01-02")
	cur, err := s.Store.PetBriefingFor(r.Context(), owner, day)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the briefing.", err)
		return
	}
	if cur != nil && cur.Text == "" {
		cur = nil // still being written
	}
	unseen, _ := s.Store.LatestUnseenPetBriefing(r.Context(), owner)
	s.writeJSON(w, http.StatusOK, map[string]any{"today": cur, "unseen": unseen, "settings": s.briefSettings(r.Context())})
}

// POST /api/v1/pet/briefing {} : brief me now.
func (s *Server) handlePetBriefingNow(w http.ResponseWriter, r *http.Request) {
	if !s.personalFeatures() {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "The morning briefing is for the desktop app.", nil)
		return
	}
	b, err := s.RunPetBriefing(r.Context(), time.Now(), true)
	if err != nil || b == nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not make the briefing.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, b)
}

// POST /api/v1/pet/briefing/seen {day}: the person has seen it.
func (s *Server) handlePetBriefingSeen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Day string `json:"day"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if len(body.Day) != 10 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "day is YYYY-MM-DD.", nil)
		return
	}
	_ = s.Store.MarkPetBriefingSeen(r.Context(), petOwner(userFrom(r.Context())), body.Day)
	s.writeJSON(w, http.StatusOK, map[string]bool{"seen": true})
}

// PUT /api/v1/pet/briefing/settings {on, time}
func (s *Server) handlePetBriefingSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On   *bool   `json:"on"`
		Time *string `json:"time"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if body.Time != nil && parseBriefTime(*body.Time) < 0 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "The time is HH:MM, for example 09:00.", nil)
		return
	}
	if body.On != nil {
		v := `"true"`
		if !*body.On {
			v = `"false"`
		}
		_ = s.Store.SetPreference(r.Context(), briefOnKey, v)
	}
	if body.Time != nil {
		raw, _ := json.Marshal(strings.TrimSpace(*body.Time))
		_ = s.Store.SetPreference(r.Context(), briefTimeKey, string(raw))
	}
	s.writeJSON(w, http.StatusOK, s.briefSettings(r.Context()))
}
