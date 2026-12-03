package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

/**
 * Custom actions: a saved way of answering a kind of message, run from the
 * message's action buttons. "Document pendency" = reply all, add Simon in
 * To, Dhoorjati and Sarath in Cc, and ask Simon to check and respond.
 *
 * Running one only fills the composer; nothing is sent until the person
 * presses Send (or approves the tool's send).
 *
 * The same table keeps what the person did by hand (state "observed": a reply
 * or forward that added people), so that the third time the same people are
 * added the app can offer to save it as an action. A suggestion that was
 * saved or dismissed ("dismissed" row with its sig) is not offered again.
 */
type InboxCustomAction struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Mode: reply (reply all, plus the people below) or forward.
	Mode  string   `json:"mode"`
	AddTo []string `json:"addTo,omitempty"`
	AddCc []string `json:"addCc,omitempty"`
	// Text goes in the message; with Generate it is the instruction a draft
	// is written from instead ("ask Simon to check and respond").
	Text     string `json:"text,omitempty"`
	Generate bool   `json:"generate,omitempty"`
	// Keywords: the action is offered on messages that mention any of them.
	// None = only in the actions menu.
	Keywords  []string  `json:"keywords,omitempty"`
	Uses      int       `json:"uses"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// InboxActionObservation is one reply or forward that added people.
type InboxActionObservation struct {
	ItemID string   `json:"itemId"`
	Mode   string   `json:"mode"`
	AddTo  []string `json:"addTo"`
	AddCc  []string `json:"addCc"`
	Text   string   `json:"text,omitempty"`
	Title  string   `json:"title,omitempty"`
	// Words: the message's words, kept to pick keywords for the suggestion.
	Words []string  `json:"words,omitempty"`
	At    time.Time `json:"at"`
}

// InboxActionSuggestion: the same people added SuggestAfter times or more.
type InboxActionSuggestion struct {
	Sig      string   `json:"sig"`
	Count    int      `json:"count"`
	Name     string   `json:"name"`
	Mode     string   `json:"mode"`
	AddTo    []string `json:"addTo,omitempty"`
	AddCc    []string `json:"addCc,omitempty"`
	Text     string   `json:"text,omitempty"`
	Keywords []string `json:"keywords,omitempty"`
	Titles   []string `json:"titles,omitempty"`
}

// SuggestAfter: how many times the same thing is done before it is offered.
const SuggestAfter = 3

// ActionSig names a recipients pattern: mode, and who was added in To and Cc.
func ActionSig(mode string, to, cc []string) string {
	norm := func(l []string) string {
		out := make([]string, 0, len(l))
		for _, a := range l {
			if a = AddrOf(a); a != "" {
				out = append(out, a)
			}
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	return mode + "|to:" + norm(to) + "|cc:" + norm(cc)
}

// AddrOf is the bare lower-case address in "Simon <simon@equal.in>".
func AddrOf(a string) string {
	a = strings.TrimSpace(a)
	if i := strings.LastIndex(a, "<"); i >= 0 {
		if j := strings.Index(a[i:], ">"); j > 0 {
			a = a[i+1 : i+j]
		}
	}
	return strings.ToLower(strings.TrimSpace(a))
}

// CleanCustomAction checks and tidies an action before it is saved.
func CleanCustomAction(a *InboxCustomAction) error {
	a.Name = strings.TrimSpace(a.Name)
	if a.Name == "" || len(a.Name) > 60 {
		return errors.New("Give the action a short name.")
	}
	if a.Mode == "" {
		a.Mode = "reply"
	}
	if a.Mode != "reply" && a.Mode != "forward" {
		return errors.New("An action replies or forwards.")
	}
	clean := func(l []string) ([]string, error) {
		out := []string{}
		seen := map[string]bool{}
		for _, x := range l {
			for _, p := range strings.FieldsFunc(x, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
				p = strings.TrimSpace(p)
				if p == "" {
					continue
				}
				addr := AddrOf(p)
				if !strings.Contains(addr, "@") || strings.ContainsAny(addr, " \t") {
					return nil, errors.New("Not an email address: " + p)
				}
				if !seen[addr] {
					seen[addr] = true
					out = append(out, p)
				}
			}
		}
		return out, nil
	}
	var err error
	if a.AddTo, err = clean(a.AddTo); err != nil {
		return err
	}
	if a.AddCc, err = clean(a.AddCc); err != nil {
		return err
	}
	if len(a.AddTo)+len(a.AddCc) > 30 {
		return errors.New("Too many people.")
	}
	if a.Mode == "forward" && len(a.AddTo)+len(a.AddCc) == 0 {
		return errors.New("Say who to forward to.")
	}
	a.Text = strings.TrimSpace(a.Text)
	if len(a.Text) > 8000 {
		return errors.New("The message is too long.")
	}
	if a.Generate && a.Text == "" {
		return errors.New("Say what the draft should say.")
	}
	kw := []string{}
	for _, k := range a.Keywords {
		for _, p := range strings.Split(k, ",") {
			if p = strings.ToLower(strings.TrimSpace(p)); p != "" && len(p) <= 80 && len(kw) < 20 {
				kw = append(kw, p)
			}
		}
	}
	a.Keywords = kw
	return nil
}

// InboxCustomActions lists the saved actions, most used first.
func (s *Store) InboxCustomActions(ctx context.Context) ([]InboxCustomAction, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, spec, uses, created_at, updated_at FROM inbox_actions WHERE state = 'active'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InboxCustomAction{}
	for rows.Next() {
		var id, spec, c, u string
		var uses int
		if err := rows.Scan(&id, &spec, &uses, &c, &u); err != nil {
			return nil, err
		}
		var a InboxCustomAction
		if json.Unmarshal([]byte(open(spec)), &a) != nil {
			continue
		}
		a.ID, a.Uses = id, uses
		a.CreatedAt, _ = time.Parse(time.RFC3339Nano, c)
		a.UpdatedAt, _ = time.Parse(time.RFC3339Nano, u)
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Uses != out[j].Uses {
			return out[i].Uses > out[j].Uses
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, rows.Err()
}

// InboxCustomAction reads one saved action.
func (s *Store) InboxCustomAction(ctx context.Context, id string) (*InboxCustomAction, error) {
	all, err := s.InboxCustomActions(ctx)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].ID == id {
			return &all[i], nil
		}
	}
	return nil, sql.ErrNoRows
}

// SaveInboxCustomAction adds (no id) or updates an action. The spec is sealed.
func (s *Store) SaveInboxCustomAction(ctx context.Context, a InboxCustomAction) (*InboxCustomAction, error) {
	if err := CleanCustomAction(&a); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	a.UpdatedAt = now
	sig := ActionSig(a.Mode, a.AddTo, a.AddCc)
	if a.ID == "" {
		all, err := s.InboxCustomActions(ctx)
		if err != nil {
			return nil, err
		}
		if len(all) >= 100 {
			return nil, errors.New("Keep at most 100 actions.")
		}
		for _, o := range all {
			if strings.EqualFold(o.Name, a.Name) {
				return nil, errors.New("There is already an action called " + o.Name + ".")
			}
		}
		a.ID, a.CreatedAt, a.Uses = uuid.NewString(), now, 0
		spec, _ := json.Marshal(a)
		_, err = s.db.ExecContext(ctx, `INSERT INTO inbox_actions (id, state, sig, spec, uses, created_at, updated_at) VALUES (?, 'active', ?, ?, 0, ?, ?)`,
			a.ID, sig, seal(string(spec)), now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
		if err != nil {
			return nil, err
		}
		return &a, nil
	}
	old, err := s.InboxCustomAction(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	a.CreatedAt, a.Uses = old.CreatedAt, old.Uses
	spec, _ := json.Marshal(a)
	_, err = s.db.ExecContext(ctx, `UPDATE inbox_actions SET sig = ?, spec = ?, updated_at = ? WHERE id = ? AND state = 'active'`,
		sig, seal(string(spec)), now.Format(time.RFC3339Nano), a.ID)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// DeleteInboxCustomAction removes an action, and the repeats that led to it:
// doing the same thing three more times offers it again. (Not a dismissal,
// which would hide that suggestion for good.)
func (s *Store) DeleteInboxCustomAction(ctx context.Context, id string) error {
	var sig string
	if err := s.db.QueryRowContext(ctx, `SELECT sig FROM inbox_actions WHERE id = ? AND state = 'active'`, id).Scan(&sig); err != nil {
		return sql.ErrNoRows
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM inbox_actions WHERE id = ?`, id); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM inbox_actions WHERE state = 'observed' AND sig = ?`, sig)
	return err
}

// UsedInboxCustomAction counts a run that was sent.
func (s *Store) UsedInboxCustomAction(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE inbox_actions SET uses = uses + 1 WHERE id = ? AND state = 'active'`, id)
	return err
}

// DismissInboxActionSuggestion: "not now" on a suggestion; it is not offered again.
func (s *Store) DismissInboxActionSuggestion(ctx context.Context, sig string) error {
	if sig == "" {
		return errors.New("no suggestion")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, `INSERT INTO inbox_actions (id, state, sig, spec, uses, created_at, updated_at) VALUES (?, 'dismissed', ?, '{}', 0, ?, ?)`,
		uuid.NewString(), sig, now, now)
	return err
}

// ObserveInboxAction keeps a reply or forward that added people. Only the
// last 10 of each pattern are kept.
func (s *Store) ObserveInboxAction(ctx context.Context, o InboxActionObservation) error {
	if len(o.AddTo)+len(o.AddCc) == 0 || (o.Mode != "reply" && o.Mode != "forward") {
		return nil
	}
	if o.At.IsZero() {
		o.At = time.Now()
	}
	o.Text = truncateText(o.Text, 4000)
	o.Title = truncateText(o.Title, 300)
	if len(o.Words) > 400 {
		o.Words = o.Words[:400]
	}
	sig := ActionSig(o.Mode, o.AddTo, o.AddCc)
	spec, _ := json.Marshal(o)
	at := o.At.UTC().Format(time.RFC3339Nano)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO inbox_actions (id, state, sig, spec, uses, created_at, updated_at) VALUES (?, 'observed', ?, ?, 0, ?, ?)`,
		uuid.NewString(), sig, seal(string(spec)), at, at); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM inbox_actions WHERE state = 'observed' AND sig = ? AND id NOT IN
		(SELECT id FROM inbox_actions WHERE state = 'observed' AND sig = ? ORDER BY created_at DESC LIMIT 10)`, sig, sig)
	return err
}

// InboxActionSuggestions: patterns done SuggestAfter times or more (on
// different messages) that are not saved or dismissed yet. common, when
// given, says how many messages a word appears in (to prefer specific words
// as keywords).
func (s *Store) InboxActionSuggestions(ctx context.Context, common func(word string) int) ([]InboxActionSuggestion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT state, sig, spec FROM inbox_actions ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	closed := map[string]bool{}
	obs := map[string][]InboxActionObservation{}
	var order []string
	for rows.Next() {
		var state, sig, spec string
		if err := rows.Scan(&state, &sig, &spec); err != nil {
			return nil, err
		}
		if state != "observed" {
			closed[sig] = true
			continue
		}
		var o InboxActionObservation
		if json.Unmarshal([]byte(open(spec)), &o) != nil {
			continue
		}
		if _, ok := obs[sig]; !ok {
			order = append(order, sig)
		}
		obs[sig] = append(obs[sig], o)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []InboxActionSuggestion{}
	for _, sig := range order {
		if closed[sig] {
			continue
		}
		list := obs[sig]
		items := map[string]bool{}
		var titles []string
		for _, o := range list {
			if !items[o.ItemID] {
				items[o.ItemID] = true
				if o.Title != "" && len(titles) < 5 {
					titles = append(titles, o.Title)
				}
			}
		}
		if len(items) < SuggestAfter {
			continue
		}
		last := list[0]
		sg := InboxActionSuggestion{Sig: sig, Count: len(items), Mode: last.Mode, AddTo: last.AddTo, AddCc: last.AddCc, Text: last.Text, Titles: titles}
		sg.Keywords = sharedWords(list, common)
		sg.Name = suggestName(sg)
		out = append(out, sg)
	}
	return out, nil
}

// MessageWords is the distinct lower-case words of a message worth matching
// on (letters, 4+ long, not common English or mail boilerplate).
func MessageWords(text string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !(r >= 'a' && r <= 'z')
	}) {
		if len(w) < 4 || len(w) > 30 || stopWords[w] || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
		if len(out) >= 400 {
			break
		}
	}
	return out
}

// sharedWords: up to 3 words every observed message has, the least common
// in the Inbox first.
func sharedWords(list []InboxActionObservation, common func(string) int) []string {
	count := map[string]int{}
	byItem := map[string]bool{}
	n := 0
	for _, o := range list {
		if byItem[o.ItemID] {
			continue
		}
		byItem[o.ItemID] = true
		n++
		seen := map[string]bool{}
		for _, w := range o.Words {
			if !seen[w] {
				seen[w] = true
				count[w]++
			}
		}
	}
	var words []string
	for w, c := range count {
		if c == n {
			words = append(words, w)
		}
	}
	sort.Slice(words, func(i, j int) bool {
		if common != nil {
			ci, cj := common(words[i]), common(words[j])
			if ci != cj {
				return ci < cj
			}
		}
		return words[i] < words[j]
	})
	if len(words) > 3 {
		words = words[:3]
	}
	return words
}

func suggestName(sg InboxActionSuggestion) string {
	if len(sg.Keywords) > 0 {
		k := sg.Keywords[0]
		return strings.ToUpper(k[:1]) + k[1:]
	}
	who := append(append([]string{}, sg.AddTo...), sg.AddCc...)
	if len(who) == 0 {
		return "My action"
	}
	name := AddrOf(who[0])
	if i := strings.Index(name, "@"); i > 0 {
		name = name[:i]
	}
	if name != "" {
		name = strings.ToUpper(name[:1]) + name[1:]
	}
	verb := "Add "
	if sg.Mode == "forward" {
		verb = "Forward to "
	}
	return verb + name
}

var stopWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`that this with from have will your been were they them their there what when where which while would could should
		about after again also another because before being below between both does doing down during each further here into just more most other
		over same some such than then these those through under until very only once dear regards thanks thank please kindly hello team
		best sent mail email wrote message subject date classification internal confidential cheers note find attached attachment
		https http www com html mailto image png jpg gif cid reply forward forwarded original mon tue wed thu fri sat sun
		jan feb mar apr may jun jul aug sep sept oct nov dec monday tuesday wednesday thursday friday saturday sunday
		great day today tomorrow time like know need want help check below above following mentioned same mobile phone`) {
		m[w] = true
	}
	return m
}()
