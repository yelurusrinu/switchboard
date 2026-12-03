package inbox

import (
	"context"
	"errors"
	"html"
	"net/http"
	"net/url"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Editing and deleting your own chat messages (Inbox v2, C4). Slack:
// chat.update / chat.delete as you (chat:write). Teams: PATCH the message /
// softDelete (ChatMessage.Send covers your own messages). Only your own
// messages: Slack and Graph refuse anyone else's, and the reader only
// offers it on yours.

// ChatEdit replaces the text of one of your messages in an item's conversation.
func (s *Service) ChatEdit(ctx context.Context, itemID, messageID, text string) error {
	text = strings.TrimSpace(text)
	if messageID == "" || text == "" || len(text) > 40000 {
		return errors.New("write the new text")
	}
	base, suffix := store.SplitItemID(itemID)
	switch {
	case strings.HasPrefix(base, "slack-"):
		t, ok := ParseSlackItemID(base)
		if !ok {
			return errors.New("this item is not a Slack conversation")
		}
		conn := "slack" + suffix
		return s.slackFor(conn, s.slackUserID(ctx, conn)).Edit(ctx, t.Channel, messageID, text)
	case strings.HasPrefix(base, "teams-"):
		chatID := strings.TrimPrefix(base, "teams-")
		m := s.microsoftFor("microsoft"+suffix, s.accountOf(ctx, "teams"+suffix))
		content := strings.ReplaceAll(html.EscapeString(text), "\n", "<br>")
		err := m.do(ctx, http.MethodPatch, "/chats/"+url.PathEscape(chatID)+"/messages/"+url.PathEscape(messageID),
			map[string]any{"body": map[string]string{"contentType": "html", "content": content}}, nil)
		return teamsPermission(err)
	}
	return errors.New("editing is for Slack and Teams messages")
}

// ChatDelete removes one of your messages.
func (s *Service) ChatDelete(ctx context.Context, itemID, messageID string) error {
	if messageID == "" {
		return errors.New("which message?")
	}
	base, suffix := store.SplitItemID(itemID)
	switch {
	case strings.HasPrefix(base, "slack-"):
		t, ok := ParseSlackItemID(base)
		if !ok {
			return errors.New("this item is not a Slack conversation")
		}
		conn := "slack" + suffix
		return s.slackFor(conn, s.slackUserID(ctx, conn)).Delete(ctx, t.Channel, messageID)
	case strings.HasPrefix(base, "teams-"):
		chatID := strings.TrimPrefix(base, "teams-")
		m := s.microsoftFor("microsoft"+suffix, s.accountOf(ctx, "teams"+suffix))
		// softDelete needs the sender's user id in the path.
		var me struct {
			ID string `json:"id"`
		}
		if err := m.get(ctx, "/me", url.Values{"$select": {"id"}}, &me); err != nil {
			return err
		}
		err := m.do(ctx, http.MethodPost, "/users/"+url.PathEscape(me.ID)+"/chats/"+url.PathEscape(chatID)+"/messages/"+url.PathEscape(messageID)+"/softDelete", map[string]any{}, nil)
		return teamsPermission(err)
	}
	return errors.New("deleting is for Slack and Teams messages")
}

func teamsPermission(err error) error {
	if errors.Is(err, errForbidden) {
		return errors.New("changing Teams messages needs the ChatMessage.Send permission: reconnect this Microsoft account in Preferences → Connectors")
	}
	return err
}

// Edit changes one of your Slack messages.
func (s *Slack) Edit(ctx context.Context, channel, ts, text string) error {
	toks, err := s.Token()
	if err != nil {
		return err
	}
	return s.post(ctx, toks.AccessToken, "chat.update", map[string]any{"channel": channel, "ts": ts, "text": s.slackText(ctx, toks.AccessToken, text)}, nil)
}

// Delete removes one of your Slack messages.
func (s *Slack) Delete(ctx context.Context, channel, ts string) error {
	toks, err := s.Token()
	if err != nil {
		return err
	}
	return s.post(ctx, toks.AccessToken, "chat.delete", map[string]any{"channel": channel, "ts": ts}, nil)
}

// ErrNeedsReconnect: the account has not granted what this needs yet.
var ErrNeedsReconnect = errors.New("needs a reconnect for this permission")

// ChatMarkRead marks a conversation read up to its newest message, in Slack
// or Teams (C9), so it is read there too. Slack threads have no read mark
// for user tokens; they are left as they are.
func (s *Service) ChatMarkRead(ctx context.Context, itemID string) error {
	base, suffix := store.SplitItemID(itemID)
	// The cached list would still count it unread: read afresh next time.
	chatCache.Lock()
	delete(chatCache.m, "slack"+suffix)
	delete(chatCache.m, "teams"+suffix)
	chatCache.Unlock()
	switch {
	case strings.HasPrefix(base, "slack-"):
		t, ok := ParseSlackItemID(base)
		if !ok {
			return errors.New("this item is not a Slack conversation")
		}
		if t.ThreadTS != "" {
			return nil
		}
		conn := "slack" + suffix
		return s.slackFor(conn, s.slackUserID(ctx, conn)).MarkRead(ctx, t.Channel)
	case strings.HasPrefix(base, "teams-"):
		chatID := strings.TrimPrefix(base, "teams-")
		m := s.microsoftFor("microsoft"+suffix, s.accountOf(ctx, "teams"+suffix))
		var me struct {
			ID       string `json:"id"`
			TenantID string `json:"-"`
		}
		if err := m.get(ctx, "/me", url.Values{"$select": {"id"}}, &me); err != nil {
			return err
		}
		var org struct {
			Value []struct {
				ID string `json:"id"`
			} `json:"value"`
		}
		if err := m.get(ctx, "/organization", url.Values{"$select": {"id"}}, &org); err != nil || len(org.Value) == 0 {
			return ErrNeedsReconnect
		}
		err := m.do(ctx, http.MethodPost, "/chats/"+url.PathEscape(chatID)+"/markChatReadForUser",
			map[string]any{"user": map[string]string{"id": me.ID, "tenantId": org.Value[0].ID}}, nil)
		if errors.Is(err, errForbidden) {
			return ErrNeedsReconnect
		}
		return err
	}
	return nil
}

// MarkRead moves your read mark in a Slack conversation to its newest message.
func (s *Slack) MarkRead(ctx context.Context, channel string) error {
	toks, err := s.Token()
	if err != nil {
		return err
	}
	var h struct {
		Messages []struct {
			TS string `json:"ts"`
		} `json:"messages"`
	}
	if err := s.call(ctx, toks.AccessToken, "conversations.history", url.Values{"channel": {channel}, "limit": {"1"}}, &h); err != nil {
		return err
	}
	if len(h.Messages) == 0 {
		return nil
	}
	err = s.post(ctx, toks.AccessToken, "conversations.mark", map[string]any{"channel": channel, "ts": h.Messages[0].TS}, nil)
	if err != nil && strings.Contains(err.Error(), "permission") {
		return ErrNeedsReconnect
	}
	return err
}
