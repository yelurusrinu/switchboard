package sandbox

/**
 * Telling the agent where it is.
 *
 * Not a control. The restriction is the mount namespace built in this package;
 * this is documentation for the model, and the distinction matters enough to
 * be the first thing said in this file.
 *
 * The question that prompted it was whether an instruction appended to every
 * prompt could keep an agent inside its folder. It cannot: the instruction is
 * read by the same model that decides whether to honour it, competing with
 * everything else in the context. Measured rather than assumed — on the
 * deployed server an agent told to list the home directory did, and the only
 * thing that stopped it reading a private key was the model's own judgement.
 *
 * What a note like this is genuinely good for is the failure that follows once
 * the kernel *is* saying no. An agent that does not know it is confined reads
 * `No such file or directory` as "this repository is broken", and spends a
 * turn or three re-checking paths, re-cloning, or reporting a missing file to
 * the user as if it were a defect. Telling it the shape of the world turns a
 * confusing error into an expected one.
 *
 * So the text below describes, it does not forbid. "You cannot reach" rather
 * than "you must not access": the first is a fact the model can reason with,
 * the second is a rule it might weigh against a user's request and lose.
 */

import (
	"fmt"
	"strings"
)

/**
 * Orientation returns a short note about the sandbox, or "" when there is none.
 *
 * Empty when unsandboxed, deliberately. Telling an agent it is confined when it
 * is not would be a lie that makes it *less* useful — declining work it could
 * actually do — and would paper over exactly the state the startup warning
 * exists to make visible.
 */
func Orientation(workingDir string) string {
	if !Enabled() {
		return ""
	}
	if ok, _ := Available(); !ok {
		return ""
	}
	return orientationText(workingDir)
}

/**
 * orientationText is the wording, without the "is there a sandbox" question.
 *
 * Split out so the text can be tested on a machine that has no bubblewrap.
 * Folding the two together made those tests skip on macOS, and a test that
 * skips on the machine the code is written on is a test that never runs.
 */
func orientationText(workingDir string) string {
	dir := strings.TrimSpace(workingDir)
	if dir == "" {
		return ""
	}

	/**
	 * Written as one paragraph of plain fact.
	 *
	 * Long instructions get skimmed by models much as they do by people, and
	 * every line spent here is context not spent on the actual task. Three
	 * things are worth the space: where you are, what is missing, and what the
	 * error will look like when you hit the edge.
	 */
	return fmt.Sprintf(
		"Environment: you are running in a sandbox. %s and its subdirectories "+
			"are yours to read and write, along with /tmp. Everything outside "+
			"is not mounted, so paths there report \"No such file or "+
			"directory\" — that means unreachable, not missing or broken, and "+
			"retrying or re-cloning will not help. Work within this directory, "+
			"and if a task genuinely needs something outside it, say so plainly "+
			"rather than working around it.",
		dir,
	)
}

/**
 * WithOrientation prefixes a prompt with the note, when there is one.
 *
 * Prefixed rather than appended: the last thing in a prompt is what a model
 * weights most heavily, and that position belongs to the user's actual
 * request. This is background, and background goes first.
 *
 * Applied only to the first turn of a session. Repeating it every turn would
 * cost context on every request to say something that has not changed, and
 * would push the user's words further from the end each time.
 */
func WithOrientation(prompt, workingDir string) string {
	if !Enabled() {
		return prompt
	}
	if ok, _ := Available(); !ok {
		return prompt
	}
	return withOrientationText(prompt, workingDir)
}

/**
 * withOrientationText joins the note to the prompt.
 *
 * Split from the availability check for the same reason as orientationText: so
 * the ordering can be tested on a machine with no bubblewrap. The ordering is
 * the part worth testing — it is easy to "tidy" into an append and lose the
 * reason the note goes first.
 */
func withOrientationText(prompt, workingDir string) string {
	note := orientationText(workingDir)
	if note == "" {
		return prompt
	}
	if strings.TrimSpace(prompt) == "" {
		return prompt
	}
	return note + "\n\n" + prompt
}
