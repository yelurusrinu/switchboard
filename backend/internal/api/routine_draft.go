package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

/**
 * "Create" a routine from a message: what to put in the two text boxes.
 *
 * A routine is for a KIND of message, so what it starts from must be about the kind and never this message: no person's
 * name, no id, no number. The boxes used to be filled with the triage one-liner (names and RH ids and all) and one fixed
 * sentence for what to do. Now a model reads the message and writes both:
 *
 *   - "the message is about": a short generic line, the system or sender type and what it raises, with variants joined
 *     by "or" ("HDFC: Equal checks not triggered, or checks pending, or a concealment error");
 *   - "what it should do": the steps for that kind of message, as a short list, written for an agent that will be handed
 *     a message of this kind later (extract what it needs from the message, check, investigate, fix if it is ours, and
 *     draft a reply for review).
 *
 * Whatever the model writes is passed through a plain scrubber, because "no ids" must not depend on the model obeying:
 * emails, anything with a run of digits in it, and parenthesised asides are removed from the description. When the model
 * cannot be asked (AI off for the account, or it fails) the fallback is the same scrubber over the subject, and a
 * general set of steps, and the page says so.
 */

var (
	idLike     = regexp.MustCompile(`\b[A-Za-z]*\d{3,}[A-Za-z0-9\-]*\b`)
	emailLike  = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	parenAside = regexp.MustCompile(`\s*\([^)]*\)`)
	longDigits = regexp.MustCompile(`\b\d[\d,./\-]{3,}\b`)
	// What a removal leaves behind: "for ," "and ." a preposition or conjunction with nothing after it.
	dangling = regexp.MustCompile(`(?i)\b(for|and|or|to|of|from|on|by|with|about|due|re|fwd?|fw)\b\s*([,.;:/]|$)`)
	// A "for"/"and" left stranded where its id was removed ("Ticket for and pending" -> "Ticket pending").
	strandedLink = regexp.MustCompile(`(?i)\b(for|and|or|to|of|from|on|by|with|about)\s+(and|or|for|to|of|from|on|by|with|about)\b`)
	// A date or a number left as slashes or dashes after its digits went.
	strayPunct = regexp.MustCompile(`\s+[/\-]+(\s|$)`)
	// "#" or "INV-" left with its number gone.
	strayMark = regexp.MustCompile(`(?:#|\b[A-Za-z]{2,5}-)(?:\s|$|[,.;:])`)
)

// genericDescription removes what only fits one message from a "the message is about" line: emails, ids and numbers,
// and parenthesised asides (where a person's name usually goes), then the leftovers of those removals. A name written in
// plain words cannot be told from any other word by a pattern: that is the model's job (it is told not to), and this only
// guarantees the part a pattern CAN guarantee.
func genericDescription(s string) string {
	// One line about a KIND: keep the first sentence only, cut BEFORE anything is removed, so that a removed id at the
	// end of a clause cannot make the next sentence run on ("checks not triggered for . Asks the team").
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", " ")), " ")
	if i := firstSentenceEnd(s); i > 0 {
		s = s[:i]
	}
	s = emailLike.ReplaceAllString(s, "")
	s = parenAside.ReplaceAllString(s, "")
	// Numbers with their separators first ("45,000", "12/11/2026"), so the id pattern cannot take half of one.
	s = longDigits.ReplaceAllString(s, "")
	s = idLike.ReplaceAllString(s, "")
	s = strayMark.ReplaceAllStringFunc(s, func(m string) string {
		return strings.TrimLeft(m[len(m)-1:], "#abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-")
	})
	s = strayPunct.ReplaceAllString(s, " ")
	s = tidyLine(s)
	// A clause that ended in a removed id loses its dangling "for"/"and", repeatedly.
	for i := 0; i < 4; i++ {
		n := dangling.ReplaceAllString(s, "$2")
		// Two linking words in a row mean something between them was removed: keep the second ("for and pending" -> "pending" via and).
		n = strandedLink.ReplaceAllString(n, "$2")
		n = tidyLine(n)
		if n == s {
			break
		}
		s = n
	}
	return strings.Trim(tidyLine(s), " .")
}

// firstSentenceEnd is where the first sentence stops: a full stop, a space and a capital, after at least a few words.
// An abbreviation does not end it ("Rs. 5", "No. 3", "Dr. Rao", "e.g. a"): the word before the dot is checked against a
// short list, and a single letter. A word ending in digits (an id) does end it. -1 when it is all one sentence.
func firstSentenceEnd(s string) int {
	r := []rune(s)
	abbrev := map[string]bool{"rs": true, "no": true, "dr": true, "mr": true, "mrs": true, "ms": true, "eg": true, "ie": true, "vs": true, "etc": true, "inc": true, "ltd": true, "st": true}
	for i := 12; i < len(r)-2; i++ {
		if r[i] != '.' || r[i+1] != ' ' || !unicode.IsUpper(r[i+2]) {
			continue
		}
		j := i
		for j > 0 && !unicode.IsSpace(r[j-1]) {
			j--
		}
		word := strings.ToLower(strings.Trim(string(r[j:i]), "(),;:\"'"))
		word = strings.ReplaceAll(word, ".", "")
		if abbrev[word] || len([]rune(word)) == 1 {
			continue
		}
		return len(string(r[:i]))
	}
	return -1
}

// fallbackDescription is what the box starts from when no model wrote one: the subject with its ids and numbers taken
// off ("Re:" and "Fwd:" go with them: they are a lone word before a colon, which the scrubber drops). It never claims to
// be more than a starting point.
func fallbackDescription(subject string) string {
	return genericDescription(subject)
}

// genericSteps does the same for the steps. A step may say "the candidate's id" but not carry one; list numbers (1. 2.)
// are one digit and are kept.
func genericSteps(s string) string {
	s = emailLike.ReplaceAllString(s, "")
	s = longDigits.ReplaceAllString(s, "")
	s = idLike.ReplaceAllString(s, "")
	s = parenAside.ReplaceAllStringFunc(s, func(m string) string {
		// A bracket that held only a removed id is gone; one that says something ("id, stage") stays.
		if strings.TrimSpace(strings.Trim(m, " ()")) == "" {
			return ""
		}
		return m
	})
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		l = strings.Join(strings.Fields(l), " ")
		l = strings.ReplaceAll(l, "( )", "")
		l = strings.ReplaceAll(l, "()", "")
		l = strings.ReplaceAll(l, " .", ".")
		l = strings.ReplaceAll(l, " ,", ",")
		if l = strings.TrimRight(l, " ,;:"); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// tidyLine is one line with no doubled spaces and no dangling punctuation left by a removal ("HDFC: , ").
func tidyLine(s string) string {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", " ")), " ")
	for _, bad := range []string{" ,", " .", " :", ": ,", ",,", "( )", "()"} {
		for strings.Contains(s, bad) {
			s = strings.ReplaceAll(s, bad, strings.TrimSpace(bad[:1]))
		}
	}
	return strings.Trim(s, " ,;:-")
}

// defaultRoutineSteps is what "what it should do" says when nothing better can be written: general, and honest.
const defaultRoutineSteps = "Read the message and pull out what it is about and who it concerns.\nCheck what is asked, and look into it.\nDraft a reply in my voice for me to review. Do not send it."

type routineDraft struct {
	Description string `json:"description"`
	Instruction string `json:"instruction"`
	By          string `json:"by"` // model, or you (the fallback)
	Why         string `json:"why,omitempty"`
}

// routineDrafter writes the two fields. A field so tests can say what the model wrote.
var routineDrafter = draftRoutineWithModel

func draftRoutineWithModel(ctx context.Context, m mailText, space, issue string) (description, instruction string, err error) {
	var b strings.Builder
	b.WriteString("A person is making a ROUTINE: a standing rule for a KIND of message, handed to an agent each time one arrives. Write the two text boxes of the form, from the example message below.\n\n")
	b.WriteString("Box 1, \"the message is about\": ONE short line naming the kind of message. It may name the organisation, system or type of sender (\"HDFC\", \"a support ticket\", \"a vendor invoice\") and what they raise. It must NOT contain any person's name, any id or reference number, any date or amount, or anything that only fits this one message. Where the same sender raises a few related things, list them as short alternatives joined by \"or\". At most 30 words.\n")
	b.WriteString("  Good: \"HDFC: mentions Equal checks not triggered, or checks pending, or a concealment error\"\n")
	b.WriteString("  Bad:  \"HDFC (Priya Shah, escalating Anil Rao): checks not triggered for AB123456 and CD654321, asks the team to resolve\"\n\n")
	b.WriteString("Box 2, \"what it should do\": the steps an agent should take for ANY message of this kind, as a short numbered list (3 to 7 steps, one line each, imperative). Make them specific to what this kind of message is about, not generic. Refer to things by role (\"the candidate's id\", \"the stage\", \"the failing check\"), never by value. Include only steps that fit: investigating whether the cause is ours or someone else's, fixing it and preparing a change when it is ours, and ALWAYS the last step: draft a reply for my review (never send).\n")
	b.WriteString("  Example of the style, for a message about candidate checks:\n  1. Extract the candidate details from the message (id, stage, anything else given).\n  2. Check whether the checks were triggered on our side for that candidate.\n  3. Find which checks are pending for that candidate or stage.\n  4. Investigate whether the problem is ours or someone else's.\n  5. If it is ours, prepare a fix and open a pull request.\n  6. Draft a reply for my review.\n\n")
	if space != "" {
		b.WriteString("It is filed under: " + space + ifThen(issue != "", " > "+issue) + "\n")
	}
	b.WriteString("\nThe example message:\n" + m.state() + "\n\nAnswer with ONLY JSON: {\"description\":\"...\",\"instruction\":\"1. ...\\n2. ...\"}")
	callCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	run, err := runAssistant(callCtx, "", b.String())
	if err != nil {
		return "", "", err
	}
	text := run.Text
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return "", "", errors.New("no draft came back")
	}
	var ans struct {
		Description string `json:"description"`
		Instruction string `json:"instruction"`
	}
	if json.Unmarshal([]byte(text[start:end+1]), &ans) != nil || strings.TrimSpace(ans.Description) == "" || strings.TrimSpace(ans.Instruction) == "" {
		return "", "", errors.New("the draft was unreadable")
	}
	return ans.Description, ans.Instruction, nil
}

// POST /api/v1/inbox/items/{id}/routine/draft: what "Create" starts from. Saves nothing.
func (s *Server) handleRoutineDraft(w http.ResponseWriter, r *http.Request) {
	it, err := s.Store.InboxItem(r.Context(), r.PathValue("id"))
	if err != nil || it == nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That message is not here.", err)
		return
	}
	space, issue := "", ""
	if all, err := s.Store.InboxSpacesAll(r.Context()); err == nil && all[it.ID] != nil {
		space, issue = all[it.ID].Space, all[it.ID].Issue
	}
	fallback := routineDraft{Description: fallbackDescription(it.Title), Instruction: defaultRoutineSteps, By: "you"}
	if !s.aiAllowed(r.Context(), it) {
		fallback.Why = noAIMessage
		s.writeJSON(w, http.StatusOK, fallback)
		return
	}
	text := it.FullContent
	if text == "" {
		text = it.Summary
	}
	desc, steps, err := routineDrafter(r.Context(), mailText{ID: it.ID, Sender: it.Sender, Subject: it.Title, Body: inbox.WithoutQuotedHistory(text)}, space, issue)
	desc, steps = genericDescription(desc), genericSteps(steps)
	if err != nil || desc == "" || steps == "" {
		fallback.Why = "A suggestion could not be written, so this is a starting point. Edit it."
		s.writeJSON(w, http.StatusOK, fallback)
		return
	}
	s.writeJSON(w, http.StatusOK, routineDraft{Description: desc, Instruction: steps, By: "model"})
}
