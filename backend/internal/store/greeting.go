package store

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode"
)

/**
 * How the person opens a message to each recipient.
 *
 * A greeting is the first line of what they send: "Hi Lijesh Sir,", "Hi,", "Hi Senthil,". It differs
 * by recipient, and a model told to "write a greeting" gets it wrong again and again ("Hi Lijesh" for
 * someone they call "Lijesh Sir", a name for someone they greet with a bare "Hi"). So the form is
 * learned from what they actually send, per recipient address, and put in drafts by code, not left
 * to the model's memory.
 *
 * What is kept is the FORM of the greeting with the name of the person (that is what the greeting
 * is), never the message body. Sealed; the address is a blind index, not readable in the database.
 */

// Greeting is one way of opening a message, and how often it was used for one recipient.
type Greeting struct {
	Form   string    `json:"form"`
	Uses   int       `json:"uses"`
	LastAt time.Time `json:"lastAt"`
}

var greetingWords = map[string]bool{
	"hi": true, "hello": true, "hey": true, "dear": true, "hii": true, "namaste": true,
	"good morning": true, "good afternoon": true, "good evening": true,
}

var greetingStart = regexp.MustCompile(`(?i)^\s*(good\s+(?:morning|afternoon|evening)|hello|hey|hii?|dear|namaste)\b[\s,:-]*(.*)$`)

// ParseGreeting finds the greeting a message opens with, from its first non-empty line, and returns
// it as written without the closing comma or punctuation: "Hi Lijesh Sir", "Hi", "Good morning".
// ok is false when the message does not open with a greeting (a reply that starts with the answer).
func ParseGreeting(text string) (form string, ok bool) {
	line := ""
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		if t := strings.TrimSpace(l); t != "" {
			line = t
			break
		}
	}
	if line == "" || len(line) > 80 {
		return "", false
	}
	m := greetingStart.FindStringSubmatch(line)
	if m == nil {
		return "", false
	}
	lead, rest := strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
	// A greeting is short: the lead word and at most a few words of name, then the end of the line
	// (or a comma). "Hi, can you send the report" is "Hi" followed by a sentence, not a name.
	name := rest
	if i := strings.IndexAny(name, ",;:!"); i >= 0 {
		// "Hi Lijesh Sir, thanks" keeps what is before the comma; "Hi, thanks" keeps nothing.
		name = strings.TrimSpace(name[:i])
	} else if i := strings.IndexAny(name, ".?"); i >= 0 {
		name = strings.TrimSpace(name[:i])
	}
	name = strings.Trim(name, " ,.;:!-")
	words := strings.Fields(name)
	name = strings.Join(words, " ")
	if len(words) > 4 {
		// Too long to be a name: the line is a sentence that starts with "Hi".
		return "", false
	}
	for _, w := range words {
		r := []rune(w)
		if len(r) == 0 || !unicode.IsLetter(r[0]) {
			return "", false
		}
	}
	// "Hi all", "Hi team" are group greetings, not a person's: kept, they are still a form.
	form = normaliseLead(lead)
	if name != "" {
		form += " " + name
	}
	return form, true
}

func normaliseLead(lead string) string {
	l := strings.ToLower(lead)
	switch {
	case l == "hi" || l == "hii":
		return "Hi"
	case l == "hello":
		return "Hello"
	case l == "hey":
		return "Hey"
	case l == "dear":
		return "Dear"
	case l == "namaste":
		return "Namaste"
	}
	// Good morning / afternoon / evening: capitalise the first word only.
	return strings.ToUpper(l[:1]) + l[1:]
}

// RememberGreeting counts one use of a greeting form for a recipient, once per message. It says
// whether it counted: false for a message already read, so callers can report what is new.
func (s *Store) RememberGreeting(ctx context.Context, owner, recipient, form, messageID string) (counted bool, err error) {
	recipient = strings.ToLower(strings.TrimSpace(recipient))
	form = strings.TrimSpace(form)
	if recipient == "" || form == "" {
		return false, nil
	}
	if messageID != "" {
		res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO greeting_seen (owner, message) VALUES (?, ?)`, owner, blindIndex(recipient+"|"+messageID))
		if err != nil {
			return false, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return false, nil
		}
	}
	// The form is sealed (random each time), so a use is found by reading this recipient's forms.
	rows, err := s.db.QueryContext(ctx, `SELECT form, uses FROM recipient_greetings WHERE owner = ? AND recipient = ?`, owner, blindIndex(recipient))
	if err != nil {
		return false, err
	}
	type row struct {
		sealed string
		uses   int
	}
	var have []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.sealed, &r.uses); err != nil {
			rows.Close()
			return false, err
		}
		have = append(have, r)
	}
	rows.Close()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, r := range have {
		if strings.EqualFold(open(r.sealed), form) {
			_, err := s.db.ExecContext(ctx, `UPDATE recipient_greetings SET uses = uses + 1, last_at = ?, form = ? WHERE owner = ? AND recipient = ? AND form = ?`,
				now, seal(form), owner, blindIndex(recipient), r.sealed)
			return err == nil, err
		}
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO recipient_greetings (owner, recipient, form, uses, last_at) VALUES (?, ?, ?, 1, ?)`, owner, blindIndex(recipient), seal(form), now)
	return err == nil, err
}

// GreetingsFor returns the forms used for a recipient, most used first (the newest breaks a tie).
func (s *Store) GreetingsFor(ctx context.Context, owner, recipient string) ([]Greeting, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT form, uses, last_at FROM recipient_greetings WHERE owner = ? AND recipient = ?`, owner, blindIndex(strings.ToLower(strings.TrimSpace(recipient))))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Greeting{}
	for rows.Next() {
		var g Greeting
		var form, at string
		if err := rows.Scan(&form, &g.Uses, &at); err != nil {
			return nil, err
		}
		g.Form = open(form)
		g.LastAt, _ = time.Parse(time.RFC3339Nano, at)
		out = append(out, g)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && (out[j].Uses > out[j-1].Uses || (out[j].Uses == out[j-1].Uses && out[j].LastAt.After(out[j-1].LastAt))); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, rows.Err()
}

// ChosenGreeting is the form to use for a recipient, and whether to trust it: the most used form,
// when it has been used at least twice and is not outweighed. One use is a hint, not a habit.
func ChosenGreeting(g []Greeting) (form string, ok bool) {
	if len(g) == 0 {
		return "", false
	}
	top := g[0]
	if top.Uses < 2 {
		return "", false
	}
	total := 0
	for _, x := range g {
		total += x.Uses
	}
	// The top form must be most of what was used (so a person greeted two ways stays undecided).
	if top.Uses*2 <= total {
		return "", false
	}
	return top.Form, true
}

// ForgetGreetings removes everything learned about one recipient, or everything when recipient is "".
func (s *Store) ForgetGreetings(ctx context.Context, owner, recipient string) error {
	if recipient == "" {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM recipient_greetings WHERE owner = ?`, owner); err != nil {
			return err
		}
		_, err := s.db.ExecContext(ctx, `DELETE FROM greeting_seen WHERE owner = ?`, owner)
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM recipient_greetings WHERE owner = ? AND recipient = ?`, owner, blindIndex(strings.ToLower(strings.TrimSpace(recipient))))
	return err
}
