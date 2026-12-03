package sandbox

import (
	"strings"
	"sync/atomic"
)

// MailHint tells an agent where email drafts are made. Without it an agent reaches for whatever mail tool it has, and
// jcode's own Gmail tool needs a separate Google sign-in in jcode, so on most Macs the draft simply failed. Dispatch
// already has the person's mail accounts connected, so drafts go through its tools: they are saved in the thread (or
// as a new message) in the person's own mailbox and never sent.
const MailHint = "Dispatch note: to leave an email draft, use the Dispatch MCP tools, not a Gmail or Outlook tool of your own " +
	"(those need a separate sign-in and are not set up). inbox_reply_draft saves a reply on an email thread (give the item id " +
	"and the full reply); mail_draft saves a new email (give from, to, subject, text). Both only save a draft in the person's " +
	"own mailbox. Nothing is sent."

var mailHintOn atomic.Bool

// SetMailHint turns the note on once Dispatch's tools are attached to agent sessions (it would send the model looking
// for tools that are not there otherwise).
func SetMailHint(on bool) { mailHintOn.Store(on) }

// WithMailHint puts the note ahead of a first prompt when the tools are attached. Off, or an empty prompt: unchanged.
func WithMailHint(prompt string) string {
	if !mailHintOn.Load() || strings.TrimSpace(prompt) == "" {
		return prompt
	}
	return MailHint + "\n\n" + prompt
}
