package inbox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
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
 * Freshdesk: a team's support tickets as Inbox items. A shared source: one
 * connection (a helpdesk and an agent's API key) serves everyone who can see
 * the Inbox, which is what lets it run on the hosted Manager too
 * (SharedSources), unlike your own mail and chats.
 *
 *   One item per open ticket, id `freshdesk-<ticketId>`. Folder by who has
 *   it: Assigned to me, Unassigned, Assigned to others. The ball is with the
 *   customer (Answered) when the ticket is Pending or an agent answered after
 *   the customer last wrote. External id is the customer's last message
 *   time, so a new message from them brings a done ticket back; an agent's
 *   private note does not.
 *
 *   Resolved and closed tickets leave the Inbox. A reply here is a public
 *   reply on the ticket; done resolves it there when "done at the source" is
 *   on for the account.
 *
 * One API call per page of 100 tickets (requester, stats and description
 * included), so a sync stays well inside Freshdesk's per-minute limits; the
 * conversation is read only when a ticket is opened.
 */

// freshdeskBaseURL is the API root for a helpdesk ("acme.freshdesk.com").
// Tests point it at a local server. A connect starts a sync in the background,
// so a test can reset this while that sync still reads it: the lock keeps that
// from being a data race.
var (
	freshdeskBaseMu  sync.RWMutex
	freshdeskBaseFor = func(domain string) string { return "https://" + domain + "/api/v2" }
)

func freshdeskBase(domain string) string {
	freshdeskBaseMu.RLock()
	defer freshdeskBaseMu.RUnlock()
	return freshdeskBaseFor(domain)
}

// SetFreshdeskBaseForTest points every Freshdesk call at a test server ("" resets).
func SetFreshdeskBaseForTest(base string) {
	freshdeskBaseMu.Lock()
	defer freshdeskBaseMu.Unlock()
	if base == "" {
		freshdeskBaseFor = func(domain string) string { return "https://" + domain + "/api/v2" }
		return
	}
	freshdeskBaseFor = func(string) string { return base }
}

var freshdeskDomainRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}\.freshdesk\.com$`)

// FreshdeskDomain normalises what was typed ("acme", "https://acme.freshdesk.com/a/tickets")
// to the helpdesk's host, or says why it cannot.
func FreshdeskDomain(raw string) (string, error) {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.TrimPrefix(strings.TrimPrefix(d, "https://"), "http://")
	if i := strings.IndexAny(d, "/?#"); i >= 0 {
		d = d[:i]
	}
	if d != "" && !strings.Contains(d, ".") {
		d += ".freshdesk.com"
	}
	if !freshdeskDomainRe.MatchString(d) {
		return "", errors.New("enter your helpdesk's address, like yourcompany.freshdesk.com")
	}
	return d, nil
}

// Freshdesk talks to one helpdesk with one agent's API key.
type Freshdesk struct {
	Domain     string
	Key        func() (string, error)
	HTTP       *http.Client
	WindowDays int
	// Me is the connected agent's id (from the connect), for "Assigned to me".
	Me int64
	// Shared: the hosted Manager, where the key's owner is not the person
	// reading. Folders are Unassigned / Assigned (to a named agent) instead
	// of mine / others'.
	Shared bool
}

func (f *Freshdesk) client() *http.Client {
	if f.HTTP != nil {
		return f.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// call does one request; out may be nil.
func (f *Freshdesk) call(ctx context.Context, method, path string, body, out any) error {
	key, err := f.Key()
	if err != nil || key == "" {
		return errors.New("not connected to Freshdesk")
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, freshdeskBase(f.Domain)+path, rd)
	if err != nil {
		return err
	}
	// Freshdesk's API key is the user name of Basic auth; the password is ignored.
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(key+":X")))
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := f.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return errors.New("Freshdesk refused the API key: reconnect Freshdesk in Preferences → Connectors")
	case res.StatusCode == http.StatusTooManyRequests:
		return fmt.Errorf("Freshdesk is rate limiting (try again in %s s)", orStr(res.Header.Get("Retry-After"), "60"))
	case res.StatusCode >= 300:
		var e struct {
			Description string `json:"description"`
			Message     string `json:"message"`
			Errors      []struct {
				Field   string `json:"field"`
				Message string `json:"message"`
			} `json:"errors"`
		}
		_ = json.Unmarshal(raw, &e)
		msg := orStr(e.Message, orStr(e.Description, res.Status))
		if len(e.Errors) > 0 {
			msg += ": " + strings.TrimSpace(e.Errors[0].Field+" "+e.Errors[0].Message)
		}
		return fmt.Errorf("Freshdesk: %s", msg)
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

type freshdeskTicket struct {
	ID              int64  `json:"id"`
	Subject         string `json:"subject"`
	Status          int    `json:"status"`
	Priority        int    `json:"priority"`
	ResponderID     *int64 `json:"responder_id"`
	GroupID         *int64 `json:"group_id"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
	DescriptionText string `json:"description_text"`
	// Description is the HTML: its paragraphs and quoted thread are what
	// description_text flattens into one line.
	Description string `json:"description"`
	Requester   *struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	} `json:"requester"`
	Stats *struct {
		AgentRespondedAt     *string `json:"agent_responded_at"`
		RequesterRespondedAt *string `json:"requester_responded_at"`
	} `json:"stats"`
}

// Freshdesk's built-in statuses; helpdesks may add their own (6 and up),
// which count as open.
const (
	fdOpen     = 2
	fdPending  = 3
	fdResolved = 4
	fdClosed   = 5
)

var fdStatusName = map[int]string{fdOpen: "Open", fdPending: "Pending", fdResolved: "Resolved", fdClosed: "Closed"}
var fdPriorityName = map[int]string{1: "Low", 2: "Medium", 3: "High", 4: "Urgent"}

// Freshdesk folders.
const (
	FreshdeskMine       = "Assigned to me"
	FreshdeskUnassigned = "Unassigned"
	FreshdeskOthers     = "Assigned to others"
	FreshdeskAssigned   = "Assigned"
)

// Fetch reads the tickets updated in the window that are still open.
func (f *Freshdesk) Fetch(ctx context.Context) ([]store.InboxItem, bool, error) {
	days := f.WindowDays
	if days <= 0 {
		// Support tickets live longer than chats: a month by default.
		days = 30
	}
	since := time.Now().AddDate(0, 0, -days).UTC().Format(time.RFC3339)
	groups := f.groupNames(ctx)
	agents := f.agentNames(ctx)
	var out []store.InboxItem
	complete := true
	const pages = 5
	for page := 1; page <= pages; page++ {
		q := url.Values{
			"updated_since": {since},
			"include":       {"requester,stats,description"},
			"order_by":      {"updated_at"},
			"order_type":    {"desc"},
			"per_page":      {"100"},
			"page":          {strconv.Itoa(page)},
		}
		var batch []freshdeskTicket
		if err := f.call(ctx, http.MethodGet, "/tickets?"+q.Encode(), nil, &batch); err != nil {
			if page == 1 {
				return nil, false, err
			}
			complete = false
			break
		}
		for _, t := range batch {
			if t.Status == fdResolved || t.Status == fdClosed {
				continue
			}
			out = append(out, f.item(t, groups, agents))
		}
		if len(batch) < 100 {
			break
		}
		if page == pages {
			complete = false
		}
	}
	return out, complete, nil
}

// groupNames: the helpdesk's groups, for the channel line (best effort:
// an agent without access to the list just sees no group names).
func (f *Freshdesk) groupNames(ctx context.Context) map[int64]string {
	var gs []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	out := map[int64]string{}
	if err := f.call(ctx, http.MethodGet, "/groups?per_page=100", nil, &gs); err == nil {
		for _, g := range gs {
			out[g.ID] = g.Name
		}
	}
	return out
}

// agentNames: the helpdesk's agents, to say who has a ticket (best effort).
func (f *Freshdesk) agentNames(ctx context.Context) map[int64]string {
	out := map[int64]string{}
	for page := 1; page <= 3; page++ {
		var as []struct {
			ID      int64 `json:"id"`
			Contact struct {
				Name  string `json:"name"`
				Email string `json:"email"`
			} `json:"contact"`
		}
		if err := f.call(ctx, http.MethodGet, fmt.Sprintf("/agents?per_page=100&page=%d", page), nil, &as); err != nil {
			break
		}
		for _, a := range as {
			out[a.ID] = orStr(a.Contact.Name, a.Contact.Email)
		}
		if len(as) < 100 {
			break
		}
	}
	return out
}

func fdTime(p *string) time.Time {
	if p == nil {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339, *p)
	return t
}

func (f *Freshdesk) item(t freshdeskTicket, groups, agents map[int64]string) store.InboxItem {
	created, _ := time.Parse(time.RFC3339, t.CreatedAt)
	updated, _ := time.Parse(time.RFC3339, t.UpdatedAt)
	var agentAt, requesterAt time.Time
	if t.Stats != nil {
		agentAt, requesterAt = fdTime(t.Stats.AgentRespondedAt), fdTime(t.Stats.RequesterRespondedAt)
	}
	// The customer's last word: when they wrote, or opened the ticket.
	lastCustomer := created
	if requesterAt.After(lastCustomer) {
		lastCustomer = requesterAt
	}
	folder, assignee := FreshdeskUnassigned, ""
	if t.ResponderID != nil && *t.ResponderID != 0 {
		assignee = agents[*t.ResponderID]
		switch {
		case f.Shared:
			folder = FreshdeskAssigned
		case f.Me != 0 && *t.ResponderID == f.Me:
			folder = FreshdeskMine
		default:
			folder = FreshdeskOthers
		}
	}
	who, email := "", ""
	if t.Requester != nil {
		who, email = t.Requester.Name, t.Requester.Email
	}
	from := orStr(who, email)
	if who != "" && email != "" {
		from = fmt.Sprintf("%s <%s>", who, email)
	}
	group := ""
	if t.GroupID != nil {
		group = groups[*t.GroupID]
	}
	status := orStr(fdStatusName[t.Status], "Open")
	facts := []string{fmt.Sprintf("Ticket #%d", t.ID), status, orStr(fdPriorityName[t.Priority], "Medium") + " priority"}
	if group != "" {
		facts = append(facts, group)
	}
	if assignee != "" {
		facts = append(facts, "Assigned to "+assignee)
	} else {
		facts = append(facts, folder)
	}
	desc := freshdeskText(t.Description, t.DescriptionText)
	content := "From: " + orStr(from, "Customer") + "\n" + strings.Join(facts, " · ")
	if desc != "" {
		content += "\n\n" + truncate(desc, 4000)
	}
	priority := "medium"
	switch {
	case t.Priority >= 3:
		priority = "high"
	case t.Priority == 1:
		priority = "low"
	}
	channel := "Freshdesk"
	if group != "" {
		channel = group
	}
	return store.InboxItem{
		ID:          fmt.Sprintf("freshdesk-%d", t.ID),
		Source:      "freshdesk",
		Title:       truncate(fmt.Sprintf("#%d %s", t.ID, t.Subject), 160),
		Summary:     truncate(orStr(desc, t.Subject), 280),
		Sender:      orStr(who, email),
		Channel:     channel,
		Folder:      folder,
		Priority:    priority,
		Group:       folder,
		ExternalID:  lastCustomer.UTC().Format(time.RFC3339),
		ExternalURL: fmt.Sprintf("https://%s/a/tickets/%d", f.Domain, t.ID),
		FullContent: content,
		SourceTime:  updated,
		// Pending is "waiting on the customer"; an agent answering after the
		// customer last wrote means the same.
		Answered: t.Status == fdPending || (!agentAt.IsZero() && agentAt.After(lastCustomer)),
	}
}

// Me is the agent the key belongs to: id, name and email.
func (f *Freshdesk) WhoAmI(ctx context.Context) (id int64, name, email string, err error) {
	var me struct {
		ID      int64 `json:"id"`
		Contact struct {
			Name  string `json:"name"`
			Email string `json:"email"`
		} `json:"contact"`
	}
	if err := f.call(ctx, http.MethodGet, "/agents/me", nil, &me); err != nil {
		return 0, "", "", err
	}
	if me.ID == 0 {
		return 0, "", "", errors.New("Freshdesk did not say whose key this is")
	}
	return me.ID, me.Contact.Name, me.Contact.Email, nil
}

type freshdeskConversation struct {
	ID        int64  `json:"id"`
	Body      string `json:"body"`
	BodyText  string `json:"body_text"`
	Incoming  bool   `json:"incoming"`
	Private   bool   `json:"private"`
	UserID    int64  `json:"user_id"`
	FromEmail string `json:"from_email"`
	CreatedAt string `json:"created_at"`
}

// Conversation is the ticket as a chat: the customer's first message, then
// every reply and note in order (notes marked as such).
func (f *Freshdesk) Conversation(ctx context.Context, ticket string) ([]SlackFullMessage, error) {
	var t freshdeskTicket
	if err := f.call(ctx, http.MethodGet, "/tickets/"+url.PathEscape(ticket)+"?include=requester", nil, &t); err != nil {
		return nil, err
	}
	who := "Customer"
	if t.Requester != nil {
		who = orStr(t.Requester.Name, orStr(t.Requester.Email, who))
	}
	out := []SlackFullMessage{{TS: "ticket", Who: who, Text: freshdeskText(t.Description, t.DescriptionText), Time: t.CreatedAt}}
	var all []freshdeskConversation
	for page := 1; page <= 5; page++ {
		var batch []freshdeskConversation
		if err := f.call(ctx, http.MethodGet, fmt.Sprintf("/tickets/%s/conversations?per_page=100&page=%d", url.PathEscape(ticket), page), nil, &batch); err != nil {
			return out, err
		}
		all = append(all, batch...)
		if len(batch) < 100 {
			break
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].CreatedAt < all[j].CreatedAt })
	for _, c := range all {
		name := c.FromEmail
		if c.Incoming {
			name = orStr(name, who)
		} else {
			name = orStr(name, "Agent")
		}
		text := freshdeskText(c.Body, c.BodyText)
		if c.Private {
			text = "(private note) " + text
		}
		out = append(out, SlackFullMessage{
			TS:  strconv.FormatInt(c.ID, 10),
			Who: name,
			// On the hosted Manager the key's owner is not the reader.
			Mine: !f.Shared && f.Me != 0 && c.UserID == f.Me,
			Text: text,
			Time: c.CreatedAt,
		})
	}
	return out, nil
}

var (
	// Quoted history: Freshdesk's own wrapper, Gmail's, Outlook's, or any
	// blockquote. Everything from the first one on is the thread repeated.
	fdQuoteStart = regexp.MustCompile(`(?is)<(div|blockquote)[^>]*class="[^"]*(freshdesk_quote|gmail_quote|gmail_extra|yahoo_quoted|moz-cite-prefix)[^"]*"|<blockquote|<div[^>]*id="(divRplyFwdMsg|appendonsend)"`)
	// The same in plain text: "On Mon, Oct 12, 2026, 5:02 PM Someone <a@b> wrote:",
	// "On Sun, 11 Oct at 10:46 AM, X wrote:", Outlook's "From: ... Sent: ...".
	fdWroteLine   = regexp.MustCompile(`(?m)^\s*(On\s.{6,200}?\bwrote:|-{2,}\s*Original Message\s*-{2,}|From:\s.+\n\s*(Sent|Date):\s)`)
	fdWroteInline = regexp.MustCompile(`\s+On\s?(Mon|Tue|Wed|Thu|Fri|Sat|Sun)[a-z]*,?\s.{4,160}?\bwrote:`)
)

// freshdeskText is a message as it reads: the HTML's paragraphs and line
// breaks kept, the quoted earlier thread cut (the reader shows those
// messages on their own), tidy whitespace. Plain text is the fallback.
func freshdeskText(htmlBody, plain string) string {
	s := ""
	if strings.TrimSpace(htmlBody) != "" {
		h := htmlBody
		if loc := fdQuoteStart.FindStringIndex(h); loc != nil && loc[0] > 0 {
			h = h[:loc[0]]
		}
		s = tidyText(htmlToText(h))
	}
	if s == "" {
		s = strings.TrimSpace(plain)
	}
	// What the HTML did not mark: a quote written into the text itself.
	if loc := fdWroteLine.FindStringIndex(s); loc != nil && loc[0] > 0 {
		s = s[:loc[0]]
	} else if loc := fdWroteInline.FindStringIndex(s); loc != nil && loc[0] > 0 {
		s = s[:loc[0]]
	}
	return strings.TrimSpace(s)
}

// textToHTML: a plain reply as the HTML Freshdesk's body expects.
func textToHTML(s string) string {
	paras := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n\n")
	for i, p := range paras {
		paras[i] = "<p>" + strings.ReplaceAll(html.EscapeString(p), "\n", "<br>") + "</p>"
	}
	return strings.Join(paras, "")
}

// Reply posts a public reply (the customer gets it by email), or a private
// note only agents see.
func (f *Freshdesk) Reply(ctx context.Context, ticket, text string, note bool) error {
	if note {
		return f.call(ctx, http.MethodPost, "/tickets/"+url.PathEscape(ticket)+"/notes", map[string]any{"body": textToHTML(text), "private": true}, nil)
	}
	return f.call(ctx, http.MethodPost, "/tickets/"+url.PathEscape(ticket)+"/reply", map[string]any{"body": textToHTML(text)}, nil)
}

// SetStatus resolves (done) or reopens a ticket.
func (f *Freshdesk) SetStatus(ctx context.Context, ticket string, status int) error {
	return f.call(ctx, http.MethodPut, "/tickets/"+url.PathEscape(ticket), map[string]any{"status": status}, nil)
}

// --- Service wiring ---

func (s *Service) freshdeskFor(ctx context.Context, conn string) *Freshdesk {
	var cfg map[string]string
	conns, _ := s.Store.InboxIntegrations(ctx)
	for _, c := range conns {
		if c.Source == conn {
			cfg = c.Config
		}
	}
	me, _ := strconv.ParseInt(cfg["agentId"], 10, 64)
	return &Freshdesk{HTTP: s.HTTP, Domain: cfg["domain"], Me: me, Shared: s.Shared, Key: func() (string, error) {
		t, err := LoadTokens(s.Secrets, conn)
		return t.AccessToken, err
	}}
}

// ConnectFreshdesk checks a helpdesk address and API key, keeps the key, and
// records the connection. Returns the agent's email (the account shown).
func (s *Service) ConnectFreshdesk(ctx context.Context, conn, domain, key string) (string, error) {
	d, err := FreshdeskDomain(domain)
	if err != nil {
		return "", err
	}
	key = strings.TrimSpace(key)
	if key == "" || len(key) > 200 || strings.ContainsAny(key, " \n\t:") {
		return "", errors.New("paste the API key from your Freshdesk profile settings")
	}
	if !s.Secrets.Durable() {
		return "", errors.New("this server cannot keep the key safely yet (no content key): see docs/DEPLOYMENT.md, Shared connectors")
	}
	f := &Freshdesk{HTTP: s.HTTP, Domain: d, Key: func() (string, error) { return key, nil }}
	id, name, email, err := f.WhoAmI(ctx)
	if err != nil {
		return "", err
	}
	if err := SaveTokens(s.Secrets, conn, Tokens{AccessToken: key}); err != nil {
		return "", errors.New("could not keep the key")
	}
	account := orStr(email, name) + " · " + d
	s.onConnected(Connected{Source: "freshdesk", Conn: conn, Account: account, Config: map[string]string{
		"domain": d, "agentId": strconv.FormatInt(id, 10), "email": email, "name": name,
	}})
	return account, nil
}

func freshdeskTicketID(itemID string) (id, conn string, err error) {
	base, suffix := store.SplitItemID(itemID)
	id, ok := strings.CutPrefix(base, "freshdesk-")
	if !ok || id == "" {
		return "", "", errors.New("this item is not a Freshdesk ticket")
	}
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return "", "", errors.New("bad Freshdesk ticket id")
	}
	return id, "freshdesk" + suffix, nil
}

// FreshdeskConversation is the reader's view of a ticket.
func (s *Service) FreshdeskConversation(ctx context.Context, itemID string) ([]SlackFullMessage, error) {
	id, conn, err := freshdeskTicketID(itemID)
	if err != nil {
		return nil, err
	}
	return s.freshdeskFor(ctx, conn).Conversation(ctx, id)
}

// FreshdeskReply answers the customer (or adds a private note), then
// re-syncs so the ticket leaves Waiting (an agent answered last).
func (s *Service) FreshdeskReply(ctx context.Context, itemID, text string, note bool) error {
	id, conn, err := freshdeskTicketID(itemID)
	if err != nil {
		return err
	}
	if err := s.freshdeskFor(ctx, conn).Reply(ctx, id, text, note); err != nil {
		return err
	}
	go s.SyncSource(context.Background(), conn)
	return nil
}

// FreshdeskStatus resolves or reopens the ticket.
func (s *Service) FreshdeskStatus(ctx context.Context, itemID string, done bool) error {
	id, conn, err := freshdeskTicketID(itemID)
	if err != nil {
		return err
	}
	status := fdOpen
	if done {
		status = fdResolved
	}
	return s.freshdeskFor(ctx, conn).SetStatus(ctx, id, status)
}
