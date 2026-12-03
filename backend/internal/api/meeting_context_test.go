package api

import (
	"context"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func TestMeetingContextPopsUpWhatIsKnownAboutWhatWasSaid(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	usePack(t, s, store.PackFactory)
	cards := s.meetingContext(ctx, []heardLine{
		{Who: "Them", Text: "Let's review the week."},
		{Who: "Meena", Text: "P-3 bearing temperature was 78 again last night, do we stop it?"},
	}, 4)
	if len(cards) == 0 || cards[0].Topic != "P-3" {
		t.Fatalf("want a P-3 card first, got %+v", cards)
	}
	c := cards[0]
	live := strings.Join(c.Live, " | ")
	if !strings.Contains(live, "Repeat problem") {
		t.Fatalf("card should carry the repeat problem: %s", live)
	}
	if rank(c.Knowledge, "DOC-SAFE-CIRC") < 0 {
		t.Fatalf("card should surface the safety circular: %+v", c.Knowledge)
	}
	if len(c.People) == 0 || c.People[0].Name != "Suresh Patil" {
		t.Fatalf("card should name who answers P-3 questions: %+v", c.People)
	}
	if got := s.meetingContext(ctx, []heardLine{{Who: "Them", Text: "Nice weather today."}}, 4); len(got) != 0 {
		t.Fatalf("small talk should pop nothing, got %+v", got)
	}
}
