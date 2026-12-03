package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Meetings (docs/MEETINGS_PLAN.md, M1): start a note or meeting, stream
 * finished transcript lines in, type notes beside it, stop, and have it
 * written up (notes, summary, decisions, open questions, action items).
 * Action items become tasks on request.
 *
 * Transcription happens where the audio is (the browser's or Apple's
 * on-device speech): only text reaches this server, and only text is kept.
 */

// staleRecording: a live recording that has sent nothing for this long was
// left behind. The recorder sends at least every 15 s while it runs (paused
// included), so two minutes is well clear of a slow network.
var staleRecording = 2 * time.Minute

var meetingTemplates = map[string]string{
	"general":    "Key points, decisions, open questions and next steps.",
	"one-on-one": "A 1:1: what each person raised, feedback given, blockers, personal commitments.",
	"client":     "A client call: their needs and concerns, what was promised to them, deliverables and dates, risks to the relationship.",
	"standup":    "A standup: per person, what was done, what is next, blockers. Keep it short.",
	"interview":  "An interview: the candidate's answers by topic, strengths, concerns, a hire / no-hire leaning with reasons.",
	"sales":      "A sales call: the prospect's pains, budget, decision makers, timeline, objections and how they were answered, next step.",
	"note":       "A voice note to self: tidy the thought into clear points and anything to do.",
	// A recording started with no questions asked: the write-up works out
	// what it was (a call, a 1:1, a note to self) and writes it up that way.
	"auto": "Work out what this recording is from what is said: a voice note to self (one speaker, no one addressed), a 1:1, a client or sales call, a standup, an interview, or a general meeting, and write it up in the way that suits it.",
}

func meetingAIAllowed(s *Server, ctx context.Context) bool {
	return !s.Store.InboxSettingsFor(ctx, "meetings").NoAI
}

// GET /api/v1/meetings
func (s *Server) handleMeetings(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.Meetings(r.Context(), 200)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read meetings.", err)
		return
	}
	// The list is light: no transcripts.
	for _, m := range list {
		m.Transcript = nil
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": list, "templates": meetingTemplateList()})
}

func meetingTemplateList() []map[string]string {
	order := []string{"general", "one-on-one", "client", "standup", "interview", "sales", "note"}
	labels := map[string]string{"general": "General", "one-on-one": "1:1", "client": "Client call", "standup": "Standup", "interview": "Interview", "sales": "Sales call", "note": "Note to self"}
	out := make([]map[string]string, 0, len(order))
	for _, k := range order {
		out = append(out, map[string]string{"id": k, "label": labels[k], "hint": meetingTemplates[k]})
	}
	return out
}

// GET /api/v1/meetings/{id}
func (s *Server) handleMeeting(w http.ResponseWriter, r *http.Request) {
	m, err := s.Store.Meeting(r.Context(), r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such meeting.", nil)
		return
	}
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the meeting.", err)
		return
	}
	_, writing := s.meetingWriting.Load(m.ID)
	s.writeJSON(w, http.StatusOK, struct {
		*store.Meeting
		Writing bool `json:"writing,omitempty"`
	}{m, writing})
}

// POST /api/v1/meetings {title, kind, template, attendees, device}
func (s *Server) handleMeetingStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title     string   `json:"title"`
		Kind      string   `json:"kind"`
		Template  string   `json:"template"`
		Attendees []string `json:"attendees"`
		Device    string   `json:"device"`
	}
	if r.ContentLength > 0 && !s.decode(w, r, &body) {
		return
	}
	if len(body.Title) > 200 || len(body.Attendees) > 50 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Title or attendee list too long.", nil)
		return
	}
	if body.Template != "" && meetingTemplates[body.Template] == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Unknown template.", nil)
		return
	}
	if body.Kind == "note" && body.Template == "" {
		body.Template = "note"
	}
	// One at a time. A recording that has not sent anything for two minutes
	// was left behind (the window closed, the Mac slept, a crash): it is ended
	// so it does not block the next one forever.
	if live, err := s.Store.Meetings(r.Context(), 20); err == nil {
		for _, m := range live {
			if m.State != store.MeetingLive {
				continue
			}
			if at, perr := time.Parse(time.RFC3339Nano, m.UpdatedAt); perr == nil && time.Since(at) > staleRecording {
				ended := store.MeetingEnded
				_, _ = s.Store.PatchMeeting(r.Context(), m.ID, store.MeetingPatch{State: &ended})
				s.Log.Info("meetings: ended a recording left running", "meeting", m.ID, "idle", time.Since(at).Round(time.Second).String())
				continue
			}
			s.fail(w, r, http.StatusConflict, sessions.CodeSessionBusy, "Already recording “"+m.Title+"”. Stop it first.", nil)
			return
		}
	}
	m, err := s.Store.StartMeeting(r.Context(), body.Title, body.Kind, body.Template, clipString(body.Device, 20), body.Attendees)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not start.", err)
		return
	}
	s.writeJSON(w, http.StatusCreated, m)
}

// POST /api/v1/meetings/{id}/lines {lines: [{who, text, at, flag}], seconds}
func (s *Server) handleMeetingLines(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Lines   []store.MeetingLine `json:"lines"`
		Seconds float64             `json:"seconds"`
	}
	if !s.decodeLimited(w, r, &body, 1<<20) {
		return
	}
	if len(body.Lines) > 500 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Send at most 500 lines at once.", nil)
		return
	}
	for i := range body.Lines {
		body.Lines[i].Text = clipString(body.Lines[i].Text, 4000)
		body.Lines[i].Who = clipString(body.Lines[i].Who, 80)
		if f := body.Lines[i].Flag; f != "" && f != "action" && f != "decision" {
			body.Lines[i].Flag = ""
		}
	}
	m, err := s.Store.AppendMeeting(r.Context(), r.PathValue("id"), body.Lines, body.Seconds)
	if s.meetingErr(w, r, err) {
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"lines": len(m.Transcript), "state": m.State})
}

// PATCH /api/v1/meetings/{id} {title, notes, template, attendees, state}
func (s *Server) handleMeetingPatch(w http.ResponseWriter, r *http.Request) {
	var p store.MeetingPatch
	if !s.decodeLimited(w, r, &p, 1<<20) {
		return
	}
	if p.Notes != nil && len(*p.Notes) > 100_000 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Notes are too long.", nil)
		return
	}
	if p.Template != nil && *p.Template != "" && meetingTemplates[*p.Template] == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Unknown template.", nil)
		return
	}
	m, err := s.Store.PatchMeeting(r.Context(), r.PathValue("id"), p)
	if s.meetingErr(w, r, err) {
		return
	}
	s.writeJSON(w, http.StatusOK, m)
}

// DELETE /api/v1/meetings/{id}
func (s *Server) handleMeetingDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteMeeting(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not delete.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) meetingErr(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, sql.ErrNoRows):
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such meeting.", nil)
	case errors.Is(err, store.ErrMeetingEnded):
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "This meeting has ended.", nil)
	default:
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
	}
	return true
}

// meetingPrompt asks for the write-up as JSON.
func meetingPrompt(m *store.Meeting, me string) string {
	var tr strings.Builder
	for _, l := range m.Transcript {
		at := time.Duration(l.At * float64(time.Second)).Truncate(time.Second)
		flag := ""
		if l.Flag != "" {
			flag = " [marked " + l.Flag + "]"
		}
		fmt.Fprintf(&tr, "[%s] %s: %s%s\n", at, l.Who, l.Text, flag)
	}
	transcript := tr.String()
	if len(transcript) > 60_000 {
		// Keep the start and the end: how it opened and what was agreed.
		transcript = transcript[:20_000] + "\n[… middle left out …]\n" + transcript[len(transcript)-40_000:]
	}
	who := "the user"
	if me != "" {
		who = me
	}
	return "You write up a meeting for " + who + ". \"Me\" in the transcript is " + who + ".\n" +
		"Meeting type: " + meetingTemplates[m.Template] + "\n" +
		"Title: " + m.Title + "\nAttendees: " + strings.Join(m.Attendees, ", ") + "\n\n" +
		"Their own notes (keep every point they wrote; expand each with what the transcript says):\n" + orDash(m.Notes) + "\n\n" +
		"Transcript (speech recognition, may have errors):\n" + orDash(transcript) + "\n\n" +
		speakersHint(m) +
		"Answer with JSON only, no prose around it:\n" +
		`{"kind": "meeting or note (a note is one person thinking aloud)", "speakers": {"Them 1": "Priya"}, "title": "a short specific title (keep theirs if it is specific)", "notes": "Markdown notes under short headings, built from their notes and the transcript", "summary": "2-3 sentences", "decisions": ["..."], "questions": ["open questions"], "actions": [{"text": "verb-first action", "owner": "name or Me", "due": "YYYY-MM-DD or empty", "mine": true}]}` + "\n" +
		"Only what was actually said. Empty lists when there is nothing. mine=true when " + who + " (Me) owns it."
}

// speakersHint: the transcript has two tracks (Me: this Mac's mic, Them: the
// call's audio); several people on one track are told apart from what they
// say. Names come from the conversation or the calendar's attendees.
func speakersHint(m *store.Meeting) string {
	labels := map[string]bool{}
	for _, l := range m.Transcript {
		labels[l.Who] = true
	}
	names := make([]string, 0, len(labels))
	for k := range labels {
		names = append(names, k)
	}
	sort.Strings(names)
	return "Speakers in the transcript: " + strings.Join(names, ", ") + ". \"Me\" is the user (their microphone). " +
		"\"Speaker n\" are other people in the room, \"Them\" / \"Them n\" people on the call, told apart by voice (n is one voice). " +
		"In \"speakers\", map each label to a real name only when the conversation or the attendees make it clear (someone says their name, is addressed by it, or introduces themselves); leave it out otherwise. Write the notes with those names.\n"
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(none)"
	}
	return s
}

var jsonBlock = regexp.MustCompile(`(?s)\{.*\}`)

// parseMeetingResult reads the model's JSON, forgiving fences and chatter.
func parseMeetingResult(text string) (store.MeetingResult, string, error) {
	r, title, _, _, err := parseMeetingResultFull(text)
	return r, title, err
}

// parseMeetingResultFull also returns what the recording turned out to be
// (meeting or note) and names for the speakers ("Them" → "Priya").
func parseMeetingResultFull(text string) (store.MeetingResult, string, string, map[string]string, error) {
	var out struct {
		store.MeetingResult
		Title    string            `json:"title"`
		Kind     string            `json:"kind"`
		Speakers map[string]string `json:"speakers"`
	}
	raw := jsonBlock.FindString(text)
	if raw == "" {
		return store.MeetingResult{}, "", "", nil, errors.New("the write-up came back empty")
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return store.MeetingResult{}, "", "", nil, fmt.Errorf("the write-up was not readable: %w", err)
	}
	r := out.MeetingResult
	if r.Decisions == nil {
		r.Decisions = []string{}
	}
	if r.Questions == nil {
		r.Questions = []string{}
	}
	kept := r.Actions[:0]
	for _, a := range r.Actions {
		a.Text = strings.TrimSpace(a.Text)
		if a.Text == "" {
			continue
		}
		if strings.EqualFold(a.Owner, "me") {
			a.Mine = true
		}
		if _, err := time.Parse("2006-01-02", a.Due); err != nil {
			a.Due = ""
		}
		kept = append(kept, a)
	}
	r.Actions = kept
	if r.Actions == nil {
		r.Actions = []store.MeetingAction{}
	}
	kind := strings.ToLower(strings.TrimSpace(out.Kind))
	if kind != "meeting" && kind != "note" {
		kind = ""
	}
	return r, strings.TrimSpace(out.Title), kind, out.Speakers, nil
}

// POST /api/v1/meetings/{id}/summarise: end it (if live) and write it up.
func (s *Server) handleMeetingSummarise(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	m, err := s.Store.Meeting(ctx, r.PathValue("id"))
	if s.meetingErr(w, r, err) {
		return
	}
	if !meetingAIAllowed(s, ctx) {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "AI is turned off for meetings (Preferences → Privacy).", nil)
		return
	}
	if len(m.Transcript) == 0 && strings.TrimSpace(m.Notes) == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Nothing to write up yet: no transcript or notes.", nil)
		return
	}
	if m.State != store.MeetingEnded {
		ended := store.MeetingEnded
		if m, err = s.Store.PatchMeeting(ctx, m.ID, store.MeetingPatch{State: &ended}); s.meetingErr(w, r, err) {
			return
		}
	}
	me := ""
	if u := userFrom(ctx); u != nil {
		me = u.Name
	}
	// The write-up outlives the request: leaving the page, closing the
	// window or a phone locking must not kill it halfway (it did: "signal:
	// killed", and the note stayed unwritten). The request waits for it
	// when it can; a caller that has gone finds the result on the meeting.
	if _, busy := s.meetingWriting.Load(m.ID); busy {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "It is being written up now.", nil)
		return
	}
	done := make(chan error, 1)
	go func() { done <- s.writeUpMeeting(m, me) }()
	select {
	case err := <-done:
		if err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not write it up: "+err.Error(), err)
			return
		}
	case <-ctx.Done():
		return
	}
	out, err := s.Store.Meeting(context.Background(), m.ID)
	if s.meetingErr(w, r, err) {
		return
	}
	s.writeJSON(w, http.StatusOK, out)
}

// writeUpMeeting runs the AI write-up and keeps it on the meeting.
func (s *Server) writeUpMeeting(m *store.Meeting, me string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s.meetingWriting.Store(m.ID, true)
	defer s.meetingWriting.Delete(m.ID)
	run, err := runAssistant(ctx, "", meetingPrompt(m, me))
	if err != nil {
		return err
	}
	res, title, kind, speakers, err := parseMeetingResultFull(run.Text)
	if err != nil {
		return err
	}
	// A recording started without questions becomes what it turned out to
	// be, and the call's side gets a name when the conversation gave one.
	if m.Template == "auto" && kind != "" {
		if _, err := s.Store.PatchMeeting(ctx, m.ID, store.MeetingPatch{Kind: &kind}); err != nil {
			s.Log.Warn("meeting: could not set kind", "error", err)
		}
	}
	if len(speakers) > 0 {
		if _, err := s.Store.PatchMeeting(ctx, m.ID, store.MeetingPatch{Speakers: speakers}); err != nil {
			s.Log.Warn("meeting: could not name speakers", "error", err)
		}
	}
	// Keep tasks already made from an earlier write-up.
	if m.Result != nil {
		made := map[string]string{}
		for _, a := range m.Result.Actions {
			if a.TaskID != "" {
				made[strings.ToLower(a.Text)] = a.TaskID
			}
		}
		for i := range res.Actions {
			res.Actions[i].TaskID = made[strings.ToLower(res.Actions[i].Text)]
		}
	}
	res.Model, res.MadeAt = run.Model, time.Now().UTC().Format(time.RFC3339)
	if title != "" && (strings.HasPrefix(m.Title, "Meeting · ") || strings.HasPrefix(m.Title, "Voice note · ") || strings.HasPrefix(m.Title, "Recording · ")) {
		if _, err := s.Store.PatchMeeting(ctx, m.ID, store.MeetingPatch{Title: &title}); err != nil {
			s.Log.Warn("meeting: could not rename", "error", err)
		}
	}
	_, err = s.Store.SetMeetingResult(ctx, m.ID, res)
	return err
}

// POST /api/v1/meetings/{id}/tasks {indexes: [0,2]} (all of them when empty):
// action items become tasks in your own list, linked back to the meeting.
func (s *Server) handleMeetingTasks(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Indexes []int `json:"indexes"`
	}
	if r.ContentLength > 0 && !s.decode(w, r, &body) {
		return
	}
	m, err := s.Store.Meeting(ctx, r.PathValue("id"))
	if s.meetingErr(w, r, err) {
		return
	}
	if m.Result == nil || len(m.Result.Actions) == 0 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "No action items yet: write the meeting up first.", nil)
		return
	}
	caller := userFrom(ctx)
	if caller == nil {
		s.fail(w, r, http.StatusUnauthorized, sessions.CodeInvalidInput, "Sign in first.", nil)
		return
	}
	want := map[int]bool{}
	for _, i := range body.Indexes {
		want[i] = true
	}
	made := 0
	for i := range m.Result.Actions {
		a := &m.Result.Actions[i]
		if (len(want) > 0 && !want[i]) || a.TaskID != "" {
			continue
		}
		title := a.Text
		if !a.Mine && a.Owner != "" {
			title = a.Owner + ": " + a.Text
		}
		detail := "<p>From the meeting <b>" + htmlEscape(m.Title) + "</b>.</p>"
		if a.Due != "" {
			detail += "<p>Due " + htmlEscape(a.Due) + "</p>"
		}
		t, err := s.Store.AddTask(ctx, "me:"+userID(caller), "Meetings", clipString(title, 300), detail, userID(caller))
		if err != nil {
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not make the task.", err)
			return
		}
		a.TaskID = t.ID
		made++
	}
	out, err := s.Store.SetMeetingResult(ctx, m.ID, *m.Result)
	if s.meetingErr(w, r, err) {
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"made": made, "meeting": out})
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

func clipString(s string, n int) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) > n {
		return string([]rune(s)[:n])
	}
	return s
}

// A source an answer was built from.
type copilotSource struct {
	Kind  string `json:"kind"` // "doc", "meeting", "message"
	Title string `json:"title"`
	ID    string `json:"id,omitempty"`
	Text  string `json:"text"`
}

// rankText scores free text against a question (shared tokens, weighted by
// how rare each is in the set), for meetings and messages.
func rankText(q string, texts []string, limit int) []int {
	qt := tokens(q)
	if len(qt) == 0 {
		return nil
	}
	df := map[string]int{}
	sets := make([]map[string]int, len(texts))
	for i, t := range texts {
		m := map[string]int{}
		for _, w := range tokens(t) {
			m[w]++
		}
		sets[i] = m
		for w := range m {
			df[w]++
		}
	}
	type sc struct {
		i int
		s float64
	}
	var hits []sc
	n := float64(len(texts))
	for i, m := range sets {
		s, matched := 0.0, 0
		for _, w := range qt {
			if f := m[w]; f > 0 {
				matched++
				s += (1 + math.Log(float64(f))) * math.Log(1+n/float64(df[w]))
			}
		}
		// At least two words of the question, or one rare one.
		if matched >= 2 || (matched == 1 && len(qt) == 1) {
			hits = append(hits, sc{i, s})
		}
	}
	sort.Slice(hits, func(a, b int) bool { return hits[a].s > hits[b].s })
	var out []int
	for _, h := range hits {
		if len(out) == limit {
			break
		}
		out = append(out, h.i)
	}
	return out
}

// copilotContext finds what Dispatch knows about a question: your documents
// first, then past meetings, then mail and chats.
func (s *Server) copilotContext(ctx context.Context, q, exceptMeeting string) []copilotSource {
	var out []copilotSource
	for _, p := range knowledge.Search(q, 4) {
		out = append(out, copilotSource{Kind: "doc", Title: p.Title, Text: clipString(p.Text, 1600)})
	}
	if ms, err := s.Store.Meetings(ctx, 200); err == nil {
		var texts []string
		var keep []*store.Meeting
		for _, m := range ms {
			if m.ID == exceptMeeting || m.Result == nil {
				continue
			}
			full, err := s.Store.Meeting(ctx, m.ID)
			if err != nil {
				continue
			}
			t := full.Title + "\n" + full.Result.Summary + "\n" + full.Result.Notes
			for _, d := range full.Result.Decisions {
				t += "\n" + d
			}
			texts = append(texts, t)
			keep = append(keep, full)
		}
		for _, i := range rankText(q, texts, 2) {
			out = append(out, copilotSource{Kind: "meeting", Title: keep[i].Title, ID: keep[i].ID, Text: clipString(texts[i], 1200)})
		}
	}
	if items, err := s.Store.AllInboxItems(ctx); err == nil && !s.inboxHiddenFor(ctx) {
		var texts []string
		var keep []*store.InboxItem
		for _, it := range items {
			if it.Source == "meetings" || !s.aiAllowed(ctx, it) {
				continue
			}
			texts = append(texts, it.Title+"\n"+it.FullContent)
			keep = append(keep, it)
		}
		for _, i := range rankText(q, texts, 2) {
			out = append(out, copilotSource{Kind: "message", Title: keep[i].Title, ID: keep[i].ID, Text: clipString(texts[i], 1200)})
		}
	}
	return out
}

// POST /api/v1/meetings/{id}/suggest {question?}: the live copilot. Takes the
// question (or the latest one heard from them), looks in your documents,
// meetings and messages, and answers in a sentence or two, with where it
// came from. Nothing is said or sent: the answer is for you to use.
func (s *Server) handleMeetingSuggest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Question string `json:"question"`
	}
	if r.ContentLength > 0 && !s.decode(w, r, &body) {
		return
	}
	m, err := s.Store.Meeting(ctx, r.PathValue("id"))
	if s.meetingErr(w, r, err) {
		return
	}
	if !meetingAIAllowed(s, ctx) {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "AI is turned off for meetings (Preferences → Privacy).", nil)
		return
	}
	q := strings.TrimSpace(body.Question)
	if q == "" {
		for i := len(m.Transcript) - 1; i >= 0 && i >= len(m.Transcript)-8; i-- {
			if l := m.Transcript[i]; LooksLikeQuestion(l.Text) {
				q = l.Text
				break
			}
		}
	}
	if q == "" {
		s.writeJSON(w, http.StatusOK, map[string]any{"question": "", "answer": "", "sources": []any{}})
		return
	}
	q = clipString(q, 500)
	sources := s.copilotContext(ctx, q, m.ID)
	if len(sources) == 0 {
		s.writeJSON(w, http.StatusOK, map[string]any{"question": q, "answer": "", "found": false, "sources": []any{}})
		return
	}
	var recent strings.Builder
	for i := max(0, len(m.Transcript)-10); i < len(m.Transcript); i++ {
		recent.WriteString(m.Transcript[i].Who + ": " + m.Transcript[i].Text + "\n")
	}
	var ctxText strings.Builder
	for i, src := range sources {
		fmt.Fprintf(&ctxText, "[%d] %s (%s)\n%s\n\n", i+1, src.Title, src.Kind, src.Text)
	}
	prompt := "You help the user answer a question just asked in a live meeting. Use ONLY the sources below (their own documents, meetings and messages).\n" +
		"Meeting so far (latest last):\n" + recent.String() + "\nQuestion: " + q + "\n\nSources:\n" + ctxText.String() +
		"Answer with JSON only: {\"answer\": \"what the user can say, 1-2 short sentences, specific (numbers, names, dates)\", \"sources\": [numbers of the sources used], \"confident\": true}\n" +
		"If the sources do not answer it, answer \"\" and confident false. Never invent a figure."
	actx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	run, err := runAssistant(actx, "", prompt)
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not suggest an answer: "+err.Error(), err)
		return
	}
	var got struct {
		Answer    string `json:"answer"`
		Sources   []int  `json:"sources"`
		Confident bool   `json:"confident"`
	}
	if raw := jsonBlock.FindString(run.Text); raw != "" {
		_ = json.Unmarshal([]byte(raw), &got)
	}
	used := []copilotSource{}
	for _, n := range got.Sources {
		if n >= 1 && n <= len(sources) {
			src := sources[n-1]
			src.Text = clipString(src.Text, 300)
			used = append(used, src)
		}
	}
	answer := strings.TrimSpace(got.Answer)
	if !got.Confident {
		answer = ""
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"question": q, "answer": answer, "found": answer != "", "sources": used})
}

// GET /api/v1/knowledge: where the copilot's documents are, and how many.
func (s *Server) handleKnowledge(w http.ResponseWriter, r *http.Request) {
	dir, files, passages := knowledge.Stats()
	s.writeJSON(w, http.StatusOK, map[string]any{"dir": dir, "files": files, "passages": passages})
}

// POST /api/v1/knowledge/open: make the folder and show it in Finder.
func (s *Server) handleKnowledgeOpen(w http.ResponseWriter, r *http.Request) {
	dir := KnowledgeDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeFilesystemError, "Could not make the folder.", err)
		return
	}
	openFolder(dir)
	s.writeJSON(w, http.StatusOK, map[string]any{"dir": dir})
}

// openFolder shows a folder in the system file manager: Finder on macOS (unchanged), Explorer on Windows.
func openFolder(dir string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("explorer.exe", dir).Start()
	case "darwin":
		_ = exec.Command("/usr/bin/open", dir).Start()
	default:
		_ = exec.Command("xdg-open", dir).Start()
	}
}
