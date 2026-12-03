package inbox

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
)

/**
 * Editing an Outlook draft from the Inbox, as a Gmail one is: the draft saved
 * on a conversation (in Outlook, on a phone, or by an agent) opens with its
 * text, recipients and files, is saved back in place (still a draft in
 * Outlook), sent as it stands, or deleted.
 *
 * Graph keeps a draft's id when it changes, so the id the reader showed is
 * good for Edit, Send and Discard. Needs Mail.ReadWrite, as sending with
 * files does; without it the error says so.
 */

// ErrNotOutlookDraft: the id is not a draft (it was sent, or deleted in Outlook).
var ErrNotOutlookDraft = errors.New("that draft is gone from Outlook (sent or deleted there)")

func needsReadWrite(err error) error {
	if errors.Is(err, errForbidden) {
		return errors.New("changing an Outlook draft needs the Mail.ReadWrite permission, which this sign-in does not have: reconnect Microsoft in Preferences → Connectors")
	}
	return err
}

func (m *Microsoft) draftMessage(ctx context.Context, id string, asText bool) (graphMessage, error) {
	var g graphMessage
	q := url.Values{"$select": {"id,conversationId,subject,isDraft,from,toRecipients,ccRecipients,body"}}
	if err := m.getAs(ctx, "/me/messages/"+url.PathEscape(id), q, &g, asText); err != nil {
		if strings.Contains(err.Error(), "404") || strings.Contains(strings.ToLower(err.Error()), "not found") {
			return g, ErrNotOutlookDraft
		}
		return g, err
	}
	if !g.IsDraft {
		return g, ErrNotOutlookDraft
	}
	return g, nil
}

func addrList(list []graphAddress) []string {
	out := []string{}
	for _, a := range list {
		out = append(out, a.String())
	}
	return out
}

// OutlookDraft reads a draft to edit.
func (m *Microsoft) OutlookDraft(ctx context.Context, id string) (GmailDraft, error) {
	g, err := m.draftMessage(ctx, id, false)
	if err != nil {
		return GmailDraft{}, err
	}
	d := GmailDraft{DraftID: g.ID, MessageID: g.ID, To: addrList(g.To), Cc: addrList(g.Cc), Subject: g.Subject}
	if strings.EqualFold(g.Body.ContentType, "html") {
		d.HTML = g.Body.Content
		d.Text = stripTags(g.Body.Content)
	} else {
		d.Text = tidyText(g.Body.Content)
	}
	if t, err := m.draftMessage(ctx, id, true); err == nil && strings.TrimSpace(t.Body.Content) != "" {
		d.Text = tidyText(t.Body.Content)
	}
	d.Files, _ = m.OutlookAttachments(ctx, id)
	return d, nil
}

// OutlookSaveDraft writes the edited draft back, and sends it when send is set.
func (m *Microsoft) OutlookSaveDraft(ctx context.Context, id string, body MailBody, rcpt ReplyRecipients, send bool) error {
	if body.size() > maxSendBytes {
		return errors.New("the files are too large to send (18 MB at most)")
	}
	if _, err := m.draftMessage(ctx, id, false); err != nil {
		return err
	}
	to, cc := graphRecipients(rcpt.To), graphRecipients(rcpt.Cc)
	if len(to) == 0 && len(cc) > 0 {
		to, cc = cc, []map[string]any{}
	}
	if send && len(to) == 0 {
		return errors.New("add at least one recipient")
	}
	content := strings.TrimSpace(body.HTML)
	if content == "" {
		content = strings.ReplaceAll(html.EscapeString(strings.TrimSpace(body.Text)), "\n", "<br>")
	}
	path := "/me/messages/" + url.PathEscape(id)
	patch := map[string]any{
		"body":         map[string]string{"contentType": "HTML", "content": content},
		"toRecipients": to, "ccRecipients": cc,
	}
	if err := m.do(ctx, http.MethodPatch, path, patch, nil); err != nil {
		return needsReadWrite(err)
	}
	// Its own files stay unless the editor dropped them; the new ones are added.
	have, _ := m.OutlookAttachments(ctx, id)
	for _, a := range have {
		if keepFile(body, a) {
			continue
		}
		if err := m.do(ctx, http.MethodDelete, path+"/attachments/"+url.PathEscape(a.ID), nil, nil); err != nil {
			return fmt.Errorf("removing %s: %w", a.Name, err)
		}
	}
	for _, f := range append(append([]MailFile{}, body.Inline...), body.Files...) {
		att := map[string]any{
			"@odata.type":  "#microsoft.graph.fileAttachment",
			"name":         f.Name,
			"contentType":  mimeOr(f.Mimetype),
			"contentBytes": base64.StdEncoding.EncodeToString(f.Data),
		}
		if f.ContentID != "" {
			att["contentId"], att["isInline"] = f.ContentID, true
		}
		if err := m.do(ctx, http.MethodPost, path+"/attachments", att, nil); err != nil {
			return fmt.Errorf("attaching %s: %w", f.Name, err)
		}
	}
	if !send {
		return nil
	}
	return m.do(ctx, http.MethodPost, path+"/send", nil, nil)
}

// OutlookSendDraft sends the draft as Outlook has it (the earlier emails are already under it).
func (m *Microsoft) OutlookSendDraft(ctx context.Context, id string) error {
	g, err := m.draftMessage(ctx, id, false)
	if err != nil {
		return err
	}
	if len(g.To)+len(g.Cc) == 0 {
		return errors.New("the draft has no recipients: edit it to add some")
	}
	return needsReadWrite(m.do(ctx, http.MethodPost, "/me/messages/"+url.PathEscape(id)+"/send", nil, nil))
}

// OutlookDeleteDraft deletes the draft in Outlook (only a draft: never a received message).
func (m *Microsoft) OutlookDeleteDraft(ctx context.Context, id string) error {
	if _, err := m.draftMessage(ctx, id, false); err != nil {
		return err
	}
	return needsReadWrite(m.do(ctx, http.MethodDelete, "/me/messages/"+url.PathEscape(id), nil, nil))
}
