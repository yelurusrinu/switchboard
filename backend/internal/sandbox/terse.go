package sandbox

import (
	"strings"
	"sync/atomic"
)

// TerseStyle is the text of the "Save tokens" setting. Claude Code takes it as a system prompt on every turn; Codex and
// jcode have no such field, so it goes ahead of the first prompt, the way the sandbox note does.
const TerseStyle = `Terse mode: write the shortest reply that is still complete and exact. Drop greetings, filler, hedging and restating the question. Short sentences or fragments are fine. Never shorten code, commands, file paths, error text or numbers. Keep full, clear wording for warnings, destructive or irreversible actions, and anything the person must decide.`

var terseOn atomic.Bool

// SetTerse turns the setting on or off for sessions started afterwards.
func SetTerse(on bool) { terseOn.Store(on) }

// WithTerse puts the note ahead of a first prompt when the setting is on. Off, or an empty prompt: unchanged.
func WithTerse(prompt string) string {
	if !terseOn.Load() || strings.TrimSpace(prompt) == "" {
		return prompt
	}
	return TerseStyle + "\n\n" + prompt
}
