package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * The interview that turns an idea into a brief.
 *
 * Someone starting a new project types one line: "a CRM for a small estate
 * agency". That is enough to begin and nowhere near enough to build well. The
 * questions that actually change the answer — is this a web app or an API, ten
 * users or ten thousand, does it hold financial records, where does it deploy —
 * are the ones an experienced engineer would ask in the first five minutes, and
 * the ones nobody thinks to write into a prompt.
 *
 * A fixed form was the obvious implementation and the wrong one. The questions
 * worth asking about a CRM are not the questions worth asking about a data
 * pipeline or a Chrome extension, and a form broad enough to cover both asks
 * everybody something irrelevant. So the agent reads the idea and writes the
 * questions, which is the one part of this that could not be hardcoded.
 *
 * `jcode run` is what makes that affordable. It is a single message with no
 * session, no working directory and no tools, so the interview costs one
 * process and leaves nothing behind: no half-created session for an idea the
 * person abandoned at question two.
 *
 * Tools are off deliberately. This call happens before any folder exists and
 * its entire output is a JSON blob of questions; an agent with a file tool here
 * has nothing legitimate to do with it.
 */

/** How long to wait for the model before giving up and letting them skip. */
const interviewTimeout = 90 * time.Second

/**
 * One question, as the wizard renders it.
 *
 * Multiple choice rather than free text. The point is to make answering faster
 * than typing the same thing into the prompt, and a page of empty text fields
 * is slower than the prompt box the person just left.
 */
type interviewQuestion struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Options []string `json:"options"`
}

type interviewReply struct {
	/** A kebab-case folder name derived from the idea. */
	Name      string              `json:"name"`
	Questions []interviewQuestion `json:"questions"`
}

/**
 * The instruction sent to the model.
 *
 * Explicit about the shape because the answer is parsed, and explicit about
 * brevity because these render as chips: an option that wraps to three lines
 * is a worse control than a text field.
 */
const interviewInstruction = `You are helping someone start a new software project.

Their idea: %q

Ask %d short multiple-choice questions that materially change how this gets built. Cover, in this order and only where they apply: what kind of system it is, expected scale, data sensitivity or compliance, and how it gets deployed. Make the questions specific to THIS idea, not generic.

Also propose a short kebab-case folder name for the project.

Reply with ONLY minified JSON and nothing else. No prose, no code fence:
{"name":"kebab-case-name","questions":[{"id":"short_id","label":"The question?","options":["Option one","Option two","Option three"]}]}

Each question must have 3 or 4 options. Every option must be under 6 words.`

/** How many questions to ask. Four is a wizard; eight is a form. */
const interviewQuestionCount = 4

/**
 * handleInterview asks the agent what to ask.
 *
 * Failure here is not fatal to the flow and must not be presented as though it
 * were: the wizard is skippable by design, so a model that is slow, missing or
 * unauthenticated degrades to "start without the questions" rather than to a
 * dead end. That is why the error path still returns a usable name.
 */
func (s *Server) handleInterview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Idea string `json:"idea"`
	}
	if !s.decode(w, r, &body) {
		return
	}

	idea := strings.TrimSpace(body.Idea)
	if idea == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"Describe what you want to build first.", nil)
		return
	}
	// A prompt long enough to matter is already a brief; more than this is
	// someone pasting a document, and the model does not need all of it to
	// write four questions.
	if len(idea) > 4000 {
		idea = idea[:4000]
	}

	binary := s.jcodeBinary()
	if _, err := exec.LookPath(binary); err != nil {
		// Not an error the caller can act on: they asked for help writing
		// questions and there is no agent to write them. The fallback name is
		// still useful, so the wizard can carry on to the folder step.
		s.writeJSON(w, http.StatusOK, interviewReply{
			Name:      slugFromIdea(idea),
			Questions: []interviewQuestion{},
		})
		return
	}

	ctx, cancel := contextWithTimeout(r.Context(), interviewTimeout)
	defer cancel()

	instruction := fmt.Sprintf(interviewInstruction, idea, interviewQuestionCount)
	reply, err := s.runInterview(ctx, binary, instruction)
	if err != nil {
		s.Log.Warn("interview failed", "error", err)
		// Same shape as success with no questions: the client already knows
		// how to carry on without them, so there is one path to test rather
		// than two.
		s.writeJSON(w, http.StatusOK, interviewReply{
			Name:      slugFromIdea(idea),
			Questions: []interviewQuestion{},
		})
		return
	}

	// A name is required downstream, so never return without one.
	if reply.Name == "" {
		reply.Name = slugFromIdea(idea)
	}
	reply.Name = sanitiseFolderName(reply.Name)
	if reply.Questions == nil {
		reply.Questions = []interviewQuestion{}
	}

	s.writeJSON(w, http.StatusOK, reply)
}

/**
 * runInterview shells out to `jcode run` and parses what comes back.
 *
 * `--tools none` because this call predates the folder and has no business
 * touching a disk. `--json` so the transport is a parse rather than a scrape of
 * streamed text.
 */
func (s *Server) runInterview(ctx context.Context, binary, instruction string) (interviewReply, error) {
	var reply interviewReply

	cmd := exec.CommandContext(ctx, binary, "run", "--json", "--tools", "none", instruction)
	// A home directory is needed to find credentials; nothing else is.
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	out, err := cmd.Output()
	if err != nil {
		return reply, fmt.Errorf("jcode run: %w", err)
	}

	var envelope struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(out, &envelope); err != nil {
		return reply, fmt.Errorf("decode envelope: %w", err)
	}

	text := extractJSONObject(envelope.Text)
	if text == "" {
		return reply, fmt.Errorf("no JSON object in the reply")
	}
	if err := json.Unmarshal([]byte(text), &reply); err != nil {
		return reply, fmt.Errorf("decode questions: %w", err)
	}

	// Drop anything malformed rather than rendering an empty chip row. A
	// question with no options is not answerable, and one with an id we cannot
	// key on cannot be recorded.
	kept := make([]interviewQuestion, 0, len(reply.Questions))
	for _, question := range reply.Questions {
		if strings.TrimSpace(question.ID) == "" || strings.TrimSpace(question.Label) == "" {
			continue
		}
		if len(question.Options) < 2 {
			continue
		}
		if len(question.Options) > 6 {
			question.Options = question.Options[:6]
		}
		kept = append(kept, question)
	}
	reply.Questions = kept

	return reply, nil
}

/**
 * extractJSONObject finds the JSON in a reply that may be wrapped.
 *
 * Models fence their JSON in ```json blocks even when told not to, and haiku
 * did exactly that in testing. Slicing between the first brace and the last is
 * cruder than parsing the fence and survives more variations of the same
 * mistake.
 */
func extractJSONObject(text string) string {
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return ""
	}
	return text[start : end+1]
}

/** Which jcode to run. The configured one, so a test can point elsewhere. */
func (s *Server) jcodeBinary() string {
	if s.JcodeBinary != "" {
		return s.JcodeBinary
	}
	return jcodeCommand()
}

/**
 * projectNameOf derives a project name from a working directory.
 *
 * The last path segment, which is what the session service uses for jcode
 * sessions. Duplicated here rather than exported from that package because the
 * two must agree and a shared helper across the package boundary would be a
 * larger change than the one line it saves; the test in handlers guards the
 * agreement.
 */
func projectNameOf(dir string) string {
	trimmed := strings.TrimRight(dir, "/")
	if trimmed == "" {
		return ""
	}
	if idx := strings.LastIndex(trimmed, "/"); idx >= 0 && idx+1 < len(trimmed) {
		return trimmed[idx+1:]
	}
	return trimmed
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

/**
 * slugFromIdea makes a folder name without asking a model.
 *
 * The fallback for every path where the interview did not happen. Deliberately
 * dumb: the first few meaningful words, hyphenated. "A CRM for a small estate
 * agency" becomes "crm-small-estate-agency", which is not as good as what the
 * model writes and is instantly available and never wrong.
 */
func slugFromIdea(idea string) string {
	lowered := strings.ToLower(idea)
	words := nonSlug.Split(lowered, -1)

	kept := make([]string, 0, 4)
	for _, word := range words {
		if word == "" || stopWords[word] {
			continue
		}
		kept = append(kept, word)
		if len(kept) == 4 {
			break
		}
	}
	if len(kept) == 0 {
		return "new-project"
	}
	return strings.Join(kept, "-")
}

/**
 * Words that carry no meaning in a folder name.
 *
 * Only the ones that actually show up at the start of a stated idea. A longer
 * list would start removing words that matter: "go" is a stop word in prose and
 * a language here.
 */
var stopWords = map[string]bool{
	"a": true, "an": true, "the": true, "for": true, "of": true, "to": true,
	"and": true, "with": true, "in": true, "on": true, "my": true, "our": true,
	"build": true, "make": true, "create": true, "small": true, "simple": true,
	"new": true, "some": true, "that": true, "this": true, "it": true,
	"i": true, "we": true, "want": true, "need": true, "please": true,
}

/**
 * sanitiseFolderName makes a model's suggestion safe to be a directory.
 *
 * The name goes to /folders, which refuses anything with a separator in it, so
 * a model that answers "projects/crm" would fail at the next step with a
 * message about folder names rather than about its own output. Cleaned here
 * instead, where the cause is known.
 */
func sanitiseFolderName(name string) string {
	cleaned := nonSlug.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-")
	cleaned = strings.Trim(cleaned, "-")
	if cleaned == "" {
		return "new-project"
	}
	if len(cleaned) > 60 {
		cleaned = strings.Trim(cleaned[:60], "-")
	}
	return cleaned
}

/**
 * handleProjectBrief writes the interview answers into the new folder.
 *
 * The answers go two places, because they serve two purposes. They are folded
 * into the first prompt, which is what makes the agent's first turn informed;
 * and they are written to AGENTS.md, which is what makes the *tenth* session in
 * this project informed, long after the prompt that started it has scrolled
 * away. Only the second one survives, and it is the reason this endpoint exists
 * rather than the client just concatenating strings.
 *
 * AGENTS.md rather than CLAUDE.md: it is the cross-runtime convention, and this
 * flow can start a session on any of the three runtimes.
 */
func (s *Server) handleProjectBrief(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path    string `json:"path"`
		Idea    string `json:"idea"`
		Answers []struct {
			Label  string `json:"label"`
			Answer string `json:"answer"`
		} `json:"answers"`
	}
	if !s.decode(w, r, &body) {
		return
	}

	dir, err := resolveWithinWorkspace(userFrom(r.Context()), strings.TrimSpace(body.Path))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"That folder is not available.", nil)
		return
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeFilesystemError,
			"That folder does not exist.", err)
		return
	}

	var doc strings.Builder
	doc.WriteString("# Project brief\n\n")
	doc.WriteString("Written when this project was created, from the answers given then.\n")
	doc.WriteString("It is context for every agent that works here, not a specification.\n\n")
	doc.WriteString("## What we are building\n\n")
	doc.WriteString(strings.TrimSpace(body.Idea))
	doc.WriteString("\n")

	if len(body.Answers) > 0 {
		doc.WriteString("\n## Decisions taken at the start\n\n")
		for _, answer := range body.Answers {
			label := strings.TrimSpace(answer.Label)
			value := strings.TrimSpace(answer.Answer)
			if label == "" || value == "" {
				continue
			}
			fmt.Fprintf(&doc, "- **%s** %s\n", label, value)
		}
	}

	path := dir + string(os.PathSeparator) + "AGENTS.md"
	/*
	 * Never overwrite.
	 *
	 * A cloned repository may already have an AGENTS.md that its authors wrote,
	 * and replacing it with four wizard answers would be destroying the better
	 * document of the two. O_EXCL makes that a decision the filesystem enforces
	 * rather than one this code has to remember.
	 */
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if os.IsExist(err) {
			s.writeJSON(w, http.StatusOK, map[string]any{"written": false, "reason": "exists"})
			return
		}
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeFilesystemError,
			"The brief could not be written.", err)
		return
	}
	defer file.Close()

	if _, err := file.WriteString(doc.String()); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeFilesystemError,
			"The brief could not be written.", err)
		return
	}

	s.Log.Info("wrote a project brief", "path", path)
	s.writeJSON(w, http.StatusOK, map[string]any{"written": true, "path": path})
}

// Permission reuse: both of these are part of starting a project, which is
// exactly what PermManageProject already gates for browse, clone and folders.
var _ = store.PermManageProject
