package insights

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Token usage read from jcode's own session file.
//
// The harness emits token_usage as a live event, so the Manager only learns a
// session's context size by watching a turn happen. That makes the number absent
// for exactly the sessions a user is most likely to open: ones that are already
// finished. A session with 900 messages showed "No tokens used yet", which is
// true of the event stream and useless to the reader.
//
// jcode persists the same counts on every assistant message, so the current
// context size is on disk and can simply be read. This is the same class of
// out-of-band source as todos and memory: local, read-only, and best effort.

// TokenUsage is the context occupancy of a session.
type TokenUsage struct {
	// InputTokens is the fresh input of the most recent turn.
	InputTokens int64 `json:"inputTokens"`
	// CacheReadTokens is the prompt served from cache. On a long session this is
	// nearly all of the context, which is why it cannot be left out of the total.
	CacheReadTokens int64 `json:"cacheReadTokens"`
	// CacheWriteTokens is prompt newly written to cache. It is part of the
	// context the model read, so it counts toward occupancy.
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
	// OutputTokens is what the model produced on that turn.
	OutputTokens int64 `json:"outputTokens"`
	// ContextTokens is what the model actually had in front of it: everything
	// that was input, however it was delivered. This is the occupancy figure.
	ContextTokens int64 `json:"contextTokens"`
	// PeakContextTokens is the largest context this session has reached. It is a
	// measured lower bound on the model's window, and the only honest scale
	// available, since the protocol reports no limit and the model name does not
	// determine one.
	PeakContextTokens int64 `json:"peakContextTokens"`
	// TotalOutputTokens is everything the model has written in this session,
	// which is a cost signal rather than an occupancy one.
	TotalOutputTokens int64 `json:"totalOutputTokens"`
	// Turns is how many assistant messages carried usage.
	Turns int `json:"turns"`
	// Model is what jcode recorded for the session.
	Model string `json:"model,omitempty"`
	// UpdatedAt is when jcode last wrote the session file.
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

type rawSessionFile struct {
	Model    string `json:"model"`
	Messages []struct {
		Role       string `json:"role"`
		TokenUsage *struct {
			InputTokens              int64 `json:"input_tokens"`
			OutputTokens             int64 `json:"output_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
		} `json:"token_usage"`
	} `json:"messages"`
}

// Usage reads a session's token counts from jcode's session file.
//
// Returns nil without error when the session has no recorded usage, which is the
// normal state of a session that has not run a turn.
func (r Root) Usage(sessionID string) (*TokenUsage, error) {
	if r.Dir == "" || !safeID(sessionID) {
		return nil, nil
	}
	path := filepath.Join(r.Dir, "sessions", sessionID+".json")

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	// Session files reach tens of megabytes, almost all of it message content
	// this function does not need. Decoding is still simpler and safer than
	// scanning the bytes, and it happens once per panel refresh rather than per
	// event, so the cost is paid rarely and predictably.
	var file rawSessionFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}

	out := &TokenUsage{Model: file.Model}
	for _, message := range file.Messages {
		usage := message.TokenUsage
		if usage == nil {
			continue
		}
		context := usage.InputTokens + usage.CacheReadInputTokens + usage.CacheCreationInputTokens
		if context == 0 && usage.OutputTokens == 0 {
			continue
		}
		out.Turns++
		out.TotalOutputTokens += usage.OutputTokens
		if context > out.PeakContextTokens {
			out.PeakContextTokens = context
		}
		// The most recent turn describes the context as it stands now, so later
		// values overwrite earlier ones rather than accumulating.
		out.InputTokens = usage.InputTokens
		out.CacheReadTokens = usage.CacheReadInputTokens
		out.CacheWriteTokens = usage.CacheCreationInputTokens
		out.OutputTokens = usage.OutputTokens
		out.ContextTokens = context
	}
	if out.Turns == 0 {
		return nil, nil
	}
	if stat, err := os.Stat(path); err == nil {
		modified := stat.ModTime().UTC()
		out.UpdatedAt = &modified
	}
	return out, nil
}
