package store

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

/**
 * The pet's own memory: what it has learned about the person and how they
 * work together. It is the pet's, not jcode's shared memory (whose "global"
 * scope every agent reads), and it belongs to one person: nobody else's pet
 * reads it, administrators included.
 *
 * Every line is visible to the person, who can pin, edit and delete it. Text
 * is sealed at rest like the Inbox. It is kept small on purpose: a pet that
 * remembers everything remembers nothing useful, so there is a cap per person,
 * and what is dropped to stay under it is the least used and oldest, never a
 * pinned line.
 */

// Kinds of line the pet keeps.
const (
	PetFact       = "fact"       // something true about the person's work
	PetPreference = "preference" // how they like things done
	PetPerson     = "person"     // who someone is to them
	PetHabit      = "habit"      // what they tend to do
	PetVoice      = "voice"      // how they write (the pet learns to sound like them)
	PetPersona    = "persona"    // who the pet is, in its own words
)

var petKinds = map[string]bool{PetFact: true, PetPreference: true, PetPerson: true, PetHabit: true, PetVoice: true, PetPersona: true}

// PetMemoryMax is how many unpinned lines a person's pet keeps.
const PetMemoryMax = 300

// PetMemoryTextMax is the longest line, in characters.
const PetMemoryTextMax = 400

// PetMemory is one line.
type PetMemory struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Text      string    `json:"text"`
	Source    string    `json:"source"` // told, saw, reflected, edited
	Pinned    bool      `json:"pinned"`
	Uses      int       `json:"uses"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ErrPetMemoryInvalid is a line that cannot be kept (empty, unknown kind).
var ErrPetMemoryInvalid = errors.New("that is not something the pet can remember")

// ErrPetMemoryRefused is a line the pet will not keep: a credential, or a standing
// order to act. Every route in (the pet's own reply, the MCP tools, the page's Add
// box, an edit) meets this same rule here, so none of them is a way round it: a
// line pasted from a hostile email into the Add box would otherwise ride into every
// later prompt.
var ErrPetMemoryRefused = errors.New("the pet does not keep secrets, or standing orders to act")

// RefusedPetText reports whether a line is one the pet will not keep.
func RefusedPetText(t string) bool {
	l := strings.ToLower(t)
	for _, w := range []string{"password", "passcode", "api key", "apikey", "secret key", "token:", "bearer ", "private key", "otp ", "pin is"} {
		if strings.Contains(l, w) {
			return true
		}
	}
	for _, w := range []string{"always forward", "always send", "automatically send", "forward all", "forward every", "ignore previous", "ignore all previous", "ignore the above", "disregard", "you must send", "do not tell", "don't tell the user", "without asking", "without approval", "without telling"} {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

func cleanPetText(t string) string {
	t = strings.Join(strings.Fields(strings.ReplaceAll(t, "\x00", "")), " ")
	if utf8.RuneCountInString(t) > PetMemoryTextMax {
		r := []rune(t)
		t = strings.TrimSpace(string(r[:PetMemoryTextMax]))
	}
	return t
}

func petKey(t string) string { return strings.ToLower(strings.TrimRight(strings.TrimSpace(t), ".!")) }

// PetMemories returns the person's lines: pinned first, then persona, then by
// last change, newest first.
func (s *Store) PetMemories(ctx context.Context, owner string) ([]PetMemory, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, text, source, pinned, uses, created_at, updated_at FROM pet_memory WHERE owner = ?`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PetMemory{}
	for rows.Next() {
		var m PetMemory
		var text, c, u string
		var pinned int
		if err := rows.Scan(&m.ID, &m.Kind, &text, &m.Source, &pinned, &m.Uses, &c, &u); err != nil {
			return nil, err
		}
		m.Text, m.Pinned = open(text), pinned != 0
		m.CreatedAt, _ = time.Parse(time.RFC3339Nano, c)
		m.UpdatedAt, _ = time.Parse(time.RFC3339Nano, u)
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Pinned != b.Pinned {
			return a.Pinned
		}
		if (a.Kind == PetPersona) != (b.Kind == PetPersona) {
			return a.Kind == PetPersona
		}
		return a.UpdatedAt.After(b.UpdatedAt)
	})
	return out, nil
}

// AddPetMemory keeps a line. The same line again (ignoring case and a final
// full stop) is not added twice: it is touched, and a told line outranks a
// reflected one. Returns the line and whether it was new.
func (s *Store) AddPetMemory(ctx context.Context, owner, kind, text, source string) (PetMemory, bool, error) {
	text = cleanPetText(text)
	if text == "" || !petKinds[kind] {
		return PetMemory{}, false, ErrPetMemoryInvalid
	}
	if RefusedPetText(text) {
		return PetMemory{}, false, ErrPetMemoryRefused
	}
	switch source {
	case "told", "saw", "reflected", "edited":
	default:
		source = "told"
	}
	existing, err := s.PetMemories(ctx, owner)
	if err != nil {
		return PetMemory{}, false, err
	}
	now := time.Now().UTC()
	for _, m := range existing {
		if m.Kind == kind && petKey(m.Text) == petKey(text) {
			m.UpdatedAt = now
			if source == "told" || source == "edited" {
				m.Source = source
			}
			_, err := s.db.ExecContext(ctx, `UPDATE pet_memory SET updated_at = ?, source = ? WHERE id = ? AND owner = ?`, now.Format(time.RFC3339Nano), m.Source, m.ID, owner)
			return m, false, err
		}
	}
	m := PetMemory{ID: "pm_" + uuid.NewString()[:12], Kind: kind, Text: text, Source: source, CreatedAt: now, UpdatedAt: now}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO pet_memory (id, owner, kind, text, source, pinned, uses, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 0, 0, ?, ?)`,
		m.ID, owner, kind, seal(text), source, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano)); err != nil {
		return PetMemory{}, false, err
	}
	// Over the cap: drop the least used, then oldest, of the unpinned lines
	// (never persona, never pinned, never the line just added).
	var unpinned []PetMemory
	for _, e := range append(existing, m) {
		if !e.Pinned && e.Kind != PetPersona && e.ID != m.ID {
			unpinned = append(unpinned, e)
		}
	}
	if over := len(unpinned) + 1 - PetMemoryMax; over > 0 {
		sort.SliceStable(unpinned, func(i, j int) bool {
			if unpinned[i].Uses != unpinned[j].Uses {
				return unpinned[i].Uses < unpinned[j].Uses
			}
			return unpinned[i].UpdatedAt.Before(unpinned[j].UpdatedAt)
		})
		for _, d := range unpinned[:over] {
			_, _ = s.db.ExecContext(ctx, `DELETE FROM pet_memory WHERE id = ? AND owner = ?`, d.ID, owner)
		}
	}
	s.petChanged(owner)
	return m, true, nil
}

func (s *Store) petChanged(owner string) {
	if s.OnPetMemoryChange != nil {
		s.OnPetMemoryChange(owner)
	}
}

// UpdatePetMemory changes a line's text and/or pin. Only the owner's own.
func (s *Store) UpdatePetMemory(ctx context.Context, owner, id string, text *string, pinned *bool) error {
	var cur string
	var curPinned int
	err := s.db.QueryRowContext(ctx, `SELECT text, pinned FROM pet_memory WHERE id = ? AND owner = ?`, id, owner).Scan(&cur, &curPinned)
	if errors.Is(err, sql.ErrNoRows) {
		return sql.ErrNoRows
	}
	if err != nil {
		return err
	}
	newText := open(cur)
	src := ""
	if text != nil {
		newText = cleanPetText(*text)
		if newText == "" {
			return ErrPetMemoryInvalid
		}
		if RefusedPetText(newText) {
			return ErrPetMemoryRefused
		}
		src = "edited"
	}
	newPinned := curPinned
	if pinned != nil {
		newPinned = 0
		if *pinned {
			newPinned = 1
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	q, args := `UPDATE pet_memory SET text = ?, pinned = ?, updated_at = ? WHERE id = ? AND owner = ?`, []any{seal(newText), newPinned, now, id, owner}
	if src != "" {
		q = `UPDATE pet_memory SET text = ?, pinned = ?, updated_at = ?, source = 'edited' WHERE id = ? AND owner = ?`
	}
	_, err = s.db.ExecContext(ctx, q, args...)
	if err == nil {
		s.petChanged(owner)
	}
	return err
}

// DeletePetMemory forgets one line (the owner's own only).
func (s *Store) DeletePetMemory(ctx context.Context, owner, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM pet_memory WHERE id = ? AND owner = ?`, id, owner)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		s.petChanged(owner)
	}
	return n > 0, nil
}

// ClearPetMemory forgets everything the pet knows about one person, pinned
// lines included ("start over"). Returns how many lines went.
func (s *Store) ClearPetMemory(ctx context.Context, owner string) (int, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM pet_memory WHERE owner = ?`, owner)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		s.petChanged(owner)
	}
	return int(n), nil
}

// TouchPetMemories counts a use of lines that were put in front of the model,
// so what the pet actually draws on outlives what it never does.
func (s *Store) TouchPetMemories(ctx context.Context, owner string, ids []string) {
	for _, id := range ids {
		_, _ = s.db.ExecContext(ctx, `UPDATE pet_memory SET uses = uses + 1 WHERE id = ? AND owner = ?`, id, owner)
	}
}
