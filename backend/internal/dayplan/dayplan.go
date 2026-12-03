// Package dayplan lays a person's day out: the calendar's meetings are fixed,
// and their tasks are blocks that go into the free time around them, most
// important first.
//
// It is pure (no clock, no database, no network): the caller passes the
// meetings, the tasks and the day, and gets back where each task would go. That
// keeps the rules easy to test, and nothing here can touch a calendar.
//
// Times are minutes since midnight in the person's local day.
package dayplan

import (
	"sort"
	"time"
)

// Busy is a meeting, as minutes into the day.
type Busy struct {
	Title string `json:"title"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

// Item is a task to place.
type Item struct {
	ID string `json:"id"`
	// Priority: 1 first, 2 normal, 3 later. 0 means "not set": the caller's
	// suggestion (Suggested) is used, else normal.
	Priority  int `json:"priority"`
	Suggested int `json:"suggested"`
	// Minutes the task takes; 0 means DefaultMinutes.
	Minutes int `json:"minutes"`
	// Start is where the person put it (minutes), or -1 for "not placed yet".
	// A placed task stays exactly where the person put it.
	Start int `json:"start"`
	// Order breaks ties: older tasks first (a smaller number is older).
	Order int `json:"order"`
}

// Entry is where a task ends up.
type Entry struct {
	ID       string `json:"id"`
	Start    int    `json:"start"` // minutes; -1 when it did not fit
	Minutes  int    `json:"minutes"`
	Priority int    `json:"priority"`
	// Fits is false for a task that could not be placed in the working day.
	Fits bool `json:"fits"`
	// Clash is set when a task the person placed overlaps a meeting or another placed task.
	Clash bool `json:"clash,omitempty"`
}

const (
	// DefaultMinutes is the length of a task nobody sized.
	DefaultMinutes = 30
	// Step is the grid tasks snap to.
	Step = 15
	// Break is the gap kept before a meeting, so back to back work is not planned flush against one.
	Break = 5
)

// PriorityOf is the priority used for ordering.
func PriorityOf(it Item) int {
	switch {
	case it.Priority >= 1 && it.Priority <= 3:
		return it.Priority
	case it.Suggested >= 1 && it.Suggested <= 3:
		return it.Suggested
	}
	return 2
}

func minutesOf(it Item) int {
	if it.Minutes >= Step {
		return it.Minutes
	}
	return DefaultMinutes
}

// roundUp rounds m up to the grid.
func roundUp(m int) int { return (m + Step - 1) / Step * Step }

type span struct{ s, e int }

// Plan places every task that is not placed yet into the free time between
// workStart and workEnd, around the meetings and around what the person already
// placed. `from` is the earliest start (the present moment, for today).
//
// Tasks are taken most important first (priority, then older first). Each goes
// into the earliest gap it fits in; a task that fits nowhere comes back with
// Fits=false and Start=-1 rather than being squeezed in over a meeting. A task
// the person placed is returned where they put it (flagged if it clashes).
func Plan(meetings []Busy, items []Item, workStart, workEnd, from int) []Entry {
	if workEnd <= workStart {
		workStart, workEnd = 9*60, 18*60
	}
	if from < workStart {
		from = workStart
	}
	from = roundUp(from)

	busy := make([]span, 0, len(meetings)+len(items))
	for _, m := range meetings {
		if m.End > m.Start {
			busy = append(busy, span{m.Start - Break, m.End})
		}
	}
	out := make([]Entry, 0, len(items))
	idx := map[string]int{}

	// First: what the person placed stays; it is also busy time for the rest.
	var placed []Item
	var rest []Item
	for _, it := range items {
		if it.Start >= 0 {
			placed = append(placed, it)
		} else {
			rest = append(rest, it)
		}
	}
	sort.SliceStable(placed, func(i, j int) bool { return placed[i].Start < placed[j].Start })
	var taken []span
	for _, it := range placed {
		e := Entry{ID: it.ID, Start: it.Start, Minutes: minutesOf(it), Priority: PriorityOf(it), Fits: true}
		sp := span{e.Start, e.Start + e.Minutes}
		for _, b := range busy {
			if sp.s < b.e && b.s < sp.e {
				e.Clash = true
			}
		}
		for _, b := range taken {
			if sp.s < b.e && b.s < sp.e {
				e.Clash = true
			}
		}
		taken = append(taken, sp)
		idx[e.ID] = len(out)
		out = append(out, e)
	}
	busy = append(busy, taken...)

	sort.SliceStable(rest, func(i, j int) bool {
		pi, pj := PriorityOf(rest[i]), PriorityOf(rest[j])
		if pi != pj {
			return pi < pj
		}
		return rest[i].Order < rest[j].Order
	})
	for _, it := range rest {
		need := minutesOf(it)
		e := Entry{ID: it.ID, Start: -1, Minutes: need, Priority: PriorityOf(it)}
		at := earliestGap(busy, from, workEnd, need)
		if at >= 0 {
			e.Start, e.Fits = at, true
			busy = append(busy, span{at, at + need})
		}
		idx[e.ID] = len(out)
		out = append(out, e)
	}
	return out
}

// earliestGap finds the first start >= from where `need` minutes are free, or -1.
func earliestGap(busy []span, from, end, need int) int {
	sorted := append([]span(nil), busy...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].s < sorted[j].s })
	at := from
	for _, b := range sorted {
		if b.e <= at {
			continue
		}
		if at+need <= b.s {
			break
		}
		if b.e > at {
			at = roundUp(b.e)
		}
	}
	if at+need > end {
		return -1
	}
	return at
}

// Clock turns minutes into "HH:MM".
func Clock(m int) string {
	if m < 0 {
		return ""
	}
	return time.Date(2000, 1, 1, m/60%24, m%60, 0, 0, time.UTC).Format("15:04")
}

// ParseClock reads "HH:MM" into minutes, or -1.
func ParseClock(s string) int {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return -1
	}
	return t.Hour()*60 + t.Minute()
}
