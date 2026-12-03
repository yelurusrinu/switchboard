package api

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Greetings that follow the recipient.
 *
 * The person opens a message differently for different people: "Hi Lijesh Sir", a bare "Hi", "Hi
 * Senthil" for a long name. Drafts kept getting it wrong, and each fix was a rule the model had to
 * remember. So:
 *
 *   - LEARN: every email they send (and a one-time read of their Sent mail) has its opening line read
 *     against who it went to. Only the greeting's form is kept (store/greeting.go), never the body.
 *   - USE: when a draft is for a recipient with a settled habit, the draft's first line is set to that
 *     greeting IN CODE after the model has written it (and the prompt says so too, so the rest reads
 *     right). A model's memory is not trusted with this.
 *   - EXCLUDE: people, domains and accounts listed in Preferences → Writing are not learned from, and
 *     are not shaped by what was learned.
 *
 * A habit needs at least two uses and most of the uses (store.ChosenGreeting). Until then nothing is
 * changed: no guess is better than a wrong one.
 */

const writingExcludePref = "writing.exclude"

// writingExclude is the list in Preferences: an address ("a@b.in"), a domain ("@hdfc.bank.in" or
// "hdfc.bank.in"), or a name fragment, all matched in lower case.
func (s *Server) writingExclude(ctx context.Context) []string {
	v, ok, _ := s.Store.Preference(ctx, writingExcludePref)
	var out []string
	if ok {
		_ = json.Unmarshal([]byte(v), &out)
	}
	return out
}

// excluded is whether a recipient (an address) is on the list.
func excluded(list []string, addr string) bool {
	a := strings.ToLower(strings.TrimSpace(addr))
	if a == "" {
		return false
	}
	for _, e := range list {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		switch {
		case strings.Contains(e, "@") && !strings.HasPrefix(e, "@"):
			if a == e {
				return true
			}
		default:
			d := strings.TrimPrefix(e, "@")
			if strings.HasSuffix(a, "@"+d) || strings.HasSuffix(a, "."+d) && strings.Contains(a, "@") {
				return true
			}
		}
	}
	return false
}

var addrRE = regexp.MustCompile(`[A-Za-z0-9._%+'-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)

// firstAddr is the first email address in a header value ("Name <a@b.in>, c@d.in").
func firstAddr(raw string) string {
	return strings.ToLower(addrRE.FindString(raw))
}

// seenKey identifies a sent message for "already read": who it went to, the day, and how it starts.
// It is the same whether the message is learned from live (as it is sent) or later from the Sent
// folder, so it is never counted twice, and it does not depend on an id the send does not return.
func seenKey(addr, text string, when time.Time) string {
	n := strings.Join(strings.Fields(text), " ")
	if len(n) > 200 {
		n = n[:200]
	}
	return when.UTC().Format("2006-01-02") + "|" + n
}

// learnGreeting reads the opening line of something the person sent and remembers it for who it
// went to: one person, or the group of people (the same set, in any order). A message to too many
// people, one with an excluded person in it, one with no greeting, or one already read: nothing is kept.
func (s *Server) learnGreeting(ctx context.Context, owner string, to []string, text string, when time.Time) bool {
	addr := recipientOf(to)
	if addr == "" || excludedKey(s.writingExclude(ctx), addr) {
		return false
	}
	form, ok := store.ParseGreeting(text)
	if !ok {
		return false
	}
	counted, err := s.Store.RememberGreeting(ctx, owner, addr, form, seenKey(addr, text, when))
	return err == nil && counted
}

const writingPinsPref = "writing.pins"

// writingPins are the greetings the person set by hand for a recipient: they win over what was
// learned, because history can be mixed (greeted three ways, once each) and they know which they mean.
func (s *Server) writingPins(ctx context.Context) map[string]string {
	v, ok, _ := s.Store.Preference(ctx, writingPinsPref)
	out := map[string]string{}
	if ok {
		_ = json.Unmarshal([]byte(v), &out)
	}
	return out
}

// greetingFor is the greeting to use for who a message goes to (recipientOf's key: a person, or a
// group): the one set by hand, else a settled habit. Nothing when any person in it is excluded.
func (s *Server) greetingFor(ctx context.Context, owner, key string) (string, bool) {
	key = strings.ToLower(strings.TrimSpace(key))
	if key == "" || excludedKey(s.writingExclude(ctx), key) {
		return "", false
	}
	addr := key
	if f, ok := s.writingPins(ctx)[addr]; ok && f != "" {
		return f, true
	}
	g, err := s.Store.GreetingsFor(ctx, owner, addr)
	if err != nil {
		return "", false
	}
	return store.ChosenGreeting(g)
}

// applyGreeting sets the draft's opening line to the habit. A draft that opens with a greeting has
// that line replaced (its trailing comma kept); one that does not, is left alone (a reply that starts
// with the answer is the model's choice, and so is one they said to write without a greeting).
func applyGreeting(draft, form string) string {
	if form == "" {
		return draft
	}
	lines := strings.Split(draft, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		if cur, ok := store.ParseGreeting(t); ok {
			// Keep what follows the greeting on the same line (a sentence after the comma), and the comma.
			rest := strings.TrimSpace(strings.TrimPrefix(t, cur))
			rest = strings.TrimLeft(rest, " ")
			switch {
			case rest == "" || rest == ",":
				lines[i] = form + ","
			case strings.HasPrefix(rest, ","):
				lines[i] = form + rest
			default:
				lines[i] = form + "," + " " + strings.TrimLeft(rest, ", ")
			}
			return strings.Join(lines, "\n")
		}
		return draft
	}
	return draft
}

// withRecipientGreeting sets the opening line of a reply to the greeting for who it goes to (a person,
// or the same group of people), when there is a habit. recipients says who the reply goes to; if it cannot (the plan failed),
// the text is left exactly as it was.
func (s *Server) withRecipientGreeting(ctx context.Context, text string, recipients func() ([]string, error)) string {
	to, err := recipients()
	if err != nil {
		return text
	}
	if g, ok := s.greetingFor(ctx, petOwner(userFrom(ctx)), recipientOf(to)); ok {
		return applyGreeting(text, g)
	}
	return text
}

// greetingNote is the line that goes in a drafting prompt so the rest of the message reads right.
func greetingNote(form string) string {
	if form == "" {
		return ""
	}
	return "\nThe user opens messages to this person with exactly \"" + form + ",\" (they have done so before). Start with that line and do not change it."
}

// groupMax is the most people a message can go to and still count as a group with a usual opening:
// a mailing to forty people is not a habit.
const groupMax = 8

// recipientOf is WHO a message goes to, as one key: the address for one person, or the addresses
// sorted and joined with "," for a group of people, so the same set of people in any order is the same
// key ("a@x.in,b@x.in"). "" when there is nobody, or too many to be a group. Each entry may itself hold
// several addresses ("a@x.in, b@x.in", as typed in a To box), so addresses are counted, not entries.
// Callers pass everyone it goes to (To and Cc), since a reply goes to the whole set.
func recipientOf(to []string) string {
	seen := map[string]bool{}
	var found []string
	for _, t := range to {
		for _, a := range addrRE.FindAllString(t, -1) {
			a = strings.ToLower(a)
			if !seen[a] {
				seen[a] = true
				found = append(found, a)
			}
		}
	}
	if len(found) == 0 || len(found) > groupMax {
		return ""
	}
	sort.Strings(found)
	return strings.Join(found, ",")
}

// excludedKey is whether any one person in a recipient key is on the exclude list: a group that has
// one excluded person in it is left alone, whole.
func excludedKey(list []string, key string) bool {
	for _, a := range strings.Split(key, ",") {
		if excluded(list, a) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- HTTP

// GET /api/v1/writing/exclude -> {items}; PUT {items}
func (s *Server) handleWritingExcludeGet(w http.ResponseWriter, r *http.Request) {
	l := s.writingExclude(r.Context())
	if l == nil {
		l = []string{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": l})
}

func (s *Server) handleWritingExcludePut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Items []string `json:"items"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	clean := []string{}
	seen := map[string]bool{}
	for _, it := range body.Items {
		it = strings.ToLower(strings.TrimSpace(it))
		if it == "" || len(it) > 200 || seen[it] {
			continue
		}
		seen[it] = true
		clean = append(clean, it)
		if len(clean) >= 200 {
			break
		}
	}
	b, _ := json.Marshal(clean)
	if err := s.Store.SetPreference(r.Context(), writingExcludePref, string(b)); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save the list.", err)
		return
	}
	// Anyone newly excluded is also forgotten: leaving them out of learning means what is already
	// known about them goes too.
	for _, it := range clean {
		if strings.Contains(it, "@") && !strings.HasPrefix(it, "@") {
			_ = s.Store.ForgetGreetings(r.Context(), petOwner(userFrom(r.Context())), it)
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": clean})
}

// PUT /api/v1/writing/greetings/pin {to, form}: always open with this form for this person. An empty
// form removes it. The form must look like a greeting ("Hi Lijesh Sir", "Hi"), so a pin cannot carry
// an instruction into every draft.
func (s *Server) handleWritingPin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To   string `json:"to"`
		Form string `json:"form"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	to := recipientOf([]string{body.To})
	if to == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say which address.", nil)
		return
	}
	pins := s.writingPins(r.Context())
	form := strings.TrimSpace(body.Form)
	if form == "" {
		delete(pins, to)
	} else {
		parsed, ok := store.ParseGreeting(form)
		if !ok || !strings.EqualFold(parsed, strings.Trim(form, " ,")) {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That does not look like a greeting. Write how you open, for example Hi Lijesh Sir.", nil)
			return
		}
		pins[to] = parsed
	}
	if len(pins) > 500 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Too many people set by hand.", nil)
		return
	}
	b, _ := json.Marshal(pins)
	if err := s.Store.SetPreference(r.Context(), writingPinsPref, string(b)); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save that.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"to": to, "pinned": pins[to]})
}

// GET /api/v1/writing/greetings?to=a@b.in -> {greetings: [...], chosen}
func (s *Server) handleWritingGreetings(w http.ResponseWriter, r *http.Request) {
	// One address, or several for a group (the same people in any order are the same group).
	to := recipientOf(r.URL.Query()["to"])
	if to == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say which address.", nil)
		return
	}
	owner := petOwner(userFrom(r.Context()))
	g, _ := s.Store.GreetingsFor(r.Context(), owner, to)
	chosen, ok := store.ChosenGreeting(g)
	pinned := s.writingPins(r.Context())[to]
	if pinned != "" {
		chosen, ok = pinned, true
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"greetings": g, "chosen": chosen, "settled": ok, "pinned": pinned, "excluded": excludedKey(s.writingExclude(r.Context()), to), "who": to})
}

// DELETE /api/v1/writing/greetings?to=a@b.in (or no "to": everything)
func (s *Server) handleWritingGreetingsForget(w http.ResponseWriter, r *http.Request) {
	to := recipientOf(r.URL.Query()["to"])
	if err := s.Store.ForgetGreetings(r.Context(), petOwner(userFrom(r.Context())), to); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not forget that.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// backfillMax is how many sent messages one backfill reads.
const backfillMax = 400

// POST /api/v1/writing/learn-sent {conn}: read recent Sent mail once, keeping only each opening
// line's form against its recipient. Reads at most backfillMax messages, skips excluded recipients
// and messages already read, and never stores a body.
func (s *Server) handleWritingLearnSent(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		Conn string `json:"conn"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	conn := strings.TrimSpace(body.Conn)
	if conn == "" {
		conn = "gmail"
	}
	if !strings.HasPrefix(conn, "gmail") {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Reading sent mail is for Gmail accounts for now.", nil)
		return
	}
	if s.Store.InboxSettingsFor(r.Context(), conn).NoAI {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, noAIMessage, nil)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()
	owner := petOwner(userFrom(r.Context()))
	res, err := s.backfillGreetings(ctx, owner, conn)
	if err != nil && res.Read == 0 {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not read your sent mail: "+err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, res)
}

// backfillResult says what a backfill did.
type backfillResult struct {
	Read    int `json:"read"`
	Learned int `json:"learned"`
	Skipped int `json:"skipped"`
	// People is how many different people or groups were learned about.
	People int `json:"people"`
}

// sentMessage is what the backfill needs from one sent message.
type sentMessage struct {
	ID, To, Cc, Text string
	At               time.Time
}

// sentSource reads recent sent messages, newest first, in pages; a test supplies its own.
type sentSource func(ctx context.Context, page string) (msgs []sentMessage, next string, err error)

func (s *Server) backfillGreetings(ctx context.Context, owner, conn string) (backfillResult, error) {
	if s.Inbox == nil {
		return backfillResult{}, nil
	}
	return s.backfillFrom(ctx, owner, s.gmailSentSource(conn))
}

func (s *Server) backfillFrom(ctx context.Context, owner string, src sentSource) (backfillResult, error) {
	var res backfillResult
	people := map[string]bool{}
	page := ""
	for res.Read < backfillMax {
		msgs, next, err := src(ctx, page)
		if err != nil {
			return res, err
		}
		for _, m := range msgs {
			if res.Read >= backfillMax {
				break
			}
			res.Read++
			// Everyone the message went to (To and Cc): a reply-all is one group, whatever its To alone says.
			key := recipientOf([]string{m.To, m.Cc})
			if s.learnGreeting(ctx, owner, []string{m.To, m.Cc}, m.Text, m.At) {
				res.Learned++
				people[key] = true
			} else {
				res.Skipped++
			}
		}
		if next == "" || len(msgs) == 0 {
			break
		}
		page = next
	}
	res.People = len(people)
	return res, nil
}

// gmailSentSource lists the Sent folder's threads and reads each one's full messages, yielding only
// the ones the person sent (labelled SENT, not drafts).
func (s *Server) gmailSentSource(conn string) sentSource {
	return func(ctx context.Context, page string) ([]sentMessage, string, error) {
		pg, err := s.Inbox.MailboxList(ctx, conn, "SENT", page)
		if err != nil {
			return nil, "", err
		}
		var out []sentMessage
		for _, it := range pg.Items {
			msgs, err := s.Inbox.GmailThread(ctx, it.ID)
			if err != nil {
				continue
			}
			for _, m := range msgs {
				if !m.Sent || m.Draft {
					continue
				}
				at, _ := time.Parse(time.RFC3339, m.Date)
				out = append(out, sentMessage{ID: m.ID, To: m.To, Cc: m.Cc, Text: m.Text, At: at})
			}
		}
		return out, pg.Next, nil
	}
}

var _ = inbox.GmailFullMessage{}
