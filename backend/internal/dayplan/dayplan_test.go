package dayplan

import "testing"

const h = 60

func entry(es []Entry, id string) Entry {
	for _, e := range es {
		if e.ID == id {
			return e
		}
	}
	return Entry{ID: "missing", Start: -2}
}

// Meetings are fixed: a task never lands on one, and keeps a short gap before it.
func TestTasksGoInTheFreeTimeAroundMeetings(t *testing.T) {
	meetings := []Busy{{"Standup", 10 * h, 10*h + 30}, {"Review", 13 * h, 14 * h}}
	items := []Item{{ID: "a", Priority: 1, Minutes: 60, Start: -1}, {ID: "b", Priority: 2, Minutes: 30, Start: -1}}
	es := Plan(meetings, items, 9*h, 18*h, 9*h)
	a, b := entry(es, "a"), entry(es, "b")
	// 09:00-10:00 for a would run into the 10:00 standup (and its gap): it goes after it.
	if a.Start != 10*h+30 || !a.Fits {
		t.Fatalf("a: %+v", a)
	}
	// b (30) fits before the standup: 09:00-09:30, ahead of the first free slot after a? No: a goes first (priority 1),
	// then b takes the earliest gap, which is 09:00-09:30.
	if b.Start != 9*h || !b.Fits {
		t.Fatalf("b: %+v", b)
	}
	for _, e := range es {
		for _, m := range meetings {
			if e.Start < m.End && m.Start < e.Start+e.Minutes {
				t.Errorf("%s overlaps %s: %+v", e.ID, m.Title, e)
			}
		}
	}
}

// Most important first; ties by age. Priority 1 gets the earliest slot even if it was added last.
func TestHigherPriorityGetsTheEarlierSlot(t *testing.T) {
	items := []Item{
		{ID: "later", Priority: 3, Minutes: 30, Start: -1, Order: 1},
		{ID: "normal-old", Priority: 2, Minutes: 30, Start: -1, Order: 2},
		{ID: "normal-new", Priority: 2, Minutes: 30, Start: -1, Order: 9},
		{ID: "first", Priority: 1, Minutes: 30, Start: -1, Order: 10},
	}
	es := Plan(nil, items, 9*h, 18*h, 9*h)
	got := []string{}
	order := map[int]string{}
	for _, e := range es {
		order[e.Start] = e.ID
	}
	for s := 9 * h; s < 11*h; s += 30 {
		got = append(got, order[s])
	}
	want := []string{"first", "normal-old", "normal-new", "later"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order %v, want %v", got, want)
		}
	}
}

// A priority the person set wins over the suggestion; no priority and no suggestion is normal.
func TestPersonsPriorityBeatsTheSuggestion(t *testing.T) {
	if PriorityOf(Item{Priority: 3, Suggested: 1}) != 3 {
		t.Error("the person's priority must win")
	}
	if PriorityOf(Item{Priority: 0, Suggested: 1}) != 1 {
		t.Error("the suggestion is used when nothing is set")
	}
	if PriorityOf(Item{}) != 2 {
		t.Error("normal when nothing is known")
	}
	if PriorityOf(Item{Priority: 9, Suggested: 7}) != 2 {
		t.Error("nonsense falls back to normal")
	}
}

// A task the person placed stays exactly where they put it, and is busy time for the rest.
func TestPlacedTasksStayAndOthersFlowAroundThem(t *testing.T) {
	items := []Item{
		{ID: "mine", Priority: 3, Minutes: 60, Start: 9 * h},
		{ID: "other", Priority: 1, Minutes: 30, Start: -1},
	}
	es := Plan(nil, items, 9*h, 18*h, 9*h)
	if m := entry(es, "mine"); m.Start != 9*h || m.Clash {
		t.Fatalf("placed task moved or flagged: %+v", m)
	}
	if o := entry(es, "other"); o.Start != 10*h {
		t.Fatalf("other should start after the placed one: %+v", o)
	}
}

// A placed task that overlaps a meeting is kept (it is the person's choice) but flagged.
func TestPlacedTaskOnAMeetingIsKeptAndFlagged(t *testing.T) {
	es := Plan([]Busy{{"Call", 11 * h, 12 * h}}, []Item{{ID: "x", Minutes: 60, Start: 11*h + 30}}, 9*h, 18*h, 9*h)
	if x := entry(es, "x"); x.Start != 11*h+30 || !x.Clash {
		t.Fatalf("%+v", x)
	}
}

// Nothing is squeezed over a meeting: a task that fits nowhere says so.
func TestATaskThatDoesNotFitIsNotForcedIn(t *testing.T) {
	es := Plan([]Busy{{"All day", 9 * h, 18 * h}}, []Item{{ID: "x", Minutes: 30, Start: -1}}, 9*h, 18*h, 9*h)
	if x := entry(es, "x"); x.Fits || x.Start != -1 {
		t.Fatalf("%+v", x)
	}
}

// Today: nothing is planned in the past. From now (rounded up to the grid).
func TestNothingIsPlannedBeforeNow(t *testing.T) {
	es := Plan(nil, []Item{{ID: "x", Minutes: 30, Start: -1}}, 9*h, 18*h, 11*h+7)
	if x := entry(es, "x"); x.Start != 11*h+15 {
		t.Fatalf("%+v", x)
	}
}

// A task that would run past the end of the working day does not fit.
func TestATaskDoesNotRunPastTheEndOfTheDay(t *testing.T) {
	es := Plan(nil, []Item{{ID: "x", Minutes: 60, Start: -1}}, 9*h, 18*h, 17*h+30)
	if x := entry(es, "x"); x.Fits {
		t.Fatalf("%+v", x)
	}
}

func TestClock(t *testing.T) {
	if Clock(9*h+5) != "09:05" || Clock(-1) != "" || ParseClock("14:30") != 14*h+30 || ParseClock("x") != -1 {
		t.Error("clock helpers")
	}
}
