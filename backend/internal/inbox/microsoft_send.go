package inbox

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/mail"
	"net/url"
	"sort"
	"strings"
	"time"
)

/**
 * Answering Microsoft 365 from the Inbox, as Gmail is answered: an Outlook
 * conversation gets a reply-all (or a forward) and a Teams chat a message,
 * as you, from the account it came to.
 *
 * Outlook: Graph's /replyAll and /forward on the latest message, so the
 * thread, the quoted conversation and (forward) its attachments are
 * Outlook's own. Mail.Send covers that; new files need a draft and so
 * Mail.ReadWrite (see OutlookSend).
 *
 * Teams needs ChatMessage.Send, which the first sign-ins did not ask for;
 * until the account is reconnected a reply says so.
 */

func (m *Microsoft) do(ctx context.Context, method, path string, body any, out any) error {
	token, err := m.Token(ctx)
	if err != nil {
		return err
	}
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequestWithContext(ctx, method, m.base()+path, rd)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	hc := m.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized {
		return errForbidden
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.NewDecoder(res.Body).Decode(&e)
		if e.Error.Message != "" {
			return fmt.Errorf("Microsoft: %s", e.Error.Message)
		}
		return fmt.Errorf("Microsoft Graph %s: HTTP %d", path, res.StatusCode)
	}
	if out == nil || res.StatusCode == http.StatusNoContent || res.StatusCode == http.StatusAccepted {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func graphRecipients(list []string) []map[string]any {
	out := []map[string]any{}
	for _, a := range cleanAddresses(list) {
		addr, err := mail.ParseAddress(a)
		if err != nil {
			continue
		}
		out = append(out, map[string]any{"emailAddress": map[string]string{"address": addr.Address, "name": addr.Name}})
	}
	return out
}

// latestInConversation is the newest message (not a draft) in an Outlook conversation.
func (m *Microsoft) latestInConversation(ctx context.Context, conversationID string) (graphMessage, error) {
	q := url.Values{
		"$filter": {"conversationId eq '" + strings.ReplaceAll(conversationID, "'", "''") + "'"},
		"$select": {"id,subject,receivedDateTime,from,toRecipients,ccRecipients,isDraft"},
		"$top":    {"50"},
	}
	var list struct {
		Value []graphMessage `json:"value"`
	}
	if err := m.get(ctx, "/me/messages", q, &list); err != nil {
		return graphMessage{}, err
	}
	msgs := list.Value[:0]
	for _, g := range list.Value {
		if !g.IsDraft {
			msgs = append(msgs, g)
		}
	}
	if len(msgs) == 0 {
		return graphMessage{}, errors.New("the conversation is empty")
	}
	sort.Slice(msgs, func(i, j int) bool { return msgs[i].ReceivedDateTime.Before(msgs[j].ReceivedDateTime) })
	return msgs[len(msgs)-1], nil
}

// OutlookReplyPlan is who a reply-all goes to by default (without you).
func (m *Microsoft) OutlookReplyPlan(ctx context.Context, conversationID string) (ReplyRecipients, string, error) {
	g, err := m.latestInConversation(ctx, conversationID)
	if err != nil {
		return ReplyRecipients{}, "", err
	}
	me := strings.ToLower(m.Me)
	seen := map[string]bool{me: true}
	var to, cc []string
	add := func(list *[]string, a graphAddress) {
		e := strings.ToLower(a.EmailAddress.Address)
		if e == "" || seen[e] {
			return
		}
		seen[e] = true
		*list = append(*list, a.String())
	}
	if strings.EqualFold(g.From.EmailAddress.Address, m.Me) {
		// Your own message last: reply to whom you wrote.
		for _, a := range g.To {
			add(&to, a)
		}
	} else {
		add(&to, g.From)
		for _, a := range g.To {
			add(&to, a)
		}
	}
	for _, a := range g.Cc {
		add(&cc, a)
	}
	return ReplyRecipients{To: to, Cc: cc}, g.Subject, nil
}

// OutlookSend replies to everyone (mode "reply") or forwards ("forward") the
// conversation's latest message.
//
// With Mail.Send only (what these sign-ins granted), Graph's one-step
// /replyAll and /forward are what works: our text as the comment, above the
// quoted conversation Outlook adds itself, and for a forward the original's
// attachments go along. Our own new files and an edited recipient list on a
// reply need a draft first (Mail.ReadWrite), so they are used when the
// account has it and refused with a reason when it does not.
func (m *Microsoft) OutlookSend(ctx context.Context, conversationID, mode string, body MailBody, rcpt ReplyRecipients) error {
	if body.size() > maxSendBytes {
		return errors.New("the files are too large to send (18 MB at most)")
	}
	g, err := m.latestInConversation(ctx, conversationID)
	if err != nil {
		return err
	}
	comment := strings.TrimSpace(body.HTML)
	if comment == "" {
		comment = strings.ReplaceAll(html.EscapeString(strings.TrimSpace(body.Text)), "\n", "<br>")
	}
	files := append(append([]MailFile{}, body.Inline...), body.Files...)
	// Without the earlier emails, a reply goes through a reply draft whose body is only the new text (the draft keeps the
	// threading); replyAll's own shortcut always puts the conversation under the comment.
	if len(files) == 0 && !(body.NoTrail && mode != "forward") {
		req := map[string]any{"comment": comment}
		path := "/me/messages/" + url.PathEscape(g.ID) + "/replyAll"
		if mode == "forward" {
			path = "/me/messages/" + url.PathEscape(g.ID) + "/forward"
			to := graphRecipients(append(append([]string{}, rcpt.To...), rcpt.Cc...))
			if len(to) == 0 {
				return errors.New("say who to forward it to")
			}
			req["toRecipients"] = to
		} else if len(rcpt.To)+len(rcpt.Cc) > 0 {
			// replyAll goes to the thread's people; an edited list is sent as
			// a message with those recipients (Graph applies it to the reply).
			to, cc := graphRecipients(rcpt.To), graphRecipients(rcpt.Cc)
			if len(to) == 0 && len(cc) > 0 {
				to, cc = cc, []map[string]any{}
			}
			if len(to) == 0 {
				return errors.New("add at least one recipient")
			}
			req["message"] = map[string]any{"toRecipients": to, "ccRecipients": cc}
		}
		return m.do(ctx, http.MethodPost, path, req, nil)
	}
	return m.sendViaDraft(ctx, g, mode, comment, files, rcpt, body.NoTrail && mode != "forward")
}

// sendViaDraft is the reply or forward with our own files: a draft, the
// files on it, then send. Needs Mail.ReadWrite.
func (m *Microsoft) sendViaDraft(ctx context.Context, g graphMessage, mode, comment string, files []MailFile, rcpt ReplyRecipients, noTrail bool) error {
	action := "/createReplyAll"
	if mode == "forward" {
		action = "/createForward"
	}
	var draft struct {
		ID   string `json:"id"`
		Body struct {
			Content string `json:"content"`
		} `json:"body"`
	}
	if err := m.do(ctx, http.MethodPost, "/me/messages/"+url.PathEscape(g.ID)+action, map[string]any{}, &draft); err != nil {
		if errors.Is(err, errForbidden) {
			return errors.New("sending files, or sending without the earlier emails, needs Outlook's Mail.ReadWrite permission, which this sign-in does not have: keep the earlier emails and send without files, or reconnect after it is added to the app")
		}
		return err
	}
	if draft.ID == "" {
		return errors.New("Outlook did not make a draft to send")
	}
	cleanup := func(err error) error {
		_ = m.do(ctx, http.MethodDelete, "/me/messages/"+url.PathEscape(draft.ID), nil, nil)
		return err
	}
	content := comment + "<br>" + draft.Body.Content
	if noTrail {
		content = comment
	}
	patch := map[string]any{"body": map[string]string{"contentType": "HTML", "content": content}}
	if len(rcpt.To)+len(rcpt.Cc) > 0 {
		to, cc := graphRecipients(rcpt.To), graphRecipients(rcpt.Cc)
		if len(to) == 0 && len(cc) > 0 {
			to, cc = cc, []map[string]any{}
		}
		if len(to) == 0 {
			return cleanup(errors.New("add at least one recipient"))
		}
		patch["toRecipients"], patch["ccRecipients"] = to, cc
	}
	if err := m.do(ctx, http.MethodPatch, "/me/messages/"+url.PathEscape(draft.ID), patch, nil); err != nil {
		return cleanup(err)
	}
	for _, f := range files {
		att := map[string]any{
			"@odata.type":  "#microsoft.graph.fileAttachment",
			"name":         f.Name,
			"contentType":  mimeOr(f.Mimetype),
			"contentBytes": base64.StdEncoding.EncodeToString(f.Data),
		}
		if f.ContentID != "" {
			att["contentId"], att["isInline"] = f.ContentID, true
		}
		if err := m.do(ctx, http.MethodPost, "/me/messages/"+url.PathEscape(draft.ID)+"/attachments", att, nil); err != nil {
			return cleanup(fmt.Errorf("attaching %s: %w", f.Name, err))
		}
	}
	return m.do(ctx, http.MethodPost, "/me/messages/"+url.PathEscape(draft.ID)+"/send", nil, nil)
}

// TeamsSend posts a message as you in the chat.
func (m *Microsoft) TeamsSend(ctx context.Context, chatID, text string) error {
	content := strings.ReplaceAll(html.EscapeString(strings.TrimSpace(text)), "\n", "<br>")
	err := m.do(ctx, http.MethodPost, "/chats/"+url.PathEscape(chatID)+"/messages", map[string]any{
		"body": map[string]string{"contentType": "html", "content": content},
	}, nil)
	if errors.Is(err, errForbidden) {
		return errors.New("replying in Teams needs the ChatMessage.Send permission: reconnect this Microsoft account in Preferences → Connectors")
	}
	return err
}

// OutlookPeople are the people this account works with (Graph /me/people,
// ranked by Microsoft by how much you interact) and its saved contacts, as
// name and address. Needs People.Read / Contacts.Read; without them, empty.
func (m *Microsoft) OutlookPeople(ctx context.Context) ([][2]string, error) {
	var out [][2]string
	seen := map[string]bool{}
	add := func(name, addr string) {
		a := strings.ToLower(strings.TrimSpace(addr))
		if a == "" || !strings.Contains(a, "@") || seen[a] || strings.EqualFold(a, m.Me) {
			return
		}
		seen[a] = true
		out = append(out, [2]string{strings.TrimSpace(name), a})
	}
	var people struct {
		Value []struct {
			DisplayName  string `json:"displayName"`
			ScoredEmails []struct {
				Address string `json:"address"`
			} `json:"scoredEmailAddresses"`
		} `json:"value"`
	}
	err := m.get(ctx, "/me/people", url.Values{"$top": {"500"}, "$select": {"displayName,scoredEmailAddresses"}}, &people)
	if errors.Is(err, errForbidden) && m.Refresh != nil {
		// A token from before the permission was granted: fetch a new one, once.
		if m.Refresh(ctx) == nil {
			err = m.get(ctx, "/me/people", url.Values{"$top": {"500"}, "$select": {"displayName,scoredEmailAddresses"}}, &people)
		}
	}
	if err != nil && !errors.Is(err, errForbidden) {
		return out, err
	}
	for _, p := range people.Value {
		for _, e := range p.ScoredEmails {
			add(p.DisplayName, e.Address)
		}
	}
	next := "/me/contacts"
	q := url.Values{"$top": {"500"}, "$select": {"displayName,emailAddresses"}}
	for page := 0; page < 10 && next != ""; page++ {
		var contacts struct {
			Value []struct {
				DisplayName string `json:"displayName"`
				Emails      []struct {
					Name    string `json:"name"`
					Address string `json:"address"`
				} `json:"emailAddresses"`
			} `json:"value"`
			Next string `json:"@odata.nextLink"`
		}
		if err := m.get(ctx, next, q, &contacts); err != nil {
			if errors.Is(err, errForbidden) {
				break
			}
			return out, err
		}
		for _, c := range contacts.Value {
			for _, e := range c.Emails {
				add(c.DisplayName, e.Address)
			}
		}
		next, q = "", nil
		if contacts.Next != "" {
			if u, err := url.Parse(contacts.Next); err == nil {
				next = strings.TrimPrefix(u.Path, "/v1.0")
				q = u.Query()
			}
		}
	}
	return out, nil
}
