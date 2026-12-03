package inbox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Microsoft 365: Outlook mail and Teams chats, ported from equal-focus's
 * routes/oauth-microsoft.ts and services/microsoft.ts.
 *
 * One connection (the "microsoft" provider, equal-focus's Azure app, tenant
 * and scopes), two sources in the Inbox: "outlook" and "teams", filtered and
 * shown separately, as in Focus. Tokens are stored once, under "microsoft".
 *
 * Outlook: /me/messages over the window (the whole mailbox, not the Inbox
 * folder only: Focused Inbox users keep real mail in subfolders), grouped
 * into conversations; a conversation whose latest message is yours is
 * answered (the ball is with them).
 *
 * Teams: 1:1 and group chats from /me/chats with their last message; a chat
 * whose last message is yours is skipped. Chat.ReadBasic, which Focus uses,
 * gives no message text, so the history is read per chat when Graph allows
 * it (Chat.Read), and the chat is still listed from its preview otherwise.
 * Meeting chats and channel messages need admin consent and are left out,
 * as in Focus.
 */

const graphAPI = "https://graph.microsoft.com/v1.0"

// DefaultMicrosoftTenant is equal-focus's Azure tenant (single-tenant app).
const DefaultMicrosoftTenant = "9f432d01-0af8-4910-8bb4-4550d4210727"

// Same delegated scopes as equal-focus.
// Chat.Read: what was said in chats (Chat.ReadBasic lists them only). An app
// without it still signs in; Teams then says what is missing.
var microsoftScopes = []string{"openid", "profile", "email", "offline_access", "Mail.Read", "Mail.Send", "Calendars.Read", "Chat.ReadBasic", "Chat.Read"}

// microsoftExtraScopes widen what the Inbox can do: ChatMessage.Send (reply
// in Teams), Mail.ReadWrite (your own files on an Outlook reply, via a
// draft), People.Read and Contacts.Read (To/Cc autocomplete). Asked at
// sign-in, and on refresh first; an organisation that has not granted them
// refuses the refresh outright (AADSTS65001), so refresh then falls back to
// microsoftScopes rather than disconnecting an account that works.
var microsoftExtraScopes = []string{"ChatMessage.Send", "Mail.ReadWrite", "People.Read", "Contacts.Read"}

var microsoftPreviousScopes = append(append([]string{}, microsoftScopes...), microsoftExtraScopes...)

// microsoftCalendarWrite lets Dispatch create an event with guests (an invite), after the person approves it. Asked at sign-in and
// tried first on refresh; an account that has not consented to it refreshes with microsoftPreviousScopes instead, so adding it
// never takes the Outlook draft and Teams permissions away from an account that works.
const microsoftCalendarWrite = "Calendars.ReadWrite"

// microsoftSignInScopes: what sign-in asks for. Not Chat.ReadWrite (marking
// Teams chats read, starting a new chat): organisations that let people
// approve only some permissions themselves stop the whole sign-in at
// "needs admin approval" for it. An admin can grant it to the app instead;
// then every account has it without asking.
var microsoftSignInScopes = append(append([]string{}, microsoftPreviousScopes...), microsoftCalendarWrite)

// microsoftFallbackScopes: asked when an organisation refuses the sign-in
// scopes (the user saw "needs admin approval" and went back): the basics,
// reading mail and chats.
var microsoftFallbackScopes = microsoftScopes

// MicrosoftSources are the Inbox sources one Microsoft connection feeds.
var MicrosoftSources = []string{"outlook", "teams"}

func isMicrosoft(source string) bool {
	return source == "outlook" || source == "teams" || source == "microsoft"
}

func microsoftTenant(creds Credentials) string {
	if creds.Tenant != "" {
		return creds.Tenant
	}
	return DefaultMicrosoftTenant
}

func (o *OAuth) microsoftConsent(creds Credentials, state string, scopes ...string) string {
	if len(scopes) == 0 {
		scopes = microsoftSignInScopes
	}
	q := url.Values{
		"client_id":     {creds.ClientID},
		"response_type": {"code"},
		"redirect_uri":  {o.callbackURL("microsoft")},
		"response_mode": {"query"},
		"scope":         {strings.Join(scopes, " ")},
		"state":         {state},
		"prompt":        {"select_account"},
	}
	return "https://login.microsoftonline.com/" + microsoftTenant(creds) + "/oauth2/v2.0/authorize?" + q.Encode()
}

func (o *OAuth) exchangeMicrosoft(ctx context.Context, creds Credentials, code string, scopes []string) (Connected, error) {
	if len(scopes) == 0 {
		scopes = microsoftSignInScopes
	}
	form := url.Values{
		"client_id":     {creds.ClientID},
		"client_secret": {creds.ClientSecret},
		"code":          {code},
		"redirect_uri":  {o.callbackURL("microsoft")},
		"grant_type":    {"authorization_code"},
		"scope":         {strings.Join(scopes, " ")},
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Scope        string `json:"scope"`
		Error        string `json:"error"`
		Description  string `json:"error_description"`
	}
	if err := o.postForm(ctx, "https://login.microsoftonline.com/"+microsoftTenant(creds)+"/oauth2/v2.0/token", form, &tok); err != nil {
		return Connected{}, err
	}
	if tok.AccessToken == "" {
		return Connected{}, fmt.Errorf("token exchange failed: %s", firstLine(orStr(tok.Description, tok.Error)))
	}
	var me struct {
		DisplayName string `json:"displayName"`
		UPN         string `json:"userPrincipalName"`
		Mail        string `json:"mail"`
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, graphAPI+"/me", nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	if res, err := o.client().Do(req); err == nil {
		_ = json.NewDecoder(res.Body).Decode(&me)
		res.Body.Close()
	}
	email := orStr(me.Mail, me.UPN)
	return Connected{
		Source:  "microsoft",
		Account: email,
		Config:  map[string]string{"email": email, "upn": me.UPN, "displayName": me.DisplayName, "scopes": tok.Scope},
		Tokens: Tokens{
			AccessToken:  tok.AccessToken,
			RefreshToken: tok.RefreshToken,
			ExpiresAt:    time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second).UTC().Format(time.RFC3339),
		},
	}, nil
}

/**
 * MicrosoftAccessToken returns a live Graph token, refreshing it within a
 * minute of expiry. Microsoft rotates the refresh token on every use, so the
 * new one is saved too.
 */
func MicrosoftAccessToken(ctx context.Context, s Secrets, hc *http.Client, conn ...string) (string, error) {
	key := "microsoft"
	if len(conn) > 0 && conn[0] != "" {
		key = conn[0]
	}
	t, err := LoadTokens(s, key)
	if err != nil {
		return "", err
	}
	if exp, err := time.Parse(time.RFC3339, t.ExpiresAt); err == nil && time.Until(exp) > time.Minute {
		return t.AccessToken, nil
	}
	if t.RefreshToken == "" {
		return "", errors.New("Microsoft's sign-in expired; connect again")
	}
	creds, err := CredentialsFor(s, "microsoft", key)
	if err != nil {
		return "", ErrNoCredentials
	}
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	type tokenReply struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Error        string `json:"error"`
		Codes        []int  `json:"error_codes"`
	}
	refresh := func(scopes []string) (tokenReply, error) {
		form := url.Values{
			"client_id":     {creds.ClientID},
			"client_secret": {creds.ClientSecret},
			"refresh_token": {t.RefreshToken},
			"grant_type":    {"refresh_token"},
			"scope":         {strings.Join(scopes, " ")},
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://login.microsoftonline.com/"+microsoftTenant(creds)+"/oauth2/v2.0/token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := hc.Do(req)
		if err != nil {
			return tokenReply{}, err
		}
		defer res.Body.Close()
		var tok tokenReply
		_ = json.NewDecoder(res.Body).Decode(&tok)
		return tok, nil
	}
	tok, err := refresh(microsoftSignInScopes)
	if err != nil {
		return "", err
	}
	if tok.AccessToken == "" && tok.Error == "invalid_grant" {
		// Not yet consented to creating events (a sign-in from before): everything it did have.
		if tok, err = refresh(microsoftPreviousScopes); err != nil {
			return "", err
		}
	}
	if tok.AccessToken == "" && tok.Error == "invalid_grant" {
		// Not consented to the extras (another organisation): the basics.
		if tok, err = refresh(microsoftScopes); err != nil {
			return "", err
		}
	}
	if tok.AccessToken == "" {
		return "", fmt.Errorf("could not refresh Microsoft's sign-in (%s); connect again", tok.Error)
	}
	t.AccessToken = tok.AccessToken
	if tok.RefreshToken != "" {
		t.RefreshToken = tok.RefreshToken
	}
	t.ExpiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second).UTC().Format(time.RFC3339)
	_ = SaveTokens(s, key, t)
	return t.AccessToken, nil
}

// Microsoft reads Outlook and Teams for one account.
type Microsoft struct {
	Token      func(ctx context.Context) (string, error)
	HTTP       *http.Client
	Base       string
	Me         string // your address, to tell your own messages apart
	WindowDays int
	// Refresh forces a new access token (one granted before a permission
	// was added carries the old set until it expires).
	Refresh func(ctx context.Context) error
}

func (m *Microsoft) base() string {
	if m.Base != "" {
		return m.Base
	}
	return graphAPI
}

func (m *Microsoft) get(ctx context.Context, path string, q url.Values, out any) error {
	return m.getAs(ctx, path, q, out, true)
}

// getAs: text=false asks for bodies as the sender's HTML (the reader's
// Load HTML), not Outlook's plain text.
func (m *Microsoft) getAs(ctx context.Context, path string, q url.Values, out any, text bool) error {
	prefer := ""
	if text {
		prefer = `outlook.body-content-type="text"`
	}
	return m.getPrefer(ctx, path, q, out, prefer)
}

// getPrefer is a GET with Graph's Prefer header (body type, time zone).
func (m *Microsoft) getPrefer(ctx context.Context, path string, q url.Values, out any, prefer string) error {
	token, err := m.Token(ctx)
	if err != nil {
		return err
	}
	u := m.base() + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	// Message bodies as Outlook's own plain text: paragraphs, line breaks
	// and the quoted "From: … Sent: …" blocks survive, which stripping the
	// HTML ourselves flattened into one paragraph.
	if prefer != "" {
		req.Header.Set("Prefer", prefer)
	}
	hc := m.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden {
		return errForbidden
	}
	if res.StatusCode == http.StatusTooManyRequests {
		after, _ := strconv.Atoi(res.Header.Get("Retry-After"))
		return &throttledError{path: path, after: time.Duration(after) * time.Second}
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Microsoft Graph %s: HTTP %d", path, res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// throttledError is Graph saying "too many requests, try again in a moment" (429).
type throttledError struct {
	path  string
	after time.Duration
}

func (e *throttledError) Error() string {
	return fmt.Sprintf("Microsoft Graph %s: HTTP 429 (asked to wait %v)", e.path, e.after)
}

// listFilesPatiently lists one message's files, waiting out Graph's throttling (up to three tries, the
// wait it asks for but never more than four seconds) instead of silently showing the message without files.
func (m *Microsoft) listFilesPatiently(ctx context.Context, id string) []GmailAttachment {
	for try := 0; ; try++ {
		files, err := m.OutlookAttachments(ctx, id)
		var th *throttledError
		if err == nil || !errors.As(err, &th) || try >= 3 {
			return files
		}
		wait := th.after
		if wait <= 0 || wait > 4*time.Second {
			wait = 4 * time.Second
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return files
		}
	}
}

var errForbidden = errors.New("not allowed by the permissions this account granted")

func (m *Microsoft) window() time.Duration {
	d := m.WindowDays
	if d <= 0 {
		d = 7
	}
	return time.Duration(d) * 24 * time.Hour
}

type graphAddress struct {
	EmailAddress struct {
		Name    string `json:"name"`
		Address string `json:"address"`
	} `json:"emailAddress"`
}

func (a graphAddress) String() string {
	if a.EmailAddress.Name != "" && a.EmailAddress.Name != a.EmailAddress.Address {
		return fmt.Sprintf("%s <%s>", a.EmailAddress.Name, a.EmailAddress.Address)
	}
	return a.EmailAddress.Address
}

func joinAddrs(list []graphAddress) string {
	var out []string
	for _, a := range list {
		out = append(out, a.String())
	}
	return strings.Join(out, ", ")
}

type graphMessage struct {
	ID               string         `json:"id"`
	ConversationID   string         `json:"conversationId"`
	Subject          string         `json:"subject"`
	BodyPreview      string         `json:"bodyPreview"`
	Importance       string         `json:"importance"`
	IsRead           bool           `json:"isRead"`
	IsDraft          bool           `json:"isDraft"`
	HasAttachments   bool           `json:"hasAttachments"`
	ReceivedDateTime time.Time      `json:"receivedDateTime"`
	ODataType        string         `json:"@odata.type"`
	WebLink          string         `json:"webLink"`
	From             graphAddress   `json:"from"`
	To               []graphAddress `json:"toRecipients"`
	Cc               []graphAddress `json:"ccRecipients"`
	Body             struct {
		ContentType string `json:"contentType"`
		Content     string `json:"content"`
	} `json:"body"`
}

var outlookSkipSubject = regexp.MustCompile(`(?i)^(Automatic reply:|Out of Office|Recall:|Undeliverable:|Accepted:|Declined:|Tentative:)`)

// FetchOutlook lists conversations with mail in the window, one item each.
func (m *Microsoft) FetchOutlook(ctx context.Context) ([]store.InboxItem, bool, error) {
	since := time.Now().Add(-m.window()).UTC().Format(time.RFC3339)
	q := url.Values{
		"$top":     {"100"},
		"$orderby": {"receivedDateTime desc"},
		"$select":  {"id,conversationId,subject,bodyPreview,importance,isRead,isDraft,receivedDateTime,webLink,from,toRecipients,ccRecipients,body"},
		"$filter":  {"receivedDateTime ge " + since},
	}
	var msgs []graphMessage
	path, params := "/me/messages", q
	complete := true
	for page := 0; page < 5; page++ {
		var body struct {
			Value []graphMessage `json:"value"`
			Next  string         `json:"@odata.nextLink"`
		}
		if err := m.get(ctx, path, params, &body); err != nil {
			return nil, false, err
		}
		msgs = append(msgs, body.Value...)
		if body.Next == "" {
			break
		}
		if page == 4 {
			complete = false
		}
		u, err := url.Parse(body.Next)
		if err != nil {
			break
		}
		path, params = strings.TrimPrefix(u.Path, "/v1.0"), u.Query()
	}
	byConv := map[string][]graphMessage{}
	var order []string
	for _, msg := range msgs {
		if msg.IsDraft {
			continue
		}
		if _, ok := byConv[msg.ConversationID]; !ok {
			order = append(order, msg.ConversationID)
		}
		byConv[msg.ConversationID] = append(byConv[msg.ConversationID], msg)
	}
	var out []store.InboxItem
	for _, id := range order {
		if it, ok := m.outlookItem(byConv[id]); ok {
			out = append(out, it)
		}
	}
	return out, complete, nil
}

func (m *Microsoft) outlookItem(conv []graphMessage) (store.InboxItem, bool) {
	sort.Slice(conv, func(i, j int) bool { return conv[i].ReceivedDateTime.Before(conv[j].ReceivedDateTime) })
	first, latest := conv[0], conv[len(conv)-1]
	subject := strings.TrimSpace(first.Subject)
	if subject == "" {
		subject = "(No subject)"
	}
	if outlookSkipSubject.MatchString(subject) {
		return store.InboxItem{}, false
	}
	var content []string
	for _, msg := range conv {
		body := msg.Body.Content
		if strings.EqualFold(msg.Body.ContentType, "html") {
			body = htmlToText(body)
		}
		body = tidyText(body)
		if len(body) > 2000 {
			body = body[:2000]
		}
		lines := []string{"From: " + msg.From.String()}
		if to := joinAddrs(msg.To); to != "" {
			lines = append(lines, "To: "+to)
		}
		if cc := joinAddrs(msg.Cc); cc != "" {
			lines = append(lines, "Cc: "+cc)
		}
		content = append(content, fmt.Sprintf("--- %s ---\n%s\n\n%s", msg.ReceivedDateTime.Format(time.RFC1123Z), strings.Join(lines, "\n"), body))
	}
	priority := "medium"
	if latest.Importance == "high" {
		priority = "high"
	}
	sender := latest.From.EmailAddress.Name
	if sender == "" {
		sender = latest.From.EmailAddress.Address
	}
	mine := m.Me != "" && strings.EqualFold(latest.From.EmailAddress.Address, m.Me)
	return store.InboxItem{
		ID:          "outlook-conv-" + first.ConversationID,
		Source:      "outlook",
		Title:       subject,
		Summary:     strings.TrimSpace(latest.BodyPreview),
		Sender:      sender,
		Channel:     threadCount(len(conv)),
		Priority:    priority,
		Group:       "Needs Reply",
		Read:        latest.IsRead,
		ExternalID:  latest.ID,
		ExternalURL: latest.WebLink,
		FullContent: strings.Join(content, "\n\n"),
		SourceTime:  latest.ReceivedDateTime,
		Answered:    mine,
	}, true
}

type teamsChat struct {
	ID                  string    `json:"id"`
	Topic               string    `json:"topic"`
	ChatType            string    `json:"chatType"`
	WebURL              string    `json:"webUrl"`
	LastUpdatedDateTime time.Time `json:"lastUpdatedDateTime"`
	Members             []struct {
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
		UserID      string `json:"userId"`
	} `json:"members"`
	LastMessagePreview *struct {
		ID              string    `json:"id"`
		CreatedDateTime time.Time `json:"createdDateTime"`
		IsDeleted       bool      `json:"isDeleted"`
		Body            struct {
			Content     string `json:"content"`
			ContentType string `json:"contentType"`
		} `json:"body"`
		From *struct {
			User *struct {
				ID          string `json:"id"`
				DisplayName string `json:"displayName"`
			} `json:"user"`
			Application *struct {
				DisplayName string `json:"displayName"`
			} `json:"application"`
		} `json:"from"`
	} `json:"lastMessagePreview"`
}

// FetchTeams lists 1:1 and group chats whose last message is someone else's.
func (m *Microsoft) FetchTeams(ctx context.Context) ([]store.InboxItem, bool, error) {
	var body struct {
		Value []teamsChat `json:"value"`
	}
	// $orderby is not supported on /me/chats (Graph 400s); sorted here.
	if err := m.get(ctx, "/me/chats", url.Values{"$top": {"50"}, "$expand": {"members,lastMessagePreview"}}, &body); err != nil {
		if errors.Is(err, errForbidden) {
			// Chat.ReadBasic lists chats but not what was said in them
			// (lastMessagePreview needs Chat.Read). Say so, rather than
			// show an empty Teams as if nothing were waiting.
			return nil, false, errors.New("Teams needs the Chat.Read permission to see messages; ask your Azure admin to add it to the app, then reconnect")
		}
		return nil, false, err
	}
	cut := time.Now().Add(-m.window())
	me := strings.ToLower(m.Me)
	var out []store.InboxItem
	for _, chat := range body.Value {
		p := chat.LastMessagePreview
		if p == nil || p.IsDeleted {
			continue
		}
		// Meeting chats count: where a client call's follow-ups land (and
		// for some people most of their Teams). A system line ("X joined")
		// is not a message.
		meeting := chat.ChatType == "meeting" || strings.HasPrefix(chat.ID, "19:meeting_")
		if strings.Contains(p.Body.Content, "<systemEventMessage") || (p.From == nil && meeting) {
			continue
		}
		when := p.CreatedDateTime
		if when.IsZero() {
			when = chat.LastUpdatedDateTime
		}
		if when.Before(cut) {
			continue
		}
		fromName, fromMe := "Unknown", false
		if p.From != nil && p.From.User != nil {
			fromName = p.From.User.DisplayName
			for _, mem := range chat.Members {
				if mem.UserID == p.From.User.ID && strings.EqualFold(mem.Email, me) {
					fromMe = true
				}
			}
		} else if p.From != nil && p.From.Application != nil {
			fromName = p.From.Application.DisplayName
		}
		if fromMe {
			continue
		}
		preview := p.Body.Content
		if !strings.EqualFold(p.Body.ContentType, "text") {
			preview = stripTags(preview)
		}
		preview = strings.TrimSpace(preview)
		title := teamsTitle(chat, me)
		full := ""
		if !meeting {
			// Meeting chat history needs admin consent: the preview stands in.
			full = m.teamsHistory(ctx, chat.ID, me)
		}
		if full == "" {
			full = fmt.Sprintf("[%s] %s: %s", when.Local().Format("Jan 2 15:04"), fromName, preview)
		}
		folder := "Chats"
		channel := "Group: " + title
		switch {
		case meeting:
			folder, channel = "Meeting chats", "Meeting: "+title
		case chat.ChatType == "oneOnOne":
			folder, channel = "Direct messages", "Direct message"
		}
		out = append(out, store.InboxItem{
			ID:          "teams-" + chat.ID,
			Source:      "teams",
			Title:       title,
			Summary:     preview,
			Sender:      fromName,
			Channel:     channel,
			Folder:      folder,
			Priority:    "medium",
			Group:       "Needs Reply",
			ExternalID:  chat.ID + ":" + orStr(p.ID, when.Format(time.RFC3339)),
			ExternalURL: chat.WebURL,
			FullContent: full,
			SourceTime:  when,
		})
	}
	return out, true, nil
}

func teamsTitle(chat teamsChat, me string) string {
	if chat.Topic != "" {
		return chat.Topic
	}
	var names []string
	for _, mem := range chat.Members {
		if strings.EqualFold(mem.Email, me) {
			continue
		}
		names = append(names, orStr(mem.DisplayName, mem.Email))
	}
	if len(names) == 0 {
		return "Teams chat"
	}
	if len(names) > 3 {
		return strings.Join(names[:3], ", ") + fmt.Sprintf(" +%d", len(names)-3)
	}
	return strings.Join(names, ", ")
}

// teamsHistory reads the last 20 messages, oldest first, in the stored
// "[time] Who: text" form. Empty when Graph does not allow it.
func (m *Microsoft) teamsHistory(ctx context.Context, chatID, me string) string {
	var body struct {
		Value []struct {
			CreatedDateTime time.Time `json:"createdDateTime"`
			MessageType     string    `json:"messageType"`
			From            *struct {
				User *struct {
					DisplayName string `json:"displayName"`
				} `json:"user"`
			} `json:"from"`
			Body struct {
				Content     string `json:"content"`
				ContentType string `json:"contentType"`
			} `json:"body"`
		} `json:"value"`
	}
	if err := m.get(ctx, "/me/chats/"+url.PathEscape(chatID)+"/messages", url.Values{"$top": {"20"}}, &body); err != nil {
		return ""
	}
	var lines []string
	for i := len(body.Value) - 1; i >= 0; i-- {
		msg := body.Value[i]
		if msg.MessageType == "systemEventMessage" {
			continue
		}
		text := msg.Body.Content
		if !strings.EqualFold(msg.Body.ContentType, "text") {
			text = stripTags(text)
		}
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		who := "Unknown"
		if msg.From != nil && msg.From.User != nil {
			who = msg.From.User.DisplayName
		}
		lines = append(lines, fmt.Sprintf("[%s] %s: %s", msg.CreatedDateTime.Local().Format("Jan 2 15:04"), who, text))
	}
	return strings.Join(lines, "\n\n")
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

var (
	blockEnd   = regexp.MustCompile(`(?i)<br\s*/?>|</(p|div|tr|li|h[1-6]|blockquote|table)>`)
	styleBlock = regexp.MustCompile(`(?is)<(style|script|head)[^>]*>.*?</(style|script|head)>`)
	blankRuns  = regexp.MustCompile(`\n{3,}`)
	lineSpace  = regexp.MustCompile(`[ \t\x{00a0}]+`)
)

// htmlToText keeps an HTML mail's paragraphs and line breaks (a fallback:
// Graph is asked for text, but a message can still come as HTML).
func htmlToText(html string) string {
	html = styleBlock.ReplaceAllString(html, "")
	// Links keep their address (Teams, Freshdesk, Outlook): see linkText.
	html = anchorRe.ReplaceAllStringFunc(html, func(m string) string {
		p := anchorRe.FindStringSubmatch(m)
		return linkText(entities.Replace(p[1]), strings.TrimSpace(entities.Replace(tagRe.ReplaceAllString(p[2], ""))))
	})
	html = blockEnd.ReplaceAllString(html, "\n")
	// Entities only: htmlUnescape also folds whitespace, which is right for
	// a one-line snippet and wrong for a body (it joined every line).
	return entities.Replace(tagRe.ReplaceAllString(html, ""))
}

var entities = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&nbsp;", " ", "&#160;", " ")

// tidyText trims each line, keeps at most one blank line between blocks,
// and drops the "Get Outlook for iOS" footer the app adds.
func tidyText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(lineSpace.ReplaceAllString(l, " "))
		if strings.HasPrefix(lines[i], "Get Outlook for iOS") || strings.HasPrefix(lines[i], "Get Outlook for Android") {
			lines[i] = ""
		}
		// Outlook's divider above a quoted message.
		if len(lines[i]) >= 10 && strings.Trim(lines[i], "_") == "" {
			lines[i] = ""
		}
	}
	return strings.TrimSpace(blankRuns.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

// OutlookConversation reads a conversation in full for the reader: each
// message's HTML and its plain text, oldest first (the Gmail reader's shape).
func (m *Microsoft) OutlookConversation(ctx context.Context, conversationID string) ([]GmailFullMessage, error) {
	q := url.Values{
		"$filter": {"conversationId eq '" + strings.ReplaceAll(conversationID, "'", "''") + "'"},
		"$select": {"id,subject,receivedDateTime,from,toRecipients,ccRecipients,body,isDraft,hasAttachments"},
		"$top":    {"50"},
	}
	var html, text struct {
		Value []graphMessage `json:"value"`
	}
	if err := m.getAs(ctx, "/me/messages", q, &html, false); err != nil {
		return nil, err
	}
	// The plain text too, for the default view (one more call; small).
	_ = m.getAs(ctx, "/me/messages", q, &text, true)
	plain := map[string]string{}
	for _, t := range text.Value {
		plain[t.ID] = tidyText(t.Body.Content)
	}
	msgs := html.Value
	sort.Slice(msgs, func(i, j int) bool { return msgs[i].ReceivedDateTime.Before(msgs[j].ReceivedDateTime) })
	out := make([]GmailFullMessage, 0, len(msgs))
	for _, g := range msgs {
		body := g.Body.Content
		txt := plain[g.ID]
		if !strings.EqualFold(g.Body.ContentType, "html") {
			if txt == "" {
				txt = tidyText(body)
			}
			body = ""
		}
		if txt == "" && body != "" {
			txt = stripTags(body)
		}
		mine := m.Me != "" && strings.EqualFold(g.From.EmailAddress.Address, m.Me)
		out = append(out, GmailFullMessage{
			ID: g.ID, From: g.From.String(), To: joinAddrs(g.To), Cc: joinAddrs(g.Cc),
			Date: g.ReceivedDateTime.Format(time.RFC3339), HTML: body, Text: txt,
			Sent: mine && !g.IsDraft, Draft: g.IsDraft,
		})
	}
	// Only messages that say they have files cost another call, and a long thread has many of them,
	// so they run side by side (six at a time) rather than one after another. A failure here is not
	// the message's failure: the text is still shown, without the files.
	var wg sync.WaitGroup
	gate := make(chan struct{}, 6)
	for i, g := range msgs {
		if !g.HasAttachments {
			continue
		}
		wg.Add(1)
		gate <- struct{}{}
		go func(i int, id string) {
			defer wg.Done()
			defer func() { <-gate }()
			out[i].Attachments = m.listFilesPatiently(ctx, id)
		}(i, g.ID)
	}
	wg.Wait()
	// A meeting request shows your answer and takes a new one. One call each, only for those.
	for i, g := range msgs {
		if strings.HasSuffix(g.ODataType, "eventMessageRequest") && !g.IsDraft {
			out[i].Invite = m.inviteState(ctx, g.ID)
		}
	}
	return out, nil
}

// inviteState is your answer to the meeting a request message is about. If it cannot be read the buttons still show, as "none".
func (m *Microsoft) inviteState(ctx context.Context, messageID string) *Invite {
	var ev struct {
		IsCancelled    bool `json:"isCancelled"`
		ResponseStatus struct {
			Response string `json:"response"`
		} `json:"responseStatus"`
	}
	inv := &Invite{Response: "none"}
	q := url.Values{"$select": {"isCancelled,responseStatus"}}
	if err := m.getAs(ctx, "/me/messages/"+url.PathEscape(messageID)+"/event", q, &ev, false); err != nil {
		return inv
	}
	inv.Cancelled = ev.IsCancelled
	switch ev.ResponseStatus.Response {
	case "accepted", "organizer":
		inv.Response = "accepted"
	case "tentativelyAccepted":
		inv.Response = "tentative"
	case "declined":
		inv.Response = "declined"
	}
	return inv
}

// RespondInvite answers the meeting a request message is about: "accept", "tentative" or "decline". The organizer is told (sendResponse).
func (m *Microsoft) RespondInvite(ctx context.Context, messageID, answer string) error {
	verb := map[string]string{"accept": "accept", "tentative": "tentativelyAccept", "decline": "decline"}[answer]
	if verb == "" {
		return fmt.Errorf("answer must be accept, tentative or decline")
	}
	var ev struct {
		ID string `json:"id"`
	}
	if err := m.do(ctx, http.MethodGet, "/me/messages/"+url.PathEscape(messageID)+"/event?$select=id", nil, &ev); err != nil {
		if errors.Is(err, errForbidden) {
			return ErrNeedsReconnect
		}
		return err
	}
	if ev.ID == "" {
		return fmt.Errorf("this message has no meeting to answer")
	}
	err := m.do(ctx, http.MethodPost, "/me/events/"+url.PathEscape(ev.ID)+"/"+verb, map[string]any{"sendResponse": true}, nil)
	if errors.Is(err, errForbidden) {
		return ErrNeedsReconnect
	}
	return err
}

// graphAttachment is one file on an Outlook message, as Graph lists it (without its bytes).
type graphAttachment struct {
	ODataType   string `json:"@odata.type"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	Size        int    `json:"size"`
	IsInline    bool   `json:"isInline"`
	ContentID   string `json:"contentId"`
}

// OutlookAttachments lists the files on one message: name, type, size and whether it is a picture the
// body shows inline. Only real files (a "fileAttachment") are listed: an attached message or a link to a
// cloud file is not something that can be downloaded from here.
func (m *Microsoft) OutlookAttachments(ctx context.Context, messageID string) ([]GmailAttachment, error) {
	var list struct {
		Value []graphAttachment `json:"value"`
	}
	// Ask for the small properties only. With no $select Graph sends every file's bytes in the list, which
	// made a 25-message thread 100 MB and 20 seconds, and got the account throttled (429, files lost).
	// contentId belongs to fileAttachment alone, so it must be named through that type: Graph refuses a
	// bare contentId with a 400 because item and reference attachments do not have it.
	if err := m.getAs(ctx, "/me/messages/"+url.PathEscape(messageID)+"/attachments", url.Values{"$select": {"id,name,contentType,size,isInline,microsoft.graph.fileAttachment/contentId"}}, &list, false); err != nil {
		return nil, err
	}
	var out []GmailAttachment
	for _, a := range list.Value {
		if a.ODataType != "" && !strings.HasSuffix(a.ODataType, "fileAttachment") {
			continue
		}
		out = append(out, GmailAttachment{
			ID: a.ID, Name: a.Name, Mimetype: orDefault(a.ContentType, "application/octet-stream"), Size: a.Size,
			ContentID: strings.Trim(a.ContentID, "<> "), Inline: a.IsInline,
		})
	}
	return out, nil
}

// OutlookAttachment downloads one file's bytes.
func (m *Microsoft) OutlookAttachment(ctx context.Context, messageID, attachmentID string) ([]byte, error) {
	var a struct {
		ContentBytes string `json:"contentBytes"`
	}
	if err := m.getAs(ctx, "/me/messages/"+url.PathEscape(messageID)+"/attachments/"+url.PathEscape(attachmentID), nil, &a, false); err != nil {
		return nil, err
	}
	b, err := base64.StdEncoding.DecodeString(a.ContentBytes)
	if err != nil {
		return nil, errors.New("Outlook sent the file in a form that could not be read")
	}
	return b, nil
}

func orDefault(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

// microsoftNotAllowed: the sign-in was refused because of WHO is signing in, not what is asked for. Asking again for fewer
// permissions cannot help, so none of these retry.
//   - AADSTS50105: the app is set to "assignment required" and this person is not assigned to it.
//   - AADSTS50020, 50034, 90072, 900971: the account is not in the organisation this (single-tenant) app belongs to, or does not exist there.
func microsoftNotAllowed(code, desc string) bool {
	for _, s := range []string{"AADSTS50105", "AADSTS50020", "AADSTS50034", "AADSTS90072", "AADSTS900971", "is not assigned to a role"} {
		if strings.Contains(code, s) || strings.Contains(desc, s) {
			return true
		}
	}
	return false
}

// microsoftRefused: the sign-in came back refused because the organisation
// wants an admin to approve a permission (AADSTS65001 / 90094 / consent_required),
// or the user declined on the approval screen (access_denied).
func microsoftRefused(code, desc string) bool {
	if microsoftNotAllowed(code, desc) {
		return false
	}
	for _, s := range []string{"consent_required", "access_denied", "AADSTS65001", "AADSTS90094", "AADSTS90008", "admin"} {
		if strings.Contains(code, s) || strings.Contains(desc, s) {
			return true
		}
	}
	return false
}

// microsoftHint turns an organisation's refusal into what to do about it. The causes differ and so do the fixes, so each is named.
func microsoftHint(desc string) string {
	switch {
	case strings.Contains(desc, "AADSTS50105") || strings.Contains(desc, "is not assigned to a role"):
		return desc + " Your admin has limited this app to people they assign to it, and you are not one of them. Ask them to add you (Entra admin centre → Enterprise applications → the app → Users and groups → Add user/group), then sign in again."
	case microsoftNotAllowed("", desc):
		return desc + " This account is not in the organisation the app is set up for. Ask your admin to add it as a user or a guest in that organisation (Entra admin centre → Users), and to add it to the app under Enterprise applications → the app → Users and groups, then sign in again."
	case microsoftRefused("", desc):
		return desc + " Your Microsoft admin can approve the app for everyone (Entra admin centre → Enterprise applications → the app → Permissions → Grant admin consent); until then Dispatch can't sign in to this organisation."
	}
	return desc
}
