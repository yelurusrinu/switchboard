package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Which routine, if any, takes an inbox item (an email, a Slack or Teams message, a GitHub notification, a ticket).
 *
 * A routine says what mail it is for with a group, a description in words, or both. Each is a FILTER: a mail has
 * to pass every one that is set. The group is checked in code. The description needs reading, so when more than
 * a plain group match is in question the mail goes to a matcher with the routines that passed the filters, and the
 * answer is ONE of them or NONE. Never two: two agents drafting two replies to one mail is noise.
 *
 * Cost is the reason for the shape:
 *   - the decision is made ONCE per mail and kept (routine_matches), however often the mail is looked at;
 *   - no model is asked when nothing could match, or when one group-only routine is the only candidate;
 *   - the matcher is Jev (TypeSafe's classifier: about 0.4 s and 0.00004 USD for a mail) when its key is there,
 *     and Claude otherwise (JCM_ROUTINE_MATCHER=claude or jev forces one); at most routineMatchPerSweep a sweep;
 *   - unsure means NONE: a wrong match starts an agent, a missed one costs nothing.
 *
 * Privacy: only mail on accounts where AI is allowed is ever looked at, and the matcher sees the sender, the
 * subject and the first 1500 characters, nothing else. Jev is a third party (TypeSafe); Claude is what triage uses.
 */

const (
	routineMatchPerSweep = 20
	routineMatchExcerpt  = 1500
	// jevMinConfidence: below this the answer is NONE.
	jevMinConfidence = 0.6
)

// jevAPI is TypeSafe's endpoint; tests point it at a local server.
var jevAPI = "https://api.typesafe.ai/v1/systemone"

// mailText is what the matcher is shown of one mail.
type mailText struct {
	ID, Sender, Subject, Body string
}

func (m mailText) state() string {
	b := m.Body
	if len(b) > routineMatchExcerpt {
		b = truncateString(b, routineMatchExcerpt)
	}
	return "From: " + m.Sender + "\nSubject: " + m.Subject + "\n\n" + b
}

// routineMatcher decides one mail against its candidates: a routine id, or "" for none, with a short reason.
// A field so tests can say what the model decided.
var routineMatcher = matchWithModel

// whatItIsFor is how a routine is put to the matcher: its description, else its group.
func whatItIsFor(r store.Routine) string {
	base := whatItIsForBase(r)
	if len(r.Notes) == 0 {
		return base
	}
	// What it learned from "wrong": said as plainly as the description, after it.
	return base + ". Not for: " + strings.Join(r.Notes, "; ") + "."
}

func whatItIsForBase(r store.Routine) string {
	where := ""
	if r.Space != "" {
		where = "filed under " + r.Space + ifThen(r.Issue != "", " > "+r.Issue)
	}
	if r.Match != "" {
		where = strings.TrimSpace(where + pick(where != "", ", ", "") + "matching " + r.Match)
	}
	switch {
	case r.Description != "" && where != "":
		return r.Description + " (" + where + ")"
	case r.Description != "":
		return r.Description
	default:
		return "Anything " + where
	}
}

// described is anything a mail can be matched to by what it says it is for: a routine, or a group.
type described struct {
	ID, For string
}

func routinesAsDescribed(cands []store.Routine) []described {
	out := make([]described, 0, len(cands))
	for _, r := range cands {
		out = append(out, described{ID: r.ID, For: whatItIsFor(r)})
	}
	return out
}

func matchWithModel(ctx context.Context, m mailText, cands []store.Routine) (string, string, error) {
	return matchDescribed(ctx, m, routinesAsDescribed(cands), "routine")
}

// matchDescribed picks ONE of the candidates or none, by Jev when its key is there and by Claude otherwise
// (JCM_ROUTINE_MATCHER=claude|jev forces one). `noun` is only the word the question uses ("routine", "group").
func matchDescribed(ctx context.Context, m mailText, cands []described, noun string) (string, string, error) {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("JCM_ROUTINE_MATCHER")))
	if mode != "claude" {
		if key := jevKey(); key != "" {
			id, why, err := jevPick(ctx, key, m, cands, noun)
			if err == nil || mode == "jev" {
				return id, why, err
			}
		} else if mode == "jev" {
			return "", "", errors.New("no TypeSafe key for Jev")
		}
	}
	return claudePick(ctx, m, cands, noun)
}

var jevKeyRE = regexp.MustCompile(`TYPESAFE_API_KEY\s*=\s*["']?([^"'\s]+)`)

// jevKey is the TypeSafe key from the environment, jcode's env file, or the keychain; "" when none.
func jevKey() string {
	if k := strings.TrimSpace(os.Getenv("TYPESAFE_API_KEY")); k != "" {
		return k
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, p := range []string{filepath.Join(home, "Library", "Application Support", "jcode", "typesafe.env"), filepath.Join(home, ".config", "jcode", "typesafe.env")} {
			if b, err := os.ReadFile(p); err == nil {
				if m := jevKeyRE.FindSubmatch(b); m != nil {
					return string(m[1])
				}
			}
		}
	}
	if out, err := exec.Command("security", "find-generic-password", "-s", "TYPESAFE_API_KEY", "-w").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

func matchWithJev(ctx context.Context, key string, m mailText, cands []store.Routine) (string, string, error) {
	return jevPick(ctx, key, m, routinesAsDescribed(cands), "routine")
}

func jevPick(ctx context.Context, key string, m mailText, cands []described, noun string) (string, string, error) {
	criteria := map[string]string{"none": "None of the " + noun + "s clearly fits this message"}
	ids := map[string]string{}
	for i, r := range cands {
		k := fmt.Sprintf("r%d", i+1)
		criteria[k] = r.For
		ids[k] = r.ID
	}
	body, _ := json.Marshal(map[string]any{
		"state": m.state(),
		"model": "jev-latest",
		"questions": map[string]any{"routine": map[string]any{
			"type":         "choice",
			"instructions": "Which " + noun + ", if any, is this message for? Choose a " + noun + " only when the message clearly fits what that " + noun + " is for. If it is not clear, or it fits none, choose none.",
			"criteria":     criteria,
		}},
	})
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, jevAPI, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("Jev answered HTTP %d", res.StatusCode)
	}
	var out struct {
		Answers struct {
			Routine struct {
				Choice     string  `json:"choice"`
				Confidence float64 `json:"confidence"`
			} `json:"routine"`
		} `json:"answers"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", "", err
	}
	a := out.Answers.Routine
	id, ok := ids[a.Choice]
	if !ok || a.Confidence < jevMinConfidence {
		return "", fmt.Sprintf("none (Jev: %s, confidence %.2f)", a.Choice, a.Confidence), nil
	}
	return id, fmt.Sprintf("Jev, confidence %.2f", a.Confidence), nil
}

func matchWithClaude(ctx context.Context, m mailText, cands []store.Routine) (string, string, error) {
	return claudePick(ctx, m, routinesAsDescribed(cands), "routine")
}

func claudePick(ctx context.Context, m mailText, cands []described, noun string) (string, string, error) {
	var b strings.Builder
	b.WriteString("You route one message (an email, Slack or Teams message, GitHub notification or ticket) to at most ONE " + noun + ". Choose a " + noun + " only when the message clearly fits what it is for; if it is not clear or fits none, answer none.\n\n" + strings.ToUpper(noun[:1]) + noun[1:] + "s (id: what it is for):\n")
	for _, r := range cands {
		b.WriteString("- " + r.ID + ": " + truncateString(r.For, 900) + "\n")
	}
	b.WriteString("\nThe message:\n" + m.state() + "\n\nAnswer with ONLY JSON: {\"routine\":\"<id or none>\",\"reason\":\"<a few words>\"}")
	callCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	run, err := runAssistant(callCtx, "", b.String())
	if err != nil {
		return "", "", err
	}
	text := run.Text
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return "", "none (no answer)", nil
	}
	var ans struct {
		Routine string `json:"routine"`
		Reason  string `json:"reason"`
	}
	if json.Unmarshal([]byte(text[start:end+1]), &ans) != nil {
		return "", "none (unreadable answer)", nil
	}
	for _, r := range cands {
		if r.ID == strings.TrimSpace(ans.Routine) {
			return r.ID, "Claude: " + truncateString(ans.Reason, 200), nil
		}
	}
	return "", "none (Claude: " + truncateString(ans.Reason, 200) + ")", nil
}

// routineCandidate is whether a routine may take a mail at all: the filters that need no reading. It is enabled,
// the mail waits on you, AI is allowed for its account, it arrived after the routine was made, and it is filed
// where the routine's group (and sub-group) says, when one is set.
func routineCandidate(r store.Routine, m routineMail) bool {
	if !r.Enabled || !m.Pending {
		return false
	}
	// A model reads the message only for a routine that hands it to an agent or is chosen by what the message is
	// about, so AI must be allowed there. A plain filter-and-action routine (mute this sender) needs no AI.
	if (!isDirect(r) || r.Description != "") && !m.AIAllowed {
		return false
	}
	made, err := time.Parse(time.RFC3339Nano, r.CreatedAt)
	if err != nil || !m.Created.After(made) {
		return false
	}
	if r.Space != "" && (m.Space != r.Space || (r.Issue != "" && m.Issue != r.Issue)) {
		return false
	}
	return passesFilter(r.Match, m.Item)
}

// passesFilter is whether a message satisfies a routine's filter, in the search box's language. No filter: it does.
// A filter that cannot be read, or a message not known: it does not (a routine never acts on a guess).
func passesFilter(match string, it *store.InboxItem) bool {
	match = strings.TrimSpace(match)
	if match == "" {
		return true
	}
	if it == nil {
		return false
	}
	q := inbox.ParseQuery(match)
	return !q.Empty() && !q.Unfinished() && q.Match(*it, time.Now())
}

// candidatesFor lists the routines that may take a mail, in a stable order (oldest routine first).
func candidatesFor(routines []store.Routine, m routineMail) []store.Routine {
	var out []store.Routine
	for _, r := range routines {
		if routineCandidate(r, m) {
			out = append(out, r)
		}
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].CreatedAt < out[j-1].CreatedAt; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// decideMail makes the one decision for a mail: which routine, or none. ok is false when it could not be made
// now (the matcher failed): nothing is kept and it is asked again next time.
func (s *Server) decideMail(ctx context.Context, m routineMail, routines []store.Routine, it *store.InboxItem) (store.RoutineMatch, bool) {
	cands := candidatesFor(routines, m)
	d := store.RoutineMatch{ItemID: m.ID}
	switch {
	case len(cands) == 0:
		return d, false // nothing could take it: no decision kept (a routine made or resumed later may)
	case len(cands) == 1 && cands[0].Description == "":
		d.RoutineID, d.Matcher, d.Reason = cands[0].ID, "group", pick(cands[0].Match != "" && cands[0].Space == "", "Matches "+cands[0].Match, "Filed under "+cands[0].Space)
	default:
		body := it.FullContent
		if body == "" {
			body = it.Summary
		}
		id, why, err := routineMatcher(ctx, mailText{ID: m.ID, Sender: it.Sender, Subject: it.Title, Body: body}, cands)
		if err != nil {
			s.Log.Warn("routine matching failed", "item", m.ID, "error", err)
			return d, false
		}
		d.RoutineID, d.Reason, d.Matcher = id, why, "model"
	}
	if err := s.Store.PutRoutineMatch(ctx, d); err != nil {
		return d, false
	}
	return d, true
}

// pick is a ternary for strings: a when c, else b.
func pick(c bool, a, b string) string {
	if c {
		return a
	}
	return b
}
