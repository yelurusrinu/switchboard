package store

import (
	"testing"
	"time"
)

func TestScheduleNext(t *testing.T) {
	loc := time.FixedZone("IST", 5*3600+1800)
	weekdays := Schedule{Name: "a", Prompt: "p", Days: []int{1, 2, 3, 4, 5}, AtTime: "09:00"}
	// Friday 10:00 -> Monday 09:00.
	fri := time.Date(2026, 10, 2, 10, 0, 0, 0, loc)
	if got := weekdays.Next(fri, loc); !got.Equal(time.Date(2026, 10, 5, 9, 0, 0, 0, loc)) {
		t.Errorf("after Friday 10:00: %v", got)
	}
	// Monday 08:59 -> today 09:00; at 09:00 exactly -> Tuesday.
	mon := time.Date(2026, 10, 5, 8, 59, 0, 0, loc)
	if got := weekdays.Next(mon, loc); !got.Equal(time.Date(2026, 10, 5, 9, 0, 0, 0, loc)) {
		t.Errorf("Monday 08:59: %v", got)
	}
	if got := weekdays.Next(time.Date(2026, 10, 5, 9, 0, 0, 0, loc), loc); !got.Equal(time.Date(2026, 10, 6, 9, 0, 0, 0, loc)) {
		t.Errorf("Monday 09:00: %v", got)
	}
	every := Schedule{Name: "a", Prompt: "p", EveryMinutes: 60}
	if got := every.Next(mon, loc); !got.Equal(mon.Add(time.Hour)) {
		t.Errorf("every hour: %v", got)
	}
	for _, bad := range []Schedule{
		{Name: "a", Prompt: "p", EveryMinutes: 5},
		{Name: "a", Prompt: "p", AtTime: "09:00"},
		{Name: "a", Prompt: "p", Days: []int{1}, AtTime: "25:00"},
		{Name: "", Prompt: "p", Days: []int{1}, AtTime: "09:00"},
		{Name: "a", Prompt: "p", Days: []int{7}, AtTime: "09:00"},
	} {
		if bad.Validate() == nil {
			t.Errorf("should be invalid: %+v", bad)
		}
	}
	if err := weekdays.Validate(); err != nil {
		t.Error(err)
	}
}
