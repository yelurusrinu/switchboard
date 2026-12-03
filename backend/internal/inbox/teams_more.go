package inbox

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Teams catches up with Slack (Inbox v2, C5): reactions, @mentions that
// notify, and basic formatting. Files stay a limit for now: Teams keeps
// them in OneDrive (Files.ReadWrite), which this app does not ask for.

// TeamsMember is someone in a chat, to @mention.
type TeamsMember struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
}

// TeamsMembers lists a chat's people, you left out.
func (s *Service) TeamsMembers(ctx context.Context, itemID string) ([]TeamsMember, error) {
	chatID, m, err := s.teamsTarget(ctx, itemID)
	if err != nil {
		return nil, err
	}
	var r struct {
		Value []struct {
			UserID      string `json:"userId"`
			DisplayName string `json:"displayName"`
			Email       string `json:"email"`
		} `json:"value"`
	}
	if err := m.get(ctx, "/chats/"+url.PathEscape(chatID)+"/members", nil, &r); err != nil {
		return nil, err
	}
	var out []TeamsMember
	for _, v := range r.Value {
		if v.UserID == "" || strings.EqualFold(v.Email, m.Me) {
			continue
		}
		out = append(out, TeamsMember{ID: v.UserID, Name: v.DisplayName, Email: v.Email})
	}
	return out, nil
}

func (s *Service) teamsTarget(ctx context.Context, itemID string) (string, *Microsoft, error) {
	base, suffix := store.SplitItemID(itemID)
	chatID, ok := strings.CutPrefix(base, "teams-")
	if !ok || chatID == "" {
		return "", nil, errors.New("this item is not a Teams chat")
	}
	return chatID, s.microsoftFor("microsoft"+suffix, s.accountOf(ctx, "teams"+suffix)), nil
}

// teamsReactions maps the quick reactions to what Teams accepts (unicode).
var teamsReactions = map[string]string{
	"white_check_mark": "✅", "eyes": "👀", "+1": "👍", "thumbsup": "👍",
	"pray": "🙏", "raised_hands": "🙌", "heart": "❤️", "joy": "😂", "tada": "🎉",
}

// TeamsReact puts a reaction on the newest message from someone else.
func (s *Service) TeamsReact(ctx context.Context, itemID, emoji string) error {
	chatID, m, err := s.teamsTarget(ctx, itemID)
	if err != nil {
		return err
	}
	if u, ok := teamsReactions[strings.Trim(emoji, ":")]; ok {
		emoji = u
	}
	var me struct {
		ID string `json:"id"`
	}
	_ = m.get(ctx, "/me", url.Values{"$select": {"id"}}, &me)
	var r struct {
		Value []struct {
			ID          string `json:"id"`
			MessageType string `json:"messageType"`
			From        *struct {
				User *struct {
					ID string `json:"id"`
				} `json:"user"`
			} `json:"from"`
		} `json:"value"`
	}
	if err := m.get(ctx, "/me/chats/"+url.PathEscape(chatID)+"/messages", url.Values{"$top": {"20"}}, &r); err != nil {
		return err
	}
	target := ""
	for _, v := range r.Value {
		if v.MessageType == "message" && v.From != nil && v.From.User != nil && v.From.User.ID != me.ID {
			target = v.ID
			break
		}
	}
	if target == "" {
		return errors.New("nothing from them to react to yet")
	}
	err = m.do(ctx, http.MethodPost, "/chats/"+url.PathEscape(chatID)+"/messages/"+url.PathEscape(target)+"/setReaction", map[string]string{"reactionType": emoji}, nil)
	return teamsPermission(err)
}

var (
	teamsBold   = regexp.MustCompile(`\*([^*\n]+)\*`)
	teamsItalic = regexp.MustCompile(`(^|[\s(])_([^_\n]+)_`)
	teamsStrike = regexp.MustCompile(`~([^~\n]+)~`)
	teamsCode   = regexp.MustCompile("`([^`\n]+)`")
	teamsLink   = regexp.MustCompile(`https?://[^\s<&]+(?:&amp;[^\s<&]+)*`)
	// <url|label> from the composer's Link button (escaped by then).
	teamsLabeled = regexp.MustCompile(`&lt;(https?://[^|\s]+)\|([^&]+)&gt;`)
)

// teamsHTML turns the composer's text (the same *bold* _italic_ ~strike~
// `code` as Slack) into Teams' HTML, links clickable, and each @Name of a
// picked person into a mention that notifies them.
func teamsHTML(text string, people []TeamsMember) (string, []map[string]any) {
	body := html.EscapeString(strings.TrimSpace(text))
	var mentions []map[string]any
	for _, p := range people {
		tag := "@" + html.EscapeString(p.Name)
		if p.Name == "" || !strings.Contains(body, tag) {
			continue
		}
		id := len(mentions)
		body = strings.Replace(body, tag, fmt.Sprintf(`<at id="%d">%s</at>`, id, html.EscapeString(p.Name)), 1)
		mentions = append(mentions, map[string]any{
			"id": id, "mentionText": p.Name,
			"mentioned": map[string]any{"user": map[string]string{"id": p.ID, "displayName": p.Name, "userIdentityType": "aadUser"}},
		})
	}
	body = teamsCode.ReplaceAllString(body, "<code>$1</code>")
	body = teamsBold.ReplaceAllString(body, "<b>$1</b>")
	body = teamsItalic.ReplaceAllString(body, "$1<i>$2</i>")
	body = teamsStrike.ReplaceAllString(body, "<s>$1</s>")
	// Labelled links first; bare links only where not already inside one.
	var labelled []string
	body = teamsLabeled.ReplaceAllStringFunc(body, func(m string) string {
		p := teamsLabeled.FindStringSubmatch(m)
		labelled = append(labelled, `<a href="`+p[1]+`">`+p[2]+`</a>`)
		return fmt.Sprintf("\x00%d\x00", len(labelled)-1)
	})
	body = teamsLink.ReplaceAllStringFunc(body, func(u string) string { return `<a href="` + u + `">` + u + `</a>` })
	for i, a := range labelled {
		body = strings.Replace(body, fmt.Sprintf("\x00%d\x00", i), a, 1)
	}
	return strings.ReplaceAll(body, "\n", "<br>"), mentions
}

// TeamsSendRich posts a message with formatting and mentions.
func (s *Service) TeamsSendRich(ctx context.Context, itemID, text string, people []TeamsMember) error {
	chatID, m, err := s.teamsTarget(ctx, itemID)
	if err != nil {
		return err
	}
	content, mentions := teamsHTML(text, people)
	body := map[string]any{"body": map[string]string{"contentType": "html", "content": content}}
	if len(mentions) > 0 {
		body["mentions"] = mentions
	}
	if err := teamsPermission(m.do(ctx, http.MethodPost, "/chats/"+url.PathEscape(chatID)+"/messages", body, nil)); err != nil {
		return err
	}
	_, suffix := store.SplitItemID(itemID)
	go s.SyncSource(context.Background(), "teams"+suffix)
	return nil
}

// TeamsMessage sends a person a Teams message as you, in your one-to-one
// chat with them (Graph returns the existing chat, or makes it). `to` is
// their work email. Needs Chat.ReadWrite (or Chat.Create), asked at sign-in;
// until it is granted this says to reconnect.
func (s *Service) TeamsMessage(ctx context.Context, conn, to, text string) (string, error) {
	if conn == "" {
		conn = "teams"
	}
	if store.ConnKind(conn) != "teams" {
		return "", errors.New("pick a Teams account")
	}
	to = strings.TrimSpace(to)
	if !strings.Contains(to, "@") {
		return "", errors.New("give their work email")
	}
	suffix := store.ConnSuffix(conn)
	m := s.microsoftFor("microsoft"+suffix, s.accountOf(ctx, conn))
	var me struct {
		ID string `json:"id"`
	}
	if err := m.get(ctx, "/me", url.Values{"$select": {"id"}}, &me); err != nil {
		return "", err
	}
	member := func(user string) map[string]any {
		return map[string]any{
			"@odata.type":     "#microsoft.graph.aadUserConversationMember",
			"roles":           []string{"owner"},
			"user@odata.bind": "https://graph.microsoft.com/v1.0/users('" + strings.ReplaceAll(user, "'", "''") + "')",
		}
	}
	var chat struct {
		ID string `json:"id"`
	}
	err := m.do(ctx, http.MethodPost, "/chats", map[string]any{
		"chatType": "oneOnOne",
		"members":  []any{member(me.ID), member(to)},
	}, &chat)
	if errors.Is(err, errForbidden) {
		return "", errors.New("starting a Teams chat needs the Chat.ReadWrite permission: reconnect this Microsoft account in Preferences → Connectors")
	}
	if err != nil {
		return "", err
	}
	if chat.ID == "" {
		return "", errors.New("Teams did not open the chat")
	}
	if err := s.TeamsSendRich(ctx, "teams-"+chat.ID+suffix, text, nil); err != nil {
		return "", err
	}
	return "teams-" + chat.ID + suffix, nil
}
