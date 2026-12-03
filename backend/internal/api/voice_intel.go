package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// topicKeys are the names worth remembering per person: the pack's watch list, assets or services, and stock or flags.
func (s *Server) topicKeys(ctx context.Context) []string {
	var keys []string
	if p, ok := store.PackByID(s.pack(ctx)); ok {
		keys = append(keys, p.Watch...)
	}
	if st, err := s.Store.FieldStateAll(ctx); err == nil {
		for _, a := range st.Assets {
			keys = append(keys, a.ID)
		}
		for _, i := range st.Inventory {
			keys = append(keys, i.SKU)
		}
		for _, c := range st.Customers {
			keys = append(keys, c.Name)
		}
	}
	return keys
}

func (s *Server) learnPerson(ctx context.Context, person, text, lang string) {
	if person == "" {
		return
	}
	if lang != "" {
		s.Store.BumpPersonStat(ctx, person, "lang", lang)
	}
	low := strings.ToLower(text)
	seen := map[string]bool{}
	for _, k := range s.topicKeys(ctx) {
		lk := strings.ToLower(k)
		if lk != "" && !seen[lk] && strings.Contains(low, lk) {
			seen[lk] = true
			s.Store.BumpPersonStat(ctx, person, "topic", k)
		}
	}
}

func joinStats(cs []store.StatCount) string {
	var parts []string
	for _, c := range cs {
		parts = append(parts, fmt.Sprintf("%s (%d)", LangName(c.Key), c.Count))
	}
	return strings.Join(parts, ", ")
}

func LangName(code string) string {
	if n, ok := map[string]string{"en": "English", "hi": "Hindi", "ta": "Tamil", "hi-en": "Hinglish", "ta-en": "Tanglish"}[code]; ok {
		return n
	}
	return code
}

// contextBlock is what the assistant knows before the first word: who is speaking, what they usually need, and what is going on now.
func (s *Server) contextBlock(ctx context.Context, p store.Person) string {
	var b strings.Builder
	b.WriteString("\n\nContext for this session (use it, do not read it out):\n")
	if p.ID != "" {
		fmt.Fprintf(&b, "- Speaking: %s, %s. Usually works on: %s. Prefers %s. %s\n", p.Name, p.Role, p.Focus, LangName(p.Lang), p.About)
		if pr, ok := s.Store.Profile(ctx, p.ID); ok && pr.Turns > 0 {
			fmt.Fprintf(&b, "- History: %d past questions.", pr.Turns)
			if len(pr.Languages) > 0 {
				fmt.Fprintf(&b, " Languages used: %s.", joinStats(pr.Languages))
			}
			if len(pr.Topics) > 0 {
				var t []string
				for _, c := range pr.Topics {
					t = append(t, c.Key)
				}
				fmt.Fprintf(&b, " Often asks about: %s.", strings.Join(t, ", "))
			}
			if len(pr.Recent) > 0 {
				fmt.Fprintf(&b, " Last question: %q.", pr.Recent[0].Text)
			}
			b.WriteString("\n")
		}
		if cp, experts, ok := s.commsFor(ctx, p.ID); ok {
			if cp.Messages > 0 {
				fmt.Fprintf(&b, "- How they communicate (learned from their messages and questions): %s %s\n", cp.Summary, cp.ReplyAdvice)
			}
			var goTo []string
			for _, e := range experts {
				if len(goTo) == 6 {
					break
				}
				if who, ok := s.Store.PersonByID(ctx, e.People[0].Key); ok && who.ID != p.ID {
					goTo = append(goTo, e.Topic+" → "+who.Name)
				}
			}
			if len(goTo) > 0 {
				b.WriteString("- Who actually answers what, from people's messages: " + strings.Join(goTo, "; ") + ". When the user needs help, suggest that person and offer send_message.\n")
			}
		}
		b.WriteString("- Tailor answers to this role: lead with what this person can act on.\n")
	}
	if br, err := s.Store.Briefing(ctx); err == nil {
		for _, a := range br.Degraded {
			fmt.Fprintf(&b, "- Now: %s is %s (%s).\n", a.ID, a.Status, a.Notes)
		}
		for _, i := range br.LowStock {
			fmt.Fprintf(&b, "- Low stock: %s %s, %d %s left.\n", i.SKU, i.Name, i.Qty, i.Unit)
		}
		for _, r := range br.Open {
			fmt.Fprintf(&b, "- Open: %s %s (%s).\n", r.ID, r.Title, r.Priority)
		}
		for _, r := range br.Recurring {
			fmt.Fprintf(&b, "- Recurring: %s (%s).\n", r.Note, strings.Join(r.IDs, ", "))
		}
		if len(br.Pending) > 0 {
			fmt.Fprintf(&b, "- %d action(s) still wait for confirmation.\n", len(br.Pending))
		}
	}
	b.WriteString("When a question touches a recurring problem or a live issue above, say so briefly (\"this is the third time P-3 has...\") and suggest a lasting fix, not only the quick one.")
	return b.String()
}

func (s *Server) handlePeople(w http.ResponseWriter, r *http.Request) {
	s.seedField(r.Context())
	people, err := s.Store.People(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"people": people})
}

func (s *Server) handleBriefing(w http.ResponseWriter, r *http.Request) {
	s.seedField(r.Context())
	br, err := s.Store.Briefing(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	out := map[string]any{"briefing": br}
	if pr, ok := s.Store.Profile(r.Context(), r.URL.Query().Get("person")); ok {
		out["profile"] = pr
	}
	if who := r.URL.Query().Get("person"); who != "" {
		inbox := []map[string]string{}
		if msgs, err := s.Store.OrgMessages(r.Context()); err == nil {
			for i := len(msgs) - 1; i >= 0 && len(inbox) < 5; i-- {
				if m := msgs[i]; m.To == who || (m.To == "" && m.From != who) {
					from := m.From
					if p, ok := s.Store.PersonByID(r.Context(), m.From); ok {
						from = p.Name
					}
					inbox = append(inbox, map[string]string{"id": m.ID, "from": from, "text": m.Text, "lang": m.Lang, "at": m.CreatedAt, "channel": m.Channel})
				}
			}
		}
		out["messages"] = inbox
		approvals, _ := s.Store.AwaitingApproval(r.Context(), who)
		if approvals == nil {
			approvals = []store.VoiceAction{}
		}
		for i, a := range approvals {
			if p, ok := s.Store.PersonByID(r.Context(), a.Requester); ok {
				approvals[i].Requester = p.Name
			}
		}
		out["approvals"] = approvals
	}
	s.writeJSON(w, http.StatusOK, out)
}
