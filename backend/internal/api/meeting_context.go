package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

type ctxPerson struct {
	Name  string `json:"name"`
	Role  string `json:"role"`
	Style string `json:"style,omitempty"`
}

// ctxCard is one pop-up in a meeting: what was heard, and what Switchboard knows about it.
type ctxCard struct {
	Topic     string      `json:"topic"`
	Kind      string      `json:"kind"`
	Heard     string      `json:"heard"`
	Who       string      `json:"who,omitempty"`
	Live      []string    `json:"live"`
	Knowledge []hit       `json:"knowledge"`
	People    []ctxPerson `json:"people"`
}

type heardLine struct{ Who, Text string }

func (s *Server) meetingContext(ctx context.Context, lines []heardLine, limit int) []ctxCard {
	st, _ := s.Store.FieldStateAll(ctx)
	people, _ := s.Store.People(ctx)
	var recurring []store.Recurrence
	if p, ok := store.PackByID(s.pack(ctx)); ok {
		recurring = s.Store.RecurringProblems(ctx, p.Watch, st)
	}
	comms, _ := s.buildComms(ctx)
	styleOf := map[string]string{}
	for _, p := range comms.Profiles {
		if p.Messages > 0 {
			styleOf[p.ID] = p.ReplyAdvice
		}
	}

	type term struct{ key, kind string }
	var terms []term
	for _, a := range st.Assets {
		terms = append(terms, term{a.ID, "asset"})
	}
	for _, i := range st.Inventory {
		terms = append(terms, term{i.SKU, "item"})
	}
	for _, c := range st.Customers {
		terms = append(terms, term{c.Name, "customer"})
	}
	for _, p := range people {
		terms = append(terms, term{p.Name, "person"})
	}
	if p, ok := store.PackByID(s.pack(ctx)); ok {
		for _, w := range p.Watch {
			terms = append(terms, term{w, "topic"})
		}
	}

	seen := map[string]bool{}
	var cards []ctxCard
	for i := len(lines) - 1; i >= 0 && len(cards) < limit; i-- {
		l := lines[i]
		low := strings.ToLower(l.Text)
		matched := false
		for _, t := range terms {
			lk := strings.ToLower(t.key)
			if lk == "" || seen[lk] || !containsWord(low, lk) {
				continue
			}
			seen[lk] = true
			matched = true
			c := ctxCard{Topic: t.key, Kind: t.kind, Heard: l.Text, Who: l.Who, Live: []string{}, Knowledge: []hit{}, People: []ctxPerson{}}
			switch t.kind {
			case "asset":
				for _, a := range st.Assets {
					if a.ID == t.key {
						c.Live = append(c.Live, fmt.Sprintf("%s is %s. %s", a.Name, a.Status, a.Notes))
					}
				}
			case "item":
				for _, it := range st.Inventory {
					if it.SKU == t.key {
						line := fmt.Sprintf("%s: %d %s at %s", it.Name, it.Qty, it.Unit, it.Location)
						if it.ReorderAt > 0 && it.Qty <= it.ReorderAt {
							line += " (low)"
						}
						c.Live = append(c.Live, line)
					}
				}
			case "customer":
				for _, cu := range st.Customers {
					if cu.Name == t.key {
						c.Live = append(c.Live, strings.TrimSpace(cu.Product+". "+cu.Notes))
					}
				}
			case "person":
				for _, p := range people {
					if p.Name == t.key {
						c.People = append(c.People, ctxPerson{Name: p.Name, Role: p.Role, Style: styleOf[p.ID]})
						c.Live = append(c.Live, "Knows: "+p.Focus)
					}
				}
			}
			for _, r := range append(append(append([]store.FieldRecord{}, st.WorkOrders...), st.Tickets...), st.Faults...) {
				if !isClosed(r.Status) && containsWord(strings.ToLower(r.AssetID+" "+r.Title+" "+r.Notes), lk) {
					c.Live = append(c.Live, fmt.Sprintf("Open: %s %s (%s)", r.ID, r.Title, r.Priority))
				}
			}
			for _, rc := range recurring {
				if strings.EqualFold(rc.Key, t.key) {
					c.Live = append(c.Live, "Repeat problem: "+rc.Note)
				}
			}
			hits := s.searchKnowledge(ctx, l.Text+" "+t.key, l.Text)
			c.Knowledge = hits[:min(3, len(hits))]
			if t.kind != "person" {
				for _, g := range s.goToPeople(ctx, t.key) {
					if len(c.People) == 2 {
						break
					}
					name, _ := g["name"].(string)
					role, _ := g["role"].(string)
					style := ""
					for _, p := range people {
						if p.Name == name {
							style = styleOf[p.ID]
						}
					}
					c.People = append(c.People, ctxPerson{Name: name, Role: role, Style: style})
				}
			}
			cards = append(cards, c)
			if len(cards) == limit {
				break
			}
		}
		if !matched && LooksLikeQuestion(l.Text) && !seen[low] {
			seen[low] = true
			if hits := s.searchKnowledge(ctx, l.Text, l.Text); len(hits) > 0 {
				cards = append(cards, ctxCard{Topic: "Question", Kind: "question", Heard: l.Text, Who: l.Who, Live: []string{}, Knowledge: hits[:min(3, len(hits))], People: []ctxPerson{}})
			}
		}
	}
	return cards
}

func containsWord(hay, word string) bool {
	for i := 0; ; {
		j := strings.Index(hay[i:], word)
		if j < 0 {
			return false
		}
		j += i
		before := j == 0 || !isWordByte(hay[j-1])
		after := j+len(word) == len(hay) || !isWordByte(hay[j+len(word)])
		if before && after {
			return true
		}
		i = j + 1
	}
}

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_'
}

// POST /api/v1/meetings/{id}/context {text?, who?}: pop-up context for what is being said, without calling a model.
func (s *Server) handleMeetingContext(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Text string `json:"text"`
		Who  string `json:"who"`
	}
	if r.ContentLength > 0 && !s.decode(w, r, &body) {
		return
	}
	s.seedField(ctx)
	var lines []heardLine
	if m, err := s.Store.Meeting(ctx, r.PathValue("id")); err == nil {
		for i := max(0, len(m.Transcript)-8); i < len(m.Transcript); i++ {
			lines = append(lines, heardLine{Who: m.Transcript[i].Who, Text: m.Transcript[i].Text})
		}
	}
	if t := strings.TrimSpace(body.Text); t != "" {
		lines = append(lines, heardLine{Who: body.Who, Text: t})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"cards": s.meetingContext(ctx, lines, 4)})
}
