package inbox

import (
	"context"
	"encoding/base64"
	"errors"
	"html"
	"net/http"
	"net/url"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Saving an email as a draft in the person's own mail account, not sending it.
 *
 * What the pet proposes ("email Priya...", "reply to Sid...") can be sent or
 * kept as a draft to finish in Gmail or Outlook. Nothing here reaches anyone:
 * Gmail drafts.create and Outlook's draft message both stay in the Drafts
 * folder until the person sends them from there.
 *
 *   SaveNewMailDraft    a new email (to, subject, text) as a draft.
 *   SaveReplyMailDraft  a reply-all on an Inbox item's thread, as a draft in
 *                       that thread (Gmail) or Outlook's own reply draft.
 *
 * Gmail's gmail.modify scope already covers drafts, and Outlook's draft
 * message needs Mail.ReadWrite: an account without it gets a plain reason.
 */

// DraftSaved says where the draft went, for the confirmation line.
type DraftSaved struct {
	Account string   `json:"account"`
	Kind    string   `json:"kind"` // gmail or outlook
	To      []string `json:"to,omitempty"`
}

// SaveNewMailDraft keeps a new email as a draft in one connected mail account.
func (s *Service) SaveNewMailDraft(ctx context.Context, conn string, m NewMail) (DraftSaved, error) {
	if strings.TrimSpace(m.Subject) == "" && strings.TrimSpace(m.Body.Text) == "" {
		return DraftSaved{}, errors.New("write a subject or a message")
	}
	if m.Body.size() > maxSendBytes {
		return DraftSaved{}, errors.New("the files are too large (18 MB at most)")
	}
	me := s.accountOf(ctx, conn)
	if me == "" {
		return DraftSaved{}, errors.New("that account is not connected")
	}
	out := DraftSaved{Account: me, Kind: store.ConnKind(conn), To: cleanAddresses(m.To)}
	switch out.Kind {
	case "gmail":
		g := s.gmailFor(conn)
		token, err := g.Token(ctx)
		if err != nil {
			return out, err
		}
		plan := GmailReplyPlan{To: cleanAddresses(m.To), Cc: cleanAddresses(m.Cc), Subject: strings.TrimSpace(m.Subject)}
		// Your Gmail signature under it, as HTML, so it shows (with its logo) in Gmail and in the editor here.
		raw := buildMessage(plan, g.fromFor(ctx, token, me), withSignature(m.Body, g.signatureFor(ctx, token, me)))
		if bcc := cleanAddresses(m.Bcc); len(bcc) > 0 {
			raw = append([]byte("Bcc: "+strings.Join(bcc, ", ")+"\r\n"), raw...)
		}
		req := map[string]any{"message": map[string]string{"raw": base64.RawURLEncoding.EncodeToString(raw)}}
		if err := g.do(ctx, token, http.MethodPost, "/drafts", req, nil); err != nil {
			return out, err
		}
		go s.SyncSource(context.WithoutCancel(ctx), conn)
	case "outlook":
		ms := s.microsoftFor("microsoft"+store.ConnSuffix(conn), me)
		content, ctype := strings.TrimSpace(m.Body.HTML), "HTML"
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
		var made struct {
			ID string `json:"id"`
		}
		// POST /me/messages makes a draft and sends nothing.
		if err := ms.do(ctx, http.MethodPost, "/me/messages", msg, &made); err != nil {
			return out, draftScopeError(err)
		}
		for _, f := range append(append([]MailFile{}, m.Body.Inline...), m.Body.Files...) {
			att := map[string]any{"@odata.type": "#microsoft.graph.fileAttachment", "name": f.Name, "contentType": mimeOr(f.Mimetype), "contentBytes": base64.StdEncoding.EncodeToString(f.Data)}
			if f.ContentID != "" {
				att["contentId"], att["isInline"] = f.ContentID, true
			}
			if err := ms.do(ctx, http.MethodPost, "/me/messages/"+url.PathEscape(made.ID)+"/attachments", att, nil); err != nil {
				_ = ms.do(ctx, http.MethodDelete, "/me/messages/"+url.PathEscape(made.ID), nil, nil)
				return out, err
			}
		}
		go s.SyncSource(context.WithoutCancel(ctx), conn)
	default:
		return out, errors.New("drafts are kept in Gmail or Outlook accounts")
	}
	return out, nil
}

// SaveReplyMailDraft keeps a reply-all on an Inbox email item as a draft in its thread.
func (s *Service) SaveReplyMailDraft(ctx context.Context, itemID string, body MailBody) (DraftSaved, error) {
	if strings.TrimSpace(body.Text) == "" && strings.TrimSpace(body.HTML) == "" {
		return DraftSaved{}, errors.New("the reply is empty")
	}
	base, suffix := store.SplitItemID(itemID)
	switch {
	case strings.HasPrefix(base, "gmail-thread-"):
		threadID, conn, me, err := s.gmailTarget(ctx, itemID)
		if err != nil {
			return DraftSaved{}, err
		}
		if me == "" {
			return DraftSaved{}, errors.New("Gmail account unknown: reconnect Gmail")
		}
		g := s.gmailFor(conn)
		plan, err := g.PlanReply(ctx, threadID, me)
		if err != nil {
			return DraftSaved{Account: me, Kind: "gmail"}, err
		}
		token, err := g.Token(ctx)
		if err != nil {
			return DraftSaved{Account: me, Kind: "gmail"}, err
		}
		// A saved DRAFT carries only the new text, not the earlier emails: with the whole trail pasted in, a long
		// thread made the draft huge and the editor and the senders refused it as too long. Gmail still threads it
		// under the conversation (In-Reply-To, References, threadId). A reply that is SENT still carries the trail.
		raw := buildMessage(plan, g.fromFor(ctx, token, me), withSignature(body, g.signatureFor(ctx, token, me)))
		req := map[string]any{"message": map[string]string{"raw": base64.RawURLEncoding.EncodeToString(raw), "threadId": plan.ThreadID}}
		if err := g.do(ctx, token, http.MethodPost, "/drafts", req, nil); err != nil {
			return DraftSaved{Account: me, Kind: "gmail"}, err
		}
		// The thread now has a draft: drop the reader's kept copy and read the account again, so the list's
		// "Draft" tag and the Drafts view show it without waiting for the next scheduled sync.
		forgetThread(conn, threadID)
		go s.SyncSource(context.WithoutCancel(ctx), conn)
		return DraftSaved{Account: me, Kind: "gmail", To: plan.To}, nil
	case strings.HasPrefix(base, "outlook-conv-"):
		convID := strings.TrimPrefix(base, "outlook-conv-")
		me := s.accountOf(ctx, "outlook"+suffix)
		ms := s.microsoftFor("microsoft"+suffix, me)
		to, err := ms.OutlookSaveReplyDraft(ctx, convID, body)
		if err == nil {
			go s.SyncSource(context.WithoutCancel(ctx), "outlook"+suffix)
		}
		return DraftSaved{Account: me, Kind: "outlook", To: to}, draftScopeError(err)
	}
	return DraftSaved{}, errors.New("this item is not an email thread, so there is no draft to keep")
}

// OutlookSaveReplyDraft makes Outlook's own reply-all draft on the conversation's
// latest message, with only our text in it (no quoted thread), and leaves it unsent.
func (m *Microsoft) OutlookSaveReplyDraft(ctx context.Context, conversationID string, body MailBody) ([]string, error) {
	g, err := m.latestInConversation(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	comment := strings.TrimSpace(body.HTML)
	if comment == "" {
		comment = strings.ReplaceAll(html.EscapeString(strings.TrimSpace(body.Text)), "\n", "<br>")
	}
	var draft struct {
		ID   string `json:"id"`
		Body struct {
			Content string `json:"content"`
		} `json:"body"`
		To []graphAddress `json:"toRecipients"`
	}
	if err := m.do(ctx, http.MethodPost, "/me/messages/"+url.PathEscape(g.ID)+"/createReplyAll", map[string]any{}, &draft); err != nil {
		return nil, err
	}
	if draft.ID == "" {
		return nil, errors.New("Outlook did not make a draft")
	}
	// Only our text. Outlook's own reply-all draft arrives with the whole conversation quoted in its body, and keeping it
	// made a saved draft huge on a long thread (too long to save or edit). The draft is still a reply in the same
	// conversation (it is made by createReplyAll, so its recipients, subject and threading are Outlook's own). A reply
	// that is SENT still carries the thread (microsoft_send.go).
	patch := map[string]any{"body": map[string]string{"contentType": "HTML", "content": comment}}
	if err := m.do(ctx, http.MethodPatch, "/me/messages/"+url.PathEscape(draft.ID), patch, nil); err != nil {
		_ = m.do(ctx, http.MethodDelete, "/me/messages/"+url.PathEscape(draft.ID), nil, nil)
		return nil, err
	}
	var to []string
	for _, a := range draft.To {
		to = append(to, a.String())
	}
	return to, nil
}

// draftScopeError turns Outlook's refusal into what to do about it.
func draftScopeError(err error) error {
	if errors.Is(err, errForbidden) {
		return errors.New("saving a draft in Outlook needs the Mail.ReadWrite permission, which this sign-in does not have: send it instead, or reconnect after it is added to the app")
	}
	return err
}
