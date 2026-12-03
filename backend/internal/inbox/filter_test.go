package inbox

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// The same cases run in the web app (web/src/lib/inboxQuery.test.ts), so the
// search box and the leave-out rules agree about what a filter means.
func TestQueryCases(t *testing.T) {
	raw, err := os.ReadFile("../../../testdata/inbox-query-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Now   time.Time                  `json:"now"`
		Items map[string]store.InboxItem `json:"items"`
		Cases []struct {
			Q     string
			Match []string
		}
		LeaveOut []struct {
			Rule string
			Out  []string
		} `json:"leaveOut"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	pick := func(keep func(store.InboxItem) bool) []string {
		out := []string{}
		for k, it := range f.Items {
			if keep(it) {
				out = append(out, k)
			}
		}
		sort.Strings(out)
		return out
	}
	for _, c := range f.Cases {
		q := ParseQuery(c.Q)
		got := pick(func(it store.InboxItem) bool { return q.Match(it, f.Now) })
		want := append([]string{}, c.Match...)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q matched %v, want %v", c.Q, got, want)
		}
	}
	for _, c := range f.LeaveOut {
		rules := LeaveOutRules([]string{c.Rule})
		got := pick(func(it store.InboxItem) bool { return LeftOut(rules, it, f.Now) })
		want := append([]string{}, c.Out...)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("rule %q left out %v, want %v", c.Rule, got, want)
		}
	}
}
