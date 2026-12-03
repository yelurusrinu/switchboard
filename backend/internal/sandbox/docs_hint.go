package sandbox

import "strings"

/**
 * DocsHint tells an agent it can write a document for the person (docs/PLAN-docs.md).
 *
 * Added on the first turn only, beside the sandbox note, and only when Dispatch's MCP server is attached to the
 * turn, because without it the tool is not there and the sentence would send the model looking for it. It
 * carries the session id, since that is how the doc ends up filed with this session and not in the loose pile.
 *
 * One short paragraph: a long list of when to use it would make agents turn every answer into a document, which
 * is not wanted. A document is for something the person will keep, read again or send on.
 */
func DocsHint(sessionID string) string {
	id := strings.TrimSpace(sessionID)
	if id == "" {
		return ""
	}
	return "Dispatch note: when you produce something the person will keep, re-read or share (a plan, a report, " +
		"a runbook, a summary, a page of HTML), save it as a document with the doc_save tool from the Dispatch " +
		"MCP server, with session_id \"" + id + "\". It shows in Dispatch under this session's Docs. Save the " +
		"whole document, and call doc_save again with the same doc_id to revise it. Ordinary answers stay in " +
		"the chat."
}

// WithDocsHint puts the note ahead of the prompt, the way WithOrientation does. An empty hint or prompt leaves the
// prompt as it was.
func WithDocsHint(prompt, sessionID string) string {
	hint := DocsHint(sessionID)
	if hint == "" || strings.TrimSpace(prompt) == "" {
		return prompt
	}
	return hint + "\n\n" + prompt
}
