package importer

import (
	"fmt"
	"strings"
)

/**
 * Context builds the message that gives a new session the imported
 * conversation.
 *
 * jcode can persist a message as context without starting a turn
 * (send_message with no_reply), but only as a user message: it has no way to
 * write assistant turns into a session. So the history arrives as one framed
 * block the agent reads as "this is what happened before", which is also the
 * only form Claude Code and Codex can take (as the start of the first prompt).
 * Reasoning is dropped: it was the old model's private scratch, not part of
 * the conversation. Long tool output is trimmed, because the context window is
 * finite and the new agent can re-run a command if it needs the full output.
 */
const maxToolOutput = 2000

// Context renders the transcript for the agent.
func (t *Transcript) Context() string {
	var b strings.Builder
	fmt.Fprintf(&b, "[Work Manager] Imported conversation: %q", t.Title)
	if t.WorkingDir != "" {
		fmt.Fprintf(&b, " (originally in %s", t.WorkingDir)
		if t.Model != "" {
			fmt.Fprintf(&b, ", model %s", t.Model)
		}
		b.WriteString(")")
	}
	b.WriteString(".\nThis is the earlier conversation, carried over from an export. Treat it as history you already have: do not redo work it describes as done, and pick up from where it ends when the user next writes.\n")
	for _, e := range t.Entries {
		switch e.Kind {
		case "reasoning":
			continue
		case "user":
			b.WriteString("\n=== User ===\n")
			b.WriteString(strings.TrimSpace(e.Text))
		case "assistant":
			b.WriteString("\n=== Assistant ===\n")
			b.WriteString(strings.TrimSpace(e.Text))
		case "tool":
			fmt.Fprintf(&b, "\n=== Tool call: %s ===\n", e.ToolName)
			if in := strings.TrimSpace(e.Text); in != "" {
				b.WriteString("Input: " + in + "\n")
			}
			if out := strings.TrimSpace(e.ToolOutput); out != "" {
				if len(out) > maxToolOutput {
					out = out[:maxToolOutput] + fmt.Sprintf("\n[... %d more characters trimmed on import]", len(e.ToolOutput)-maxToolOutput)
				}
				b.WriteString("Output: " + out)
			}
		default: // system, error, notice
			fmt.Fprintf(&b, "\n=== %s ===\n", strings.ToUpper(e.Kind[:1])+e.Kind[1:])
			b.WriteString(strings.TrimSpace(e.Text))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n=== End of imported conversation ===\n")
	return b.String()
}

// Summary counts what was imported, for the reply and the UI.
func (t *Transcript) Summary() (messages, tools int) {
	for _, e := range t.Entries {
		switch e.Kind {
		case "user", "assistant":
			messages++
		case "tool":
			tools++
		}
	}
	return messages, tools
}
