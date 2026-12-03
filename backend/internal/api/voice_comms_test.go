package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func TestCommsLearnsHowEachPersonTalksAndToWhom(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	usePack(t, s, store.PackFactory)
	v, err := s.buildComms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ravi commProfile
	for _, p := range v.Profiles {
		if p.ID == "ravi" {
			ravi = p
		}
	}
	if len(ravi.Langs) == 0 || ravi.Langs[0].Key != "hi-en" || ravi.Shift != "night" {
		t.Fatalf("ravi should be Hinglish on nights: %+v", ravi)
	}
	if len(ravi.Contacts) == 0 || ravi.Contacts[0].ID != "suresh" || ravi.Contacts[0].Calls != "bhai" {
		t.Fatalf("ravi talks most to Suresh and calls him bhai: %+v", ravi.Contacts)
	}
	if !strings.Contains(ravi.Summary, "Suresh Patil") {
		t.Fatalf("summary should name who he talks to: %s", ravi.Summary)
	}
	found := false
	for _, e := range v.Experts {
		if e.Topic == "P-3" && e.People[0].Key == "suresh" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Suresh answers P-3 questions: %+v", v.Experts)
	}
	ravPerson, _ := s.Store.PersonByID(ctx, "ravi")
	if block := s.contextBlock(ctx, ravPerson); !strings.Contains(block, "How they communicate") || !strings.Contains(block, "P-3 → Suresh Patil") {
		t.Fatalf("context should carry style and go-to people:\n%s", block)
	}
	if hits := s.searchKnowledge(ctx, "base plate soft foot", ""); rank(hits, "MSG-F06") < 0 {
		t.Fatalf("messages should be searchable, got %+v", hits)
	}
}

func TestVoiceSendsAMessageAfterConfirm(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	usePack(t, s, store.PackFactory)
	raw, _ := json.Marshal(map[string]any{"kind": "send_message", "to": "Suresh Patil", "notes": "P-3 band kar diya, bearing 78 pe tha."})
	res := s.proposeAction(ctx, raw)
	id, _ := res["action_id"].(string)
	if id == "" {
		t.Fatalf("propose failed: %+v", res)
	}
	before, _ := s.Store.OrgMessages(ctx)
	if out := s.runActionAs(ctx, id, "Ravi Kumar"); out["status"] != "done" {
		t.Fatalf("send failed: %+v", out)
	}
	after, _ := s.Store.OrgMessages(ctx)
	if len(after) != len(before)+1 {
		t.Fatalf("message not stored")
	}
	m := after[len(after)-1]
	if m.From != "ravi" || m.To != "suresh" || m.Lang != "hi-en" {
		t.Fatalf("message = %+v", m)
	}
}
