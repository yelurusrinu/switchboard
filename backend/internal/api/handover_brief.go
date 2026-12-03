package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// handoverBriefFor is the message an agent gets when an inbox item is handed over: what the person wants done
// FIRST (so it is the first thing read, not the last line of a long email), then the conversation. The same shape
// the Inbox page builds (web/src/components/Handover.tsx), so a hand-over from the pet and one from the page read
// alike.
func handoverBriefFor(it *store.InboxItem, instruction string) string {
	conv := it.FullContent
	if strings.TrimSpace(conv) == "" {
		conv = it.Summary
	}
	conv = truncateString(conv, 12000)
	var b strings.Builder
	if ask := strings.TrimSpace(instruction); ask != "" {
		b.WriteString(ask + "\n\n")
	}
	b.WriteString("I'm handing you " + whereOfItem(it))
	if it.Sender != "" {
		b.WriteString(" from " + it.Sender)
	}
	b.WriteString(": \"" + it.Title + "\".\n")
	if it.ExternalURL != "" {
		b.WriteString("Link: " + it.ExternalURL + "\n")
	}
	b.WriteString("\n--- Conversation ---\n" + conv + "\n--- End ---")
	return b.String()
}

func whereOfItem(it *store.InboxItem) string {
	switch it.Source {
	case "gmail", "outlook":
		return "an email"
	case "github":
		if it.Channel != "" {
			return "a GitHub notification in " + it.Channel
		}
		return "a GitHub notification"
	case "whatsapp":
		return "a WhatsApp chat"
	case "freshdesk":
		if it.Channel != "" && it.Channel != "Freshdesk" {
			return "a Freshdesk support ticket (" + it.Channel + ")"
		}
		return "a Freshdesk support ticket"
	case "teams":
		if it.Channel != "" {
			return "a Teams message in " + it.Channel
		}
		return "a Teams message"
	}
	if it.Channel != "" {
		return "a Slack message in " + it.Channel
	}
	return "a Slack message"
}

// handoverSend sends the brief to an existing agent session as its next message (queued if it is mid-turn). A field
// on the server so a test can record it instead of reaching a real agent.
func (s *Server) handoverSend(ctx context.Context, sessionID, text string) error {
	if s.handoverSendFn != nil {
		return s.handoverSendFn(ctx, sessionID, text)
	}
	return s.routeJSON(ctx, http.MethodPost, "/api/v1/sessions/"+esc(sessionID)+"/message", map[string]any{"content": text}, nil)
}

// handoverStart starts a new agent in the workspace with the brief as its first prompt and returns its session id.
func (s *Server) handoverStart(ctx context.Context, workingDir, text string) (string, error) {
	if s.handoverStartFn != nil {
		return s.handoverStartFn(ctx, workingDir, text)
	}
	var made struct {
		ID        string `json:"id"`
		SessionID string `json:"sessionId"`
	}
	if err := s.routeJSON(ctx, http.MethodPost, "/api/v1/sessions", map[string]any{"workingDir": workingDir, "prompt": text}, &made); err != nil {
		return "", err
	}
	if made.SessionID != "" {
		return made.SessionID, nil
	}
	if made.ID != "" {
		return made.ID, nil
	}
	return "", errors.New("the agent was started but its id was not returned")
}
