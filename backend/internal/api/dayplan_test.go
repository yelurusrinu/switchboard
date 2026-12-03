package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

type planResp struct {
	Day      string `json:"day"`
	Meetings []struct{ Title, Start, End string }
	Tasks    []struct {
		ID, Title, Start string
		Minutes          int
		Priority         int
		PrioritySet      bool
		Suggested        int
		Why              string
		Fits, Placed     bool
		Sized            bool
	}
	Calendar struct {
		ReadOnly bool `json:"readOnly"`
	}
}

func getPlan(t *testing.T, h http.Handler, q string) planResp {
	t.Helper()
	res := do(h, "GET", "/api/v1/dayplan"+q, "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	var p planResp
	if err := json.Unmarshal(res.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func addMine(t *testing.T, h http.Handler, title string) string {
	t.Helper()
	res := do(h, "POST", "/api/v1/tasks", "", `{"sessionId":"me","title":`+jsonString(title)+`}`)
	if res.Code != http.StatusOK && res.Code != http.StatusCreated {
		t.Fatalf("add task: %d %s", res.Code, res.Body.String())
	}
	var out struct {
		ID   string
		Task struct{ ID string }
	}
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if out.ID != "" {
		return out.ID
	}
	return out.Task.ID
}

// Your open tasks are laid out in order of importance, with no calendar needed, and the
// plan says it only reads the calendar.
func TestDayPlanLaysOutYourTasksMostImportantFirst(t *testing.T) {
	_, h := mcpTestServer(t)
	a := addMine(t, h, "Tidy the wiki, when free")
	b := addMine(t, h, "Send the contract today")
	c := addMine(t, h, "Review the proposal")
	day := time.Now().AddDate(0, 0, 1).Format("2006-01-02") // tomorrow: nothing is in the past
	p := getPlan(t, h, "?day="+day+"&start=09:00&end=18:00")
	if len(p.Tasks) != 3 || !p.Calendar.ReadOnly {
		t.Fatalf("%+v", p)
	}
	byID := map[string]int{}
	for i, tk := range p.Tasks {
		byID[tk.ID] = i
		if !tk.Fits || tk.Start == "" {
			t.Errorf("%s not placed: %+v", tk.Title, tk)
		}
	}
	// "today" is a deadline word: first. "when free": later. The rest: normal, between.
	if !(byID[b] < byID[c] && byID[c] < byID[a]) {
		t.Fatalf("order wrong: %+v", p.Tasks)
	}
	if p.Tasks[byID[b]].Start != "09:00" || p.Tasks[byID[b]].Suggested != 1 || !strings.Contains(p.Tasks[byID[b]].Why, "today") {
		t.Errorf("the urgent task should be first at 09:00 and say why: %+v", p.Tasks[byID[b]])
	}
	if p.Tasks[byID[a]].PrioritySet {
		t.Error("a suggestion is not the person's choice")
	}
}

// Moving a task places it exactly where you put it; the others flow around it; it survives a reload.
func TestDayPlanMovingATaskKeepsItThereAndOthersFlowAround(t *testing.T) {
	_, h := mcpTestServer(t)
	a := addMine(t, h, "Write the report")
	b := addMine(t, h, "Reply to Priya")
	day := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	if r := do(h, "PUT", "/api/v1/dayplan/"+a, "", `{"day":"`+day+`","start":"09:00","minutes":90}`); r.Code != http.StatusOK {
		t.Fatalf("%d %s", r.Code, r.Body.String())
	}
	p := getPlan(t, h, "?day="+day)
	var gotA, gotB string
	for _, tk := range p.Tasks {
		if tk.ID == a {
			gotA = tk.Start
			if !tk.Placed || tk.Minutes != 90 || !tk.Sized {
				t.Errorf("a: %+v", tk)
			}
		}
		if tk.ID == b {
			gotB = tk.Start
		}
	}
	if gotA != "09:00" || gotB != "10:30" {
		t.Fatalf("a=%s b=%s (b must flow after a's 90 minutes)", gotA, gotB)
	}
	// Move it later, and give it a priority: still where it was put.
	do(h, "PUT", "/api/v1/dayplan/"+a, "", `{"day":"`+day+`","start":"14:30","priority":3}`)
	p = getPlan(t, h, "?day="+day)
	for _, tk := range p.Tasks {
		if tk.ID == a && (tk.Start != "14:30" || tk.Priority != 3 || !tk.PrioritySet) {
			t.Errorf("after the move: %+v", tk)
		}
	}
	// Unplace it: it goes back to being planned for you.
	do(h, "PUT", "/api/v1/dayplan/"+a, "", `{"day":"`+day+`","start":"","minutes":0,"priority":0}`)
	for _, tk := range getPlan(t, h, "?day="+day).Tasks {
		if tk.ID == a && tk.Placed {
			t.Errorf("still placed: %+v", tk)
		}
	}
}

// The plan is per day: what is set for one day does not leak into another.
func TestDayPlanIsPerDay(t *testing.T) {
	_, h := mcpTestServer(t)
	a := addMine(t, h, "Prepare the deck")
	d1 := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	d2 := time.Now().AddDate(0, 0, 2).Format("2006-01-02")
	do(h, "PUT", "/api/v1/dayplan/"+a, "", `{"day":"`+d1+`","start":"15:00"}`)
	for _, tk := range getPlan(t, h, "?day="+d2).Tasks {
		if tk.ID == a && tk.Placed {
			t.Errorf("leaked into another day: %+v", tk)
		}
	}
}

// Bad input is refused plainly; only your own tasks can be planned; nothing is created by a bad request.
func TestDayPlanRefusesBadInput(t *testing.T) {
	_, h := mcpTestServer(t)
	a := addMine(t, h, "Prepare the deck")
	day := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	for name, body := range map[string]string{
		"bad time":     `{"day":"` + day + `","start":"25:99"}`,
		"bad priority": `{"day":"` + day + `","priority":7}`,
		"bad minutes":  `{"day":"` + day + `","minutes":99999}`,
		"bad day":      `{"day":"tomorrow","start":"09:00"}`,
	} {
		if r := do(h, "PUT", "/api/v1/dayplan/"+a, "", body); r.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, r.Code, r.Body.String())
		}
	}
	if r := do(h, "PUT", "/api/v1/dayplan/not-a-task", "", `{"day":"`+day+`","start":"09:00"}`); r.Code != http.StatusNotFound {
		t.Errorf("a task that is not yours or does not exist: %d", r.Code)
	}
	if r := do(h, "GET", "/api/v1/dayplan?day=nope", "", ""); r.Code != http.StatusBadRequest {
		t.Errorf("bad day on read: %d", r.Code)
	}
}

func TestSuggestPriorityTextIsDeterministicAndSaysWhy(t *testing.T) {
	for text, want := range map[string]int{"Fix the blocker for HDFC": 1, "ASAP: call Sid": 1, "Clean the backlog someday": 3, "Review the proposal": 0} {
		if got, why := suggestPriorityText(text); got != want || (want != 0 && why == "") {
			t.Errorf("%q: %d %q, want %d", text, got, why, want)
		}
	}
}

// The MCP tools: reading is a Read, moving is a Change (it never touches a calendar), and they work end to end.
func TestDayPlanToolsReadAndMove(t *testing.T) {
	srv, h := mcpTestServer(t)
	for name, risk := range map[string]string{"day_plan": "read", "day_plan_set": "change"} {
		tool, ok := srv.appTools().Get(name)
		if !ok || string(tool.Risk) != risk {
			t.Fatalf("%s: found=%v risk=%v want %s", name, ok, tool.Risk, risk)
		}
	}
	id := addMine(t, h, "Prepare the deck")
	day := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	res := do(h, "POST", "/api/v1/tools/day_plan_set", "", `{"args":{"task_id":"`+id+`","day":"`+day+`","start":"11:15","minutes":45,"priority":1}}`)
	if !strings.Contains(res.Body.String(), "calendar is untouched") {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	res = do(h, "POST", "/api/v1/tools/day_plan", "", `{"args":{"day":"`+day+`"}}`)
	if !strings.Contains(res.Body.String(), "0 meeting(s) and 1 task(s)") || !strings.Contains(res.Body.String(), `"11:15"`) {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
}

// A meeting is placed by what falls on THIS day, not by its clock times alone.
func TestMinutesWithinClampsMeetingsToTheDay(t *testing.T) {
	loc := time.FixedZone("IST", 5*3600+1800)
	day := time.Date(2026, 10, 21, 0, 0, 0, 0, loc)
	at := func(d, h, m int) time.Time { return time.Date(2026, 10, d, h, m, 0, 0, loc) }
	for name, c := range map[string]struct {
		st, en     time.Time
		start, end int
		ok         bool
	}{
		"ordinary":              {at(21, 10, 0), at(21, 10, 30), 600, 630, true},
		"began yesterday":       {at(20, 22, 0), at(21, 1, 0), 0, 60, true},
		"runs past midnight":    {at(21, 23, 0), at(22, 1, 0), 23 * 60, 24 * 60, true},
		"all of yesterday":      {at(20, 9, 0), at(20, 10, 0), 0, 0, false},
		"tomorrow":              {at(22, 9, 0), at(22, 10, 0), 0, 0, false},
		"ends exactly at 00:00": {at(20, 23, 0), at(21, 0, 0), 0, 0, false},
		"zero length":           {at(21, 9, 0), at(21, 9, 0), 0, 0, false},
		"spans the whole day":   {at(20, 12, 0), at(22, 12, 0), 0, 24 * 60, true},
	} {
		s, e, ok := minutesWithin(c.st, c.en, day)
		if ok != c.ok || (ok && (s != c.start || e != c.end)) {
			t.Errorf("%s: got %d-%d ok=%v, want %d-%d ok=%v", name, s, e, ok, c.start, c.end, c.ok)
		}
	}
}

// "Your tasks" is what the Tasks page lists: a task made from an Inbox message counts too,
// not only the ones typed into your own list. (The first version left these out: on the real
// data 3 of 6 open tasks were missing.)
func TestDayPlanIncludesTasksMadeFromInboxMessages(t *testing.T) {
	srv, h := mcpTestServer(t)
	mine := addMine(t, h, "Typed by me")
	fromMail, err := srv.Store.AddTask(t.Context(), "inbox:gmail-thread-t9", "Inbox", "Reply to Jane: Renewal quote", "", "local-trust")
	if err != nil {
		t.Fatal(err)
	}
	// Another person's private list: never yours to plan.
	other, err := srv.Store.AddTask(t.Context(), "me:someone-else", "My tasks", "Someone else's", "", "other")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	p := getPlan(t, h, "?day="+day)
	have := map[string]bool{}
	for _, tk := range p.Tasks {
		have[tk.ID] = true
	}
	if !have[mine] || !have[fromMail.ID] {
		t.Fatalf("both of your tasks should be planned: %+v", p.Tasks)
	}
	// Someone else's private list never appears in your plan (even if you are an administrator).
	for _, tk := range p.Tasks {
		if tk.Title == "Someone else's" {
			t.Fatalf("another person's task is in your plan: %+v", tk)
		}
	}
	if len(p.Tasks) != 2 {
		t.Fatalf("exactly your two tasks expected, got %d: %+v", len(p.Tasks), p.Tasks)
	}
	// And it cannot be planned through the API either.
	if r := do(h, "PUT", "/api/v1/dayplan/"+other.ID, "", `{"day":"`+day+`","start":"10:00"}`); r.Code != http.StatusNotFound {
		t.Fatalf("planning someone else's task: %d", r.Code)
	}
	// And the inbox-made one can be placed.
	if r := do(h, "PUT", "/api/v1/dayplan/"+fromMail.ID, "", `{"day":"`+day+`","start":"10:00"}`); r.Code != http.StatusOK {
		t.Fatalf("%d %s", r.Code, r.Body.String())
	}
}
