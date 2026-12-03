package api

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

type commMsg struct {
	ID, From, To, Channel, Text, Lang, Index, ReplyTo string
	At                                                time.Time
}

type commContact struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Sent     int      `json:"sent"`
	Received int      `json:"received"`
	Topics   []string `json:"topics"`
	Calls    string   `json:"calls,omitempty"`
	Lang     string   `json:"lang,omitempty"`
}

type commProfile struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Role        string             `json:"role"`
	Messages    int                `json:"messages"`
	Channels    []store.StatCount  `json:"channels"`
	Langs       []store.StatCount  `json:"langs"`
	AvgWords    int                `json:"avgWords"`
	Length      string             `json:"length"`
	Questions   int                `json:"questionsPct"`
	Instructs   int                `json:"instructsPct"`
	Urgent      int                `json:"urgentPct"`
	Hours       [24]int            `json:"hours"`
	Shift       string             `json:"shift"`
	ReplyMins   int                `json:"replyMins"`
	Contacts    []commContact      `json:"contacts"`
	Topics      []store.StatCount  `json:"topics"`
	Summary     string             `json:"summary"`
	ReplyAdvice string             `json:"replyAdvice"`
	Recent      []store.OrgMessage `json:"recent"`
}

type commEdge struct {
	A      string   `json:"a"`
	B      string   `json:"b"`
	Count  int      `json:"count"`
	Topics []string `json:"topics"`
}

type commExpert struct {
	Topic  string            `json:"topic"`
	People []store.StatCount `json:"people"`
}

type commsView struct {
	Profiles []commProfile  `json:"profiles"`
	Edges    []commEdge     `json:"edges"`
	Experts  []commExpert   `json:"experts"`
	Sources  map[string]int `json:"sources"`
}

var (
	ist          = time.FixedZone("IST", 5*3600+1800)
	hinglishWord = regexp.MustCompile(`(?i)\b(hai|hain|ka|ki|ke|ko|karo|karun|kar|kya|nahi|mein|bhi|raha|rahi|abhi|phir|theek|haan|bhai|chahiye|dikha|dekh|badlo|bharo|lagao|aur|tha|gaya|diya)\b`)
	tanglishWord = regexp.MustCompile(`(?i)\b(irukku|aagudhu|pannunga|pannalaama|pannatuma|enna|illa|vandhuchu|sari|romba|maathanuma|maathalaama|solren|eppo|varum|anna|akka|innum|thirumbi|kitta)\b|-la\b|-ku\b|-aa\b`)
	questionWord = regexp.MustCompile(`(?i)\?|\b(kya|kaise|kab|kitne|enna|eppo|epdi|what|when|how|can we|should|is it)\b`)
	instructWord = regexp.MustCompile(`(?i)\b(karo|badlo|lagao|bharo|bhejo|check|replace|turn|hold|log it|collect|pannunga|use|don't|do not|only)\b`)
	urgentWord   = regexp.MustCompile(`(?i)\b(urgent|asap|abhi|jaldi|turant|immediately|now|seekiram|again|phir)\b`)
	addressWord  = regexp.MustCompile(`(?i)\b(bhai|madam|sir|anna|akka|ji|boss|bro)\b`)
)

func detectLang(text string) string {
	var deva, tamil, latin int
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Devanagari, r):
			deva++
		case unicode.Is(unicode.Tamil, r):
			tamil++
		case unicode.IsLetter(r) && r < 128:
			latin++
		}
	}
	switch {
	case deva > latin:
		return "hi"
	case tamil > latin:
		return "ta"
	case len(tanglishWord.FindAllString(text, -1)) >= 1:
		return "ta-en"
	case len(hinglishWord.FindAllString(text, -1)) >= 2:
		return "hi-en"
	}
	return "en"
}

func pct(n, of int) int {
	if of == 0 {
		return 0
	}
	return n * 100 / of
}

func topStats(m map[string]int, limit int) []store.StatCount {
	out := make([]store.StatCount, 0, len(m))
	for k, v := range m {
		out = append(out, store.StatCount{Key: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Key < out[j].Key
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// commMessages gathers everything people said or wrote: in-app messages, what they asked the assistant, and connected inbox threads.
func (s *Server) commMessages(ctx context.Context, people []store.Person) ([]commMsg, map[string]int) {
	sources := map[string]int{}
	var out []commMsg
	parse := func(ts string) time.Time {
		t, err := time.Parse(time.RFC3339, ts)
		if err != nil {
			t, _ = time.Parse(time.RFC3339Nano, ts)
		}
		return t
	}
	if msgs, err := s.Store.OrgMessages(ctx); err == nil {
		for _, m := range msgs {
			out = append(out, commMsg{ID: m.ID, From: m.From, To: m.To, Channel: "Switchboard " + m.Channel, Text: m.Text, Lang: or(m.Lang, detectLang(m.Text)), Index: m.IndexEN, ReplyTo: m.ReplyTo, At: parse(m.CreatedAt)})
			sources["Switchboard messages"]++
		}
	}
	if lines, err := s.Store.VoiceLinesBy(ctx); err == nil {
		for person, ls := range lines {
			for _, l := range ls {
				out = append(out, commMsg{From: person, Channel: "voice", Text: l.Text, Lang: or(l.Lang, detectLang(l.Text)), At: parse(l.CreatedAt)})
				sources["Asked Switchboard"]++
			}
		}
	}
	if items, err := s.Store.AllInboxItems(ctx); err == nil && !s.inboxHiddenFor(ctx) {
		for _, it := range items {
			if it.Source == "meetings" {
				continue
			}
			from := personBySender(people, it.Sender)
			if from == "" {
				continue
			}
			body := it.FullContent
			if body == "" {
				body = it.Summary
			}
			out = append(out, commMsg{ID: it.ID, From: from, Channel: it.Source, Text: it.Title + " " + body, Lang: detectLang(body), At: it.SourceTime})
			sources[it.Source]++
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, sources
}

func personBySender(people []store.Person, sender string) string {
	low := strings.ToLower(sender)
	if low == "" {
		return ""
	}
	for _, p := range people {
		if strings.Contains(low, strings.ToLower(p.Name)) {
			return p.ID
		}
	}
	for _, p := range people {
		first := strings.ToLower(strings.Fields(p.Name)[0])
		if len(first) > 3 && strings.Contains(low, first) {
			return p.ID
		}
	}
	return ""
}

func (s *Server) buildComms(ctx context.Context) (commsView, error) {
	people, err := s.Store.People(ctx)
	if err != nil {
		return commsView{}, err
	}
	msgs, sources := s.commMessages(ctx, people)
	keys := s.topicKeys(ctx)
	topicsOf := func(m commMsg) []string {
		hay := strings.ToLower(m.Text + " " + m.Index)
		var out []string
		seen := map[string]bool{}
		for _, k := range keys {
			lk := strings.ToLower(k)
			if lk != "" && !seen[lk] && strings.Contains(hay, lk) {
				seen[lk] = true
				out = append(out, k)
			}
		}
		return out
	}
	byID := map[string]commMsg{}
	for _, m := range msgs {
		if m.ID != "" {
			byID[m.ID] = m
		}
	}
	names := map[string]string{}
	for _, p := range people {
		names[p.ID] = p.Name
	}

	type pairKey struct{ a, b string }
	edges := map[pairKey]*commEdge{}
	expert := map[string]map[string]int{}
	view := commsView{Sources: sources, Profiles: []commProfile{}, Edges: []commEdge{}, Experts: []commExpert{}}
	recentMsgs, _ := s.Store.OrgMessages(ctx)

	for _, p := range people {
		pr := commProfile{ID: p.ID, Name: p.Name, Role: p.Role, Contacts: []commContact{}, Recent: []store.OrgMessage{}}
		channels, langs, topics := map[string]int{}, map[string]int{}, map[string]int{}
		contacts := map[string]*commContact{}
		contact := func(id string) *commContact {
			if c, ok := contacts[id]; ok {
				return c
			}
			c := &commContact{ID: id, Name: names[id]}
			contacts[id] = c
			return c
		}
		contactLangs := map[string]map[string]int{}
		var words, questions, instructs, urgent, written int
		var replyMins []int
		for _, m := range msgs {
			mine := m.From == p.ID
			if !mine && m.To != p.ID {
				continue
			}
			ts := topicsOf(m)
			if !mine {
				c := contact(m.From)
				c.Received++
				c.Topics = mergeTopics(c.Topics, ts)
				continue
			}
			pr.Messages++
			channels[m.Channel]++
			langs[m.Lang]++
			for _, t := range ts {
				topics[t]++
			}
			hour := m.At.In(ist).Hour()
			pr.Hours[hour]++
			if m.Channel != "voice" {
				written++
				words += len(strings.Fields(m.Text))
			}
			if questionWord.MatchString(m.Text) {
				questions++
			}
			if instructWord.MatchString(m.Text) {
				instructs++
			}
			if urgentWord.MatchString(m.Text) {
				urgent++
			}
			if m.To != "" {
				c := contact(m.To)
				c.Sent++
				c.Topics = mergeTopics(c.Topics, ts)
				if a := addressWord.FindString(m.Text); a != "" && c.Calls == "" {
					c.Calls = strings.ToLower(a)
				}
				if contactLangs[m.To] == nil {
					contactLangs[m.To] = map[string]int{}
				}
				contactLangs[m.To][m.Lang]++
				k := pairKey{m.From, m.To}
				if k.a > k.b {
					k = pairKey{k.b, k.a}
				}
				e := edges[k]
				if e == nil {
					e = &commEdge{A: k.a, B: k.b}
					edges[k] = e
				}
				e.Count++
				e.Topics = mergeTopics(e.Topics, ts)
			}
			if m.ReplyTo != "" {
				if q, ok := byID[m.ReplyTo]; ok && q.From != p.ID {
					replyMins = append(replyMins, int(m.At.Sub(q.At).Minutes()))
					for _, t := range mergeTopics(ts, topicsOf(q)) {
						if expert[t] == nil {
							expert[t] = map[string]int{}
						}
						expert[t][p.ID] += 2
					}
				}
			} else if m.Channel != "voice" {
				for _, t := range ts {
					if expert[t] == nil {
						expert[t] = map[string]int{}
					}
					expert[t][p.ID]++
				}
			}
		}
		total := pr.Messages
		pr.Channels, pr.Langs, pr.Topics = topStats(channels, 0), topStats(langs, 0), topStats(topics, 6)
		if written > 0 {
			pr.AvgWords = words / written
		}
		pr.Length = map[bool]string{true: "short and direct", false: "detailed"}[pr.AvgWords <= 14]
		if pr.AvgWords == 0 {
			pr.Length = ""
		}
		pr.Questions, pr.Instructs, pr.Urgent = pct(questions, total), pct(instructs, total), pct(urgent, total)
		pr.Shift = shiftOf(pr.Hours)
		if len(replyMins) > 0 {
			sort.Ints(replyMins)
			pr.ReplyMins = replyMins[len(replyMins)/2]
		}
		for id, c := range contacts {
			if l := topStats(contactLangs[id], 1); len(l) > 0 {
				c.Lang = l[0].Key
			}
			pr.Contacts = append(pr.Contacts, *c)
		}
		sort.Slice(pr.Contacts, func(i, j int) bool {
			ti, tj := pr.Contacts[i].Sent+pr.Contacts[i].Received, pr.Contacts[j].Sent+pr.Contacts[j].Received
			if ti != tj {
				return ti > tj
			}
			return pr.Contacts[i].ID < pr.Contacts[j].ID
		})
		for i := len(recentMsgs) - 1; i >= 0 && len(pr.Recent) < 4; i-- {
			if m := recentMsgs[i]; m.From == p.ID || m.To == p.ID {
				pr.Recent = append(pr.Recent, m)
			}
		}
		pr.Summary, pr.ReplyAdvice = describe(pr)
		view.Profiles = append(view.Profiles, pr)
	}
	for _, e := range edges {
		view.Edges = append(view.Edges, *e)
	}
	sort.Slice(view.Edges, func(i, j int) bool { return view.Edges[i].Count > view.Edges[j].Count })
	for topic, m := range expert {
		view.Experts = append(view.Experts, commExpert{Topic: topic, People: topStats(m, 3)})
	}
	sort.Slice(view.Experts, func(i, j int) bool {
		if view.Experts[i].People[0].Count != view.Experts[j].People[0].Count {
			return view.Experts[i].People[0].Count > view.Experts[j].People[0].Count
		}
		return view.Experts[i].Topic < view.Experts[j].Topic
	})
	return view, nil
}

func mergeTopics(a, b []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, t := range append(append([]string{}, a...), b...) {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

func shiftOf(h [24]int) string {
	var night, morning, evening int
	for i, n := range h {
		switch {
		case i >= 22 || i < 6:
			night += n
		case i < 14:
			morning += n
		default:
			evening += n
		}
	}
	switch {
	case night+morning+evening == 0:
		return ""
	case morning >= night && morning >= evening:
		return "day"
	case evening >= night:
		return "evening"
	}
	return "night"
}

// describe turns the numbers into what the assistant and a manager need to know.
func describe(p commProfile) (string, string) {
	if p.Messages == 0 {
		return "No messages yet; Switchboard learns as " + p.Name + " uses it.", ""
	}
	first := strings.Fields(p.Name)[0]
	var b strings.Builder
	if len(p.Langs) > 0 {
		fmt.Fprintf(&b, "%s writes mostly in %s (%d%%)", first, LangName(p.Langs[0].Key), pct(p.Langs[0].Count, p.Messages))
		if len(p.Langs) > 1 {
			fmt.Fprintf(&b, ", also %s", LangName(p.Langs[1].Key))
		}
	}
	if p.Length != "" {
		fmt.Fprintf(&b, ", in %s messages (about %d words)", p.Length, p.AvgWords)
	}
	if p.Shift != "" {
		fmt.Fprintf(&b, ", mostly on the %s shift", p.Shift)
	}
	b.WriteString(". ")
	switch {
	case p.Questions > p.Instructs:
		b.WriteString("Mostly asks questions. ")
	case p.Instructs > p.Questions:
		b.WriteString("Mostly gives instructions and decisions. ")
	}
	if p.ReplyMins > 0 {
		fmt.Fprintf(&b, "Replies in about %d min. ", p.ReplyMins)
	}
	var who []string
	for _, c := range p.Contacts {
		if len(who) == 3 || c.Sent+c.Received == 0 || c.Name == "" {
			break
		}
		s := c.Name
		if len(c.Topics) > 0 {
			s += " about " + strings.Join(c.Topics[:min(2, len(c.Topics))], ", ")
		}
		if c.Calls != "" {
			s += fmt.Sprintf(" (calls them %q)", c.Calls)
		}
		who = append(who, s)
	}
	if len(who) > 0 {
		b.WriteString("Talks most with " + strings.Join(who, "; ") + ".")
	}
	advice := ""
	if len(p.Langs) > 0 {
		advice = "Reply in " + LangName(p.Langs[0].Key)
		if p.Length == "short and direct" {
			advice += ", short, key fact first"
		} else if p.Length != "" {
			advice += ", with the reasoning"
		}
		advice += "."
	}
	return strings.TrimSpace(b.String()), advice
}

func (s *Server) handleComms(w http.ResponseWriter, r *http.Request) {
	s.seedField(r.Context())
	v, err := s.buildComms(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.writeJSON(w, http.StatusOK, v)
}

// POST /api/v1/voice/messages {from, to, text}: one person messages another inside Switchboard.
func (s *Server) handleSendOrgMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From    string `json:"from"`
		To      string `json:"to"`
		Text    string `json:"text"`
		ReplyTo string `json:"replyTo"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Text) == "" || body.From == "" {
		http.Error(w, "from and text are required", http.StatusBadRequest)
		return
	}
	m, err := s.Store.SendOrgMessage(r.Context(), s.packOrg(r.Context()), body.From, body.To, body.Text, detectLang(body.Text), "", body.ReplyTo)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.writeJSON(w, http.StatusOK, m)
}

func (s *Server) commsFor(ctx context.Context, person string) (commProfile, []commExpert, bool) {
	v, err := s.buildComms(ctx)
	if err != nil {
		return commProfile{}, nil, false
	}
	for _, p := range v.Profiles {
		if p.ID == person {
			return p, v.Experts, true
		}
	}
	return commProfile{}, v.Experts, false
}

func (s *Server) sendFromVoice(ctx context.Context, org, who string, a actionArgs) (store.OrgMessage, error) {
	people, _ := s.Store.People(ctx)
	from := personBySender(people, who)
	to := personBySender(people, a.To)
	if a.To != "" && to == "" {
		return store.OrgMessage{}, fmt.Errorf("no one called %q here", a.To)
	}
	return s.Store.SendOrgMessage(ctx, org, or(from, who), to, a.Notes, detectLang(a.Notes), a.Title, "")
}

// goToPeople names who actually answers questions on a topic in people's messages.
func (s *Server) goToPeople(ctx context.Context, topic string) []map[string]any {
	v, err := s.buildComms(ctx)
	if err != nil || strings.TrimSpace(topic) == "" {
		return nil
	}
	names := map[string]commProfile{}
	for _, p := range v.Profiles {
		names[p.ID] = p
	}
	low := strings.ToLower(topic)
	var out []map[string]any
	for _, e := range v.Experts {
		lt := strings.ToLower(e.Topic)
		if !strings.Contains(low, lt) && !strings.Contains(lt, low) {
			continue
		}
		for _, p := range e.People {
			out = append(out, map[string]any{"name": names[p.Key].Name, "role": names[p.Key].Role, "topic": e.Topic, "score": p.Count})
		}
	}
	return out
}
