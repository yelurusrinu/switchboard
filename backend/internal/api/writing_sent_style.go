package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Learning how the person writes from what they SEND.
 *
 * Reads a sample of recent Sent mail (Gmail), takes only the part the person wrote (the quoted
 * trail below "On ... wrote:" is cut away, so other people's words are never mistaken for theirs),
 * leaves out anyone on the Writing exclusion list and accounts with AI off, and asks the model for
 * habits: length, tone, openings and sign-offs, formality, structure.
 *
 * It only PROPOSES: the habits come back as suggested rules, and nothing is saved until the person
 * accepts one (POST /inbox/style, the same place a rule from an edit goes). No message text is
 * stored, and none is sent anywhere but to the model, in the one request, and only the sampled
 * excerpts of what they wrote.
 *
 *   POST /api/v1/writing/style-from-sent {conn}  -> {read, rules:[{text, source}]}
 */

const (
	styleSampleMax = 40  // sent messages read for one run
	styleExcerpt   = 700 // characters of each message the model sees
)

var quotedTrail = regexp.MustCompile(`(?m)^(On .{5,200} wrote:|-{2,} ?Original Message ?-{2,}|From: .{3,200}\n?Sent: |>+ ?)`)

// ownWords is the part of a sent message the person wrote: the quoted trail and signature
// separators removed, whitespace tidied, cut to n characters.
func ownWords(text string, n int) string {
	if loc := quotedTrail.FindStringIndex(text); loc != nil {
		text = text[:loc[0]]
	}
	text = strings.TrimSpace(text)
	if i := strings.Index(text, "\n-- \n"); i >= 0 {
		text = text[:i]
	}
	return truncateString(strings.TrimSpace(text), n)
}

// sampleOwnWords takes up to max excerpts of what the person wrote, skipping empty ones, excluded
// recipients and messages with no words of their own.
func (s *Server) sampleOwnWords(ctx context.Context, src sentSource, max int) ([]string, int, error) {
	exclude := s.writingExclude(ctx)
	var out []string
	read := 0
	page := ""
	for len(out) < max && read < 4*max {
		msgs, next, err := src(ctx, page)
		if err != nil {
			if len(out) > 0 {
				break
			}
			return nil, read, err
		}
		for _, m := range msgs {
			read++
			if key := recipientOf([]string{m.To, m.Cc}); key != "" && excludedKey(exclude, key) {
				continue
			}
			if w := ownWords(m.Text, styleExcerpt); len(w) >= 20 {
				out = append(out, w)
			}
			if len(out) >= max {
				break
			}
		}
		if next == "" || len(msgs) == 0 {
			break
		}
		page = next
	}
	return out, read, nil
}

// proposeStyle asks the model for habits worth keeping, as rules written for future drafts.
func (s *Server) proposeStyle(ctx context.Context, samples []string) ([]styleRule, error) {
	var b strings.Builder
	b.WriteString(`You are learning how one person writes email, from messages they SENT. Read the excerpts (their own words only) and find habits worth keeping: typical length, tone, formality, how they open and close, how they structure a reply, words or phrases they favour or avoid.

Only habits that show up in several messages. Ignore one-off facts, names, dates and anything private. Never quote a message. Write each habit as a short instruction for future drafts (for example "Keep replies under four lines" or "Sign off with Thanks, B"). At most 6.

Reply with JSON only: {"rules": ["...", "..."]}

`)
	for i, w := range samples {
		fmt.Fprintf(&b, "--- message %d ---\n%s\n", i+1, w)
	}
	run, err := runAssistant(ctx, "", b.String())
	if err != nil {
		return nil, err
	}
	text := run.Text
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return nil, nil
	}
	var raw struct {
		Rules []string `json:"rules"`
	}
	if json.Unmarshal([]byte(text[start:end+1]), &raw) != nil {
		return nil, nil
	}
	have := s.styleRules(ctx)
	var out []styleRule
	for _, r := range raw.Rules {
		r = strings.TrimSpace(r)
		if r == "" || len(r) > 300 || store.RefusedPetText(r) || len(out) >= 6 {
			continue
		}
		dup := false
		for _, e := range have {
			if strings.EqualFold(normSpace(e.Text), normSpace(r)) {
				dup = true
			}
		}
		for _, e := range out {
			if strings.EqualFold(normSpace(e.Text), normSpace(r)) {
				dup = true
			}
		}
		if !dup {
			out = append(out, styleRule{Text: r, At: time.Now().UTC().Format(time.RFC3339)})
		}
	}
	return out, nil
}

// POST /api/v1/writing/style-from-sent {conn}
func (s *Server) handleWritingStyleFromSent(w http.ResponseWriter, r *http.Request) {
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
	if s.Inbox == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"read": 0, "rules": []styleRule{}})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()
	samples, read, err := s.sampleOwnWords(ctx, s.gmailSentSource(conn), styleSampleMax)
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not read your sent mail: "+err.Error(), err)
		return
	}
	rules := []styleRule{}
	if len(samples) >= 5 {
		got, err := s.proposeStyle(ctx, samples)
		if err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "The model could not be reached: "+err.Error(), err)
			return
		}
		if got != nil {
			rules = got
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"read": read, "used": len(samples), "rules": rules})
}
