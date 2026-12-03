package inbox

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * A new email, not a reply (Inbox v2, B1).
 *
 * Sent straight from this Mac to the account's own provider, like replies:
 * Gmail messages.send with a fresh thread, Outlook /me/sendMail (plain) or a
 * draft with its files then send. From is the account itself.
 */

// NewMail is what the composer sends.
type NewMail struct {
	To, Cc, Bcc []string
	Subject     string
	Body        MailBody
}

// Check reports what is missing before a send.
func (m NewMail) Check() error {
	if len(cleanAddresses(m.To))+len(cleanAddresses(m.Cc))+len(cleanAddresses(m.Bcc)) == 0 {
		return errors.New("add at least one recipient")
	}
	if strings.TrimSpace(m.Subject) == "" && strings.TrimSpace(m.Body.Text) == "" {
		return errors.New("write a subject or a message")
	}
	if m.Body.size() > maxSendBytes {
		return errors.New("the files are too large to send (18 MB at most)")
	}
	return nil
}

// SendNewMail sends a new email from one connected mail account.
func (s *Service) SendNewMail(ctx context.Context, conn string, m NewMail) error {
	if err := m.Check(); err != nil {
		return err
	}
	me := s.accountOf(ctx, conn)
	if me == "" {
		return errors.New("that account is not connected")
	}
	switch store.ConnKind(conn) {
	case "gmail":
		g := s.gmailFor(conn)
		token, err := g.Token(ctx)
		if err != nil {
			return err
		}
		plan := GmailReplyPlan{To: cleanAddresses(m.To), Cc: cleanAddresses(m.Cc), Subject: strings.TrimSpace(m.Subject)}
		raw := buildMessage(plan, g.fromFor(ctx, token, me), g.asGmailSends(ctx, token, me, m.Body))
		if bcc := cleanAddresses(m.Bcc); len(bcc) > 0 {
			// Bcc goes in the header Gmail reads and strips before delivery.
			raw = append([]byte("Bcc: "+strings.Join(bcc, ", ")+"\r\n"), raw...)
		}
		payload := map[string]string{"raw": base64.RawURLEncoding.EncodeToString(raw)}
		var out map[string]any
		if err := g.do(ctx, token, http.MethodPost, "/messages/send", payload, &out); err != nil {
			return err
		}
	case "outlook":
		ms := s.microsoftFor("microsoft"+store.ConnSuffix(conn), me)
		content := strings.TrimSpace(m.Body.HTML)
		ctype := "HTML"
		if content == "" {
			content, ctype = m.Body.Text, "Text"
		}
		msg := map[string]any{
			"subject":       strings.TrimSpace(m.Subject),
			"body":          map[string]string{"contentType": ctype, "content": content},
			"toRecipients":  graphRecipients(m.To),
			"ccRecipients":  graphRecipients(m.Cc),
			"bccRecipients": graphRecipients(m.Bcc),
		}
		files := append(append([]MailFile{}, m.Body.Inline...), m.Body.Files...)
		if len(files) == 0 {
			if err := ms.do(ctx, http.MethodPost, "/me/sendMail", map[string]any{"message": msg, "saveToSentItems": true}, nil); err != nil {
				return err
			}
		} else {
			var draft struct {
				ID string `json:"id"`
			}
			if err := ms.do(ctx, http.MethodPost, "/me/messages", msg, &draft); err != nil {
				return err
			}
			for _, f := range files {
				att := map[string]any{"@odata.type": "#microsoft.graph.fileAttachment", "name": f.Name, "contentType": mimeOr(f.Mimetype),
					"contentBytes": base64.StdEncoding.EncodeToString(f.Data)}
				if f.ContentID != "" {
					att["contentId"], att["isInline"] = f.ContentID, true
				}
				if err := ms.do(ctx, http.MethodPost, "/me/messages/"+url.PathEscape(draft.ID)+"/attachments", att, nil); err != nil {
					_ = ms.do(ctx, http.MethodDelete, "/me/messages/"+url.PathEscape(draft.ID), nil, nil)
					return err
				}
			}
			if err := ms.do(ctx, http.MethodPost, "/me/messages/"+url.PathEscape(draft.ID)+"/send", nil, nil); err != nil {
				return err
			}
		}
	default:
		return errors.New("new emails are sent from Gmail or Outlook accounts")
	}
	go s.SyncSource(context.Background(), conn)
	return nil
}
