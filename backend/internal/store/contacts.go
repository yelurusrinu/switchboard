package store

import (
	"context"
	"math"
	"net/mail"
	"regexp"
	"sort"
	"strings"
	"time"
)

/**
 * Contacts: every address seen in synced mail, for To/Cc autocomplete. Kept
 * on this machine (the Manager's database), never sent anywhere. Each sync
 * reads the From/To/Cc lines of the threads it stored; addresses you wrote
 * to rank first, then the most recent and most frequent.
 */
type Contact struct {
	Email    string    `json:"email"`
	Name     string    `json:"name,omitempty"`
	Seen     int       `json:"seen"`
	SentTo   int       `json:"sentTo"`
	LastSeen time.Time `json:"lastSeen"`
}

var headerLine = regexp.MustCompile(`(?m)^(From|To|Cc): (.+)$`)

// Robots and lists are not people you would write to.
var noReply = regexp.MustCompile(`(?i)(^|[._+-])(no-?reply|do-?not-?reply|donotreply|notifications?|mailer-daemon|bounce[s]?|postmaster)([._+-]|@)`)

// contactsIn reads the addresses in a thread's text: who it is from and to,
// with "sent" for those on messages from me.
func contactsIn(content string, me map[string]bool) (seen map[string]string, sentTo map[string]bool) {
	seen, sentTo = map[string]string{}, map[string]bool{}
	fromMe := false
	for _, m := range headerLine.FindAllStringSubmatch(content, -1) {
		list, err := mail.ParseAddressList(strings.TrimSpace(m[2]))
		if err != nil {
			// One bad address must not lose the rest: try each part.
			for _, part := range strings.Split(m[2], ",") {
				if a, err := mail.ParseAddress(strings.TrimSpace(part)); err == nil {
					list = append(list, a)
				}
			}
		}
		if m[1] == "From" {
			fromMe = len(list) == 1 && me[strings.ToLower(list[0].Address)]
		}
		for _, a := range list {
			e := strings.ToLower(strings.TrimSpace(a.Address))
			if e == "" || !strings.Contains(e, "@") || me[e] || noReply.MatchString(e) {
				continue
			}
			name := strings.Trim(strings.TrimSpace(a.Name), `"'`)
			if name == "" || strings.EqualFold(name, e) {
				name = seen[e]
			}
			seen[e] = name
			if fromMe && m[1] != "From" {
				sentTo[e] = true
			}
		}
	}
	return seen, sentTo
}

// LearnContacts records the addresses in these items (mine excluded).
func (s *Store) LearnContacts(ctx context.Context, source string, items []InboxItem, mine []string) error {
	me := map[string]bool{}
	for _, m := range mine {
		me[strings.ToLower(strings.TrimSpace(m))] = true
	}
	type agg struct {
		name   string
		seen   int
		sentTo int
		last   time.Time
	}
	all := map[string]*agg{}
	for _, it := range items {
		if it.FullContent == "" {
			continue
		}
		seen, sent := contactsIn(it.FullContent, me)
		for e, name := range seen {
			a := all[e]
			if a == nil {
				a = &agg{}
				all[e] = a
			}
			a.seen++
			if sent[e] {
				a.sentTo++
			}
			if name != "" && (a.name == "" || it.SourceTime.After(a.last)) {
				a.name = name
			}
			if it.SourceTime.After(a.last) {
				a.last = it.SourceTime
			}
		}
	}
	if len(all) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Counts are per thread, kept as the highest seen (a re-sync of the same
	// threads does not inflate them); the name and time follow the latest.
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO contacts (email, name, seen, sent_to, last_seen, source) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(email) DO UPDATE SET
			name = CASE WHEN excluded.name != '' AND excluded.last_seen >= contacts.last_seen THEN excluded.name WHEN contacts.name = '' THEN excluded.name ELSE contacts.name END,
			seen = MAX(contacts.seen, excluded.seen),
			sent_to = MAX(contacts.sent_to, excluded.sent_to),
			last_seen = MAX(contacts.last_seen, excluded.last_seen)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for e, a := range all {
		if _, err := stmt.ExecContext(ctx, e, a.name, a.seen, a.sentTo, a.last.UTC().Format(time.RFC3339), source); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SearchContacts finds contacts whose address or name starts a word with q
// (or contains it), best first; at most limit.
func (s *Store) SearchContacts(ctx context.Context, q string, limit int) ([]Contact, error) {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return []Contact{}, nil
	}
	like := "%" + strings.NewReplacer(`%`, `\%`, `_`, `\_`).Replace(q) + "%"
	rows, err := s.db.QueryContext(ctx, `SELECT email, name, seen, sent_to, last_seen FROM contacts
		WHERE email LIKE ? ESCAPE '\' OR lower(name) LIKE ? ESCAPE '\' LIMIT 400`, like, like)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Contact
	for rows.Next() {
		var c Contact
		var last string
		if err := rows.Scan(&c.Email, &c.Name, &c.Seen, &c.SentTo, &last); err != nil {
			return nil, err
		}
		c.LastSeen, _ = time.Parse(time.RFC3339, last)
		out = append(out, c)
	}
	score := func(c Contact) float64 {
		sc := 0.0
		name := strings.ToLower(c.Name)
		switch {
		case strings.HasPrefix(c.Email, q) || strings.HasPrefix(name, q):
			sc += 1000
		case strings.Contains(" "+name, " "+q) || strings.Contains(c.Email, "."+q) || strings.Contains(c.Email, "@"+q):
			sc += 500
		}
		// Writing to someone says more than being copied with them: a list
		// you are on a hundred times ranks below a person you answer.
		sc += float64(min(c.SentTo, 25)) * 30
		sc += math.Log2(1+float64(c.Seen)) * 15
		if !c.LastSeen.IsZero() {
			days := time.Since(c.LastSeen).Hours() / 24
			sc += max(0, 120-days)
		}
		return sc
	}
	sort.SliceStable(out, func(i, j int) bool { return score(out[i]) > score(out[j]) })
	if len(out) > limit {
		out = out[:limit]
	}
	if out == nil {
		out = []Contact{}
	}
	return out, rows.Err()
}

// ContactCount is how many addresses are known.
func (s *Store) ContactCount(ctx context.Context) int {
	var n int
	_ = s.db.QueryRowContext(ctx, `SELECT count(*) FROM contacts`).Scan(&n)
	return n
}

// AddDirectoryContacts adds people from an address book (Outlook's people
// and contacts): known to you, so they rank as if seen, below people you
// wrote to. An existing name is kept; a missing one is filled.
func (s *Store) AddDirectoryContacts(ctx context.Context, source string, people [][2]string) error {
	if len(people) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO contacts (email, name, seen, sent_to, last_seen, source) VALUES (?, ?, 1, 0, '', ?)
		ON CONFLICT(email) DO UPDATE SET name = CASE WHEN contacts.name = '' THEN excluded.name ELSE contacts.name END, seen = MAX(contacts.seen, 1)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, p := range people {
		e := strings.ToLower(strings.TrimSpace(p[1]))
		if e == "" || noReply.MatchString(e) {
			continue
		}
		if _, err := stmt.ExecContext(ctx, e, strings.TrimSpace(p[0]), source); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ContactSeen is how many messages came from (or went to) an address, and
// how many you sent to it; zero for a stranger.
func (s *Store) ContactSeen(ctx context.Context, email string) (seen, sentTo int) {
	_ = s.db.QueryRowContext(ctx, `SELECT seen, sent_to FROM contacts WHERE email = ?`, strings.ToLower(strings.TrimSpace(email))).Scan(&seen, &sentTo)
	return seen, sentTo
}

// KnownDomains: the domains of people you have written to, most written-to first.
func (s *Store) KnownDomains(ctx context.Context, limit int) []string {
	rows, err := s.db.QueryContext(ctx, `SELECT substr(email, instr(email, '@') + 1) AS d, sum(sent_to) AS n FROM contacts WHERE sent_to > 0 GROUP BY d ORDER BY n DESC LIMIT ?`, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d string
		var n int
		if rows.Scan(&d, &n) == nil {
			out = append(out, d)
		}
	}
	return out
}
