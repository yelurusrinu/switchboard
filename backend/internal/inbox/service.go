package inbox

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Sources the Inbox can connect in v1.
var Sources = []string{"gmail", "slack", "outlook", "teams", "github", "freshdesk", "whatsapp"}

// SharedSources are a team's, not a person's: one connection serves everyone
// who can see the Inbox (a helpdesk's tickets). Only these run on the hosted
// Manager, where your own mail and chats never go.
var SharedSources = []string{"freshdesk"}

// IsShared reports whether a source kind is a shared (team) source.
func IsShared(kind string) bool {
	for _, s := range SharedSources {
		if s == kind {
			return true
		}
	}
	return false
}

// Service runs syncs and connects.
type Service struct {
	Store   *store.Store
	Secrets Secrets
	OAuth   *OAuth
	Log     *slog.Logger
	HTTP    *http.Client
	// Interval between background syncs. Default 5 minutes.
	Interval time.Duration
	// NoWatch turns off the live change checks (tests).
	NoWatch bool
	// Test hooks for Watch.
	markerHook func(context.Context, store.InboxIntegration) (marker, time.Duration)
	syncHook   func(source string)
	watchTick  time.Duration
	// AfterSync, when set, runs after each successful sync (background triage).
	AfterSync func(source string)
	// Shared: the hosted Manager, many people. Only SharedSources can be
	// connected, and their keys are kept sealed in the database.
	Shared bool
	// AdminOnly: the hosted Manager's Gmail inbox (SWITCHBOARD_SERVER_INBOX), one shared
	// mailbox that only a super_admin may use; offers ServerSources only.
	AdminOnly bool

	mu      sync.Mutex
	waState WAState
	syncing map[string]bool
	emoji   map[string]string
	emojiAt time.Time
}

// Kinds are the source kinds this Manager offers: all of them on your Mac,
// the shared ones on the hosted Manager.
func (s *Service) Kinds() []string {
	if s.Shared {
		return SharedSources
	}
	if s.AdminOnly {
		return ServerSources
	}
	return Sources
}

// Offers reports whether a source kind can be connected here.
func (s *Service) Offers(kind string) bool {
	for _, k := range s.Kinds() {
		if k == kind {
			return true
		}
	}
	return false
}

// NewSharedService is the hosted Manager's Inbox: shared sources only, keys
// sealed in the database (secrets are only durable when a content key is set).
func NewSharedService(st *store.Store, log *slog.Logger) *Service {
	sec := &DBSecrets{Store: st}
	s := &Service{Store: st, Secrets: sec, Log: log, syncing: map[string]bool{}, Shared: true}
	s.OAuth = &OAuth{Secrets: sec, Done: s.onConnected}
	return s
}

// ServerSources are what the admin-only hosted inbox can connect.
var ServerSources = Sources

// NewServerService is the hosted Manager's admin-only inbox: keys sealed in the database.
func NewServerService(st *store.Store, log *slog.Logger) *Service {
	sec := &DBSecrets{Store: st}
	s := &Service{Store: st, Secrets: sec, Log: log, syncing: map[string]bool{}, AdminOnly: true}
	s.OAuth = &OAuth{Secrets: sec, Done: s.onConnected}
	return s
}

// NewService wires a service with the keychain and equal-focus's redirect base.
func NewService(st *store.Store, log *slog.Logger) *Service {
	sec := NewSecrets()
	s := &Service{Store: st, Secrets: sec, Log: log, syncing: map[string]bool{}}
	s.OAuth = &OAuth{Secrets: sec, Done: s.onConnected}
	return s
}

func (s *Service) onConnected(c Connected) {
	ctx := context.Background()
	// One Microsoft sign-in feeds two sources: record both, sync both.
	conn := c.Conn
	if conn == "" {
		conn = c.Source
	}
	if c.Source == "microsoft" {
		// The same Microsoft account again (picked in "Add account"): refresh
		// the connection it already has instead of adding a duplicate.
		if existing := s.connFor(ctx, "outlook", c.Account); existing != "" {
			if have := "microsoft" + store.ConnSuffix(existing); have != conn {
				if t, err := LoadTokens(s.Secrets, conn); err == nil {
					_ = SaveTokens(s.Secrets, have, t)
				}
				_ = s.Secrets.Delete(tokenKey(conn))
				conn = have
			}
		}
		for _, src := range MicrosoftSources {
			id := src + store.ConnSuffix(conn)
			if err := s.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: id, Account: c.Account, Config: c.Config}); err != nil {
				s.Log.Warn("inbox: could not record connection", "source", id, "error", err)
			}
			go s.SyncSource(context.Background(), id)
		}
		return
	}
	// The same account connected again (reconnect) updates its row; a new
	// account gets its own. If this account is already another connection,
	// that one is reused and the extra tokens are dropped.
	if existing := s.connFor(ctx, c.Source, c.Account); existing != "" && existing != conn {
		if t, err := LoadTokens(s.Secrets, conn); err == nil {
			_ = SaveTokens(s.Secrets, existing, t)
		}
		_ = s.Secrets.Delete(tokenKey(conn))
		conn = existing
	}
	if err := s.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: conn, Account: c.Account, Config: c.Config}); err != nil {
		s.Log.Warn("inbox: could not record connection", "source", conn, "error", err)
		return
	}
	go s.SyncSource(context.Background(), conn)
}

// Start runs the background sync loop until ctx ends.
func (s *Service) Start(ctx context.Context) {
	interval := s.Interval
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	// Seconds, not minutes: cheap change checks between full syncs (watch.go).
	if !s.NoWatch {
		go s.Watch(ctx)
	}
	go func() {
		s.SyncAll(ctx)
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.SyncAll(ctx)
			}
		}
	}()
}

// SyncAll syncs every connected source and wakes snoozed items.
func (s *Service) SyncAll(ctx context.Context) {
	if _, err := s.Store.WakeSnoozedInboxItems(ctx, time.Now()); err != nil {
		s.Log.Warn("inbox: wake snoozed", "error", err)
	}
	if _, err := s.Store.WakeUnansweredInboxItems(ctx, time.Now()); err != nil {
		s.Log.Warn("inbox: wake unanswered", "error", err)
	}
	conns, err := s.Store.InboxIntegrations(ctx)
	if err != nil {
		return
	}
	// Retention (Preferences → Privacy): done items older than the kept
	// days leave this Mac. Default 90 days.
	for _, c := range conns {
		keep := c.Settings.KeepDays
		if keep <= 0 {
			keep = 90
		}
		if n, err := s.Store.PurgeInboxItems(ctx, c.Source, time.Now().AddDate(0, 0, -keep)); err == nil && n > 0 {
			s.Log.Info("inbox: removed old items", "source", c.Source, "count", n, "keepDays", keep)
		}
	}
	var wg sync.WaitGroup
	for _, c := range conns {
		wg.Add(1)
		go func(source string) { defer wg.Done(); s.SyncSource(ctx, source) }(c.Source)
	}
	wg.Wait()
}

// fetcher builds the connector for a connection ("gmail", "gmail~2").
func (s *Service) fetcher(ctx context.Context, id string) (func(context.Context) ([]store.InboxItem, bool, error), error) {
	conns, _ := s.Store.InboxIntegrations(ctx)
	var conn store.InboxIntegration
	for _, c := range conns {
		if c.Source == id {
			conn = c
		}
	}
	st := conn.Settings
	muted := mutedFilter(st.Muted)
	suffix := store.ConnSuffix(id)
	wrap := func(f func(context.Context) ([]store.InboxItem, bool, error)) func(context.Context) ([]store.InboxItem, bool, error) {
		return func(ctx context.Context) ([]store.InboxItem, bool, error) {
			items, complete, err := f(ctx)
			// A second account's items carry its suffix, so the same thread
			// seen by two accounts stays two items, each answerable as its own.
			if suffix != "" {
				for i := range items {
					items[i].ID += suffix
				}
			}
			return muted(items), complete, err
		}
	}
	source := store.ConnKind(id)
	switch source {
	case "gmail":
		g := s.gmailFor(id)
		g.Labels, g.LabelNames, g.WindowDays = st.Labels, st.Names, st.WindowDays
		g.Exclude = gmailExcludes(st.Muted)
		return wrap(g.Fetch), nil
	case "outlook", "teams":
		ms := s.microsoftFor("microsoft"+suffix, conn.Config["email"])
		ms.WindowDays = st.WindowDays
		if source == "outlook" {
			return wrap(ms.FetchOutlook), nil
		}
		return wrap(ms.FetchTeams), nil
	case "slack":
		sl := s.slackFor(id, conn.Config["slackUserId"])
		sl.WindowDays, sl.NoDMs, sl.NoMentions, sl.Channels, sl.ChannelNames = st.WindowDays, st.NoDMs, st.NoMentions, st.Channels, st.Names
		sl.NoGroupMentions = st.NoGroupMentions
		return wrap(sl.Fetch), nil
	case "github":
		g := s.githubFor(ctx, id)
		g.WindowDays = st.WindowDays
		return wrap(g.Fetch), nil
	case "freshdesk":
		f := s.freshdeskFor(ctx, id)
		f.WindowDays = st.WindowDays
		f.Shared = s.Shared
		return wrap(f.Fetch), nil
	case "whatsapp":
		return wrap(s.whatsappFetch), nil
	}
	return nil, os.ErrNotExist
}

func (s *Service) gmail() *Gmail { return s.gmailFor("gmail") }

// gmailFor is the Gmail client for one connection's tokens.
func (s *Service) gmailFor(conn string) *Gmail {
	return &Gmail{HTTP: s.HTTP, Base: gmailAPIBase(), Conn: conn, Token: func(ctx context.Context) (string, error) { return GoogleAccessToken(ctx, s.Secrets, s.HTTP, conn) }}
}

// gmailAPIOverride points Gmail calls at a test server. A background sync can
// still be reading it when a test resets it, so it sits behind a lock.
var (
	gmailAPIOverrideMu sync.RWMutex
	gmailAPIOverride   string
)

func gmailAPIBase() string {
	gmailAPIOverrideMu.RLock()
	defer gmailAPIOverrideMu.RUnlock()
	return gmailAPIOverride
}

func setGmailAPIOverride(base string) {
	gmailAPIOverrideMu.Lock()
	defer gmailAPIOverrideMu.Unlock()
	gmailAPIOverride = base
}

// graphAPIOverride points Microsoft Graph calls at a test server.
var graphAPIOverride string

// SetGraphBaseForTest points the Outlook and Teams calls at a test server ("" puts them back).
func SetGraphBaseForTest(base string) { graphAPIOverride = base }

func (s *Service) microsoftFor(tokens, me string) *Microsoft {
	return &Microsoft{HTTP: s.HTTP, Me: me, Base: graphAPIOverride,
		Token: func(ctx context.Context) (string, error) { return MicrosoftAccessToken(ctx, s.Secrets, s.HTTP, tokens) },
		Refresh: func(ctx context.Context) error {
			t, err := LoadTokens(s.Secrets, tokens)
			if err != nil {
				return err
			}
			t.ExpiresAt = ""
			if err := SaveTokens(s.Secrets, tokens, t); err != nil {
				return err
			}
			_, err = MicrosoftAccessToken(ctx, s.Secrets, s.HTTP, tokens)
			return err
		},
	}
}

func (s *Service) slack(userID string) *Slack { return s.slackFor("slack", userID) }

func (s *Service) slackFor(conn, userID string) *Slack {
	return &Slack{HTTP: s.HTTP, UserID: userID, Token: func() (Tokens, error) { return LoadTokens(s.Secrets, conn) }}
}

// connFor is the connection already holding this account, if any.
func (s *Service) connFor(ctx context.Context, kind, account string) string {
	if account == "" {
		return ""
	}
	conns, _ := s.Store.InboxIntegrations(ctx)
	for _, c := range conns {
		if store.ConnKind(c.Source) == kind && strings.EqualFold(c.Account, account) {
			return c.Source
		}
	}
	return ""
}

// NextConn is the id for another account of this kind: "gmail" if there is
// none yet, else "gmail~2", "gmail~3"...
func (s *Service) NextConn(ctx context.Context, kind string) string {
	conns, _ := s.Store.InboxIntegrations(ctx)
	used := map[string]bool{}
	for _, c := range conns {
		used[c.Source] = true
	}
	probe := kind
	if kind == "microsoft" {
		probe = "outlook"
	}
	if !used[probe] {
		return kind
	}
	for n := 2; ; n++ {
		if !used[fmt.Sprintf("%s~%d", probe, n)] {
			return fmt.Sprintf("%s~%d", kind, n)
		}
	}
}

// ItemConn is the connection an item belongs to, from its id.
func ItemConn(itemID, kind string) string {
	_, suffix := store.SplitItemID(itemID)
	return kind + suffix
}

// accountOf is a connection's address ("me" for replies).
func (s *Service) accountOf(ctx context.Context, conn string) string {
	conns, _ := s.Store.InboxIntegrations(ctx)
	for _, c := range conns {
		if c.Source == conn {
			if c.Account != "" {
				return c.Account
			}
			return c.Config["email"]
		}
	}
	return ""
}

// GmailLabels lists a connected account's labels, for choosing what to sync.
func (s *Service) GmailLabels(ctx context.Context, conn ...string) ([]GmailLabel, error) {
	c := "gmail"
	if len(conn) > 0 && conn[0] != "" {
		c = conn[0]
	}
	return s.gmailFor(c).ListLabels(ctx)
}

// SlackEmoji is the first Slack workspace's custom emoji (cached an hour).
func (s *Service) SlackEmoji(ctx context.Context) map[string]string {
	s.mu.Lock()
	if s.emoji != nil && time.Since(s.emojiAt) < time.Hour {
		e := s.emoji
		s.mu.Unlock()
		return e
	}
	s.mu.Unlock()
	e, err := s.slack("").CustomEmoji(ctx)
	if err != nil {
		e = map[string]string{}
	}
	s.mu.Lock()
	s.emoji, s.emojiAt = e, time.Now()
	s.mu.Unlock()
	return e
}

// SlackPeople lists people you can @mention.
func (s *Service) SlackPeople(ctx context.Context) ([]SlackPerson, error) {
	return s.slack("").ListPeople(ctx)
}

// SlackChannels lists the channels you are in, for choosing what to watch.
func (s *Service) SlackChannels(ctx context.Context, conn ...string) ([]SlackChannel, error) {
	c := "slack"
	if len(conn) > 0 && conn[0] != "" {
		c = conn[0]
	}
	return s.slackFor(c, "").ListChannels(ctx)
}

// mutedFilter drops items any leave-out rule matches: Gmail-style filters
// (from:support@equal.in, subject:"weekly", in:#random), or the older plain
// form (a name, address or channel, meaning who sent it).
func mutedFilter(muted []string) func([]store.InboxItem) []store.InboxItem {
	rules := LeaveOutRules(muted)
	return func(items []store.InboxItem) []store.InboxItem {
		if len(rules) == 0 {
			return items
		}
		now := time.Now()
		out := items[:0]
		for _, it := range items {
			if !LeftOut(rules, it, now) {
				out = append(out, it)
			}
		}
		return out
	}
}

/**
 * SyncSource pulls one source now. One sync per source at a time: a
 * second request while one runs returns straight away rather than
 * doubling the API calls (Slack rate-limits search hard).
 */
func (s *Service) SyncSource(ctx context.Context, source string) {
	s.mu.Lock()
	if s.syncing == nil {
		s.syncing = map[string]bool{}
	}
	if s.syncing[source] {
		s.mu.Unlock()
		return
	}
	s.syncing[source] = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.syncing, source); s.mu.Unlock() }()

	if s.isDemo(ctx, source) {
		return
	}
	fetch, err := s.fetcher(ctx, source)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	started := time.Now()
	items, complete, err := fetch(ctx)
	if err == nil {
		var added, reopened int
		added, reopened, err = s.Store.UpsertInboxItems(ctx, source, items, complete)
		if err == nil {
			_ = s.Store.RecordInboxCompleteness(ctx, source, complete)
		}
		s.Log.Info("inbox sync", "source", source, "items", len(items), "added", added, "reopened", reopened, "complete", complete, "took", time.Since(started).Round(time.Millisecond))
		if err == nil && s.AfterSync != nil {
			s.AfterSync(source)
		}
	} else {
		s.Log.Warn("inbox sync failed", "source", source, "error", err)
	}
	_ = s.Store.RecordInboxSync(ctx, source, len(items), err)
}

// Syncing reports which sources are syncing now.
func (s *Service) Syncing() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]bool{}
	for k, v := range s.syncing {
		out[k] = v
	}
	return out
}

// Disconnect forgets a source's tokens and items.
func (s *Service) Disconnect(ctx context.Context, source string) error {
	// Outlook and Teams share one sign-in: disconnecting either ends both.
	if isMicrosoft(store.ConnKind(source)) {
		suffix := store.ConnSuffix(source)
		_ = s.Secrets.Delete(tokenKey("microsoft" + suffix))
		if suffix != "" {
			// Its copy of an app registration. The organisation's own entry
			// (org:microsoft:<domain>) stays, so reconnecting asks nothing.
			if c, err := LoadCredentials(s.Secrets, "microsoft"+suffix); err == nil {
				s.rememberOrg(ctx, source, c)
			}
			_ = s.Secrets.Delete(credKey("microsoft" + suffix))
		}
		for _, src := range MicrosoftSources {
			if err := s.Store.DeleteInboxIntegration(ctx, src+suffix); err != nil {
				return err
			}
		}
		return nil
	}
	if store.ConnKind(source) == "whatsapp" {
		// What was seen of the chats goes with the connection (the sign-in itself is the window's, and is ended there).
		if err := s.Store.WAClear(ctx); err != nil {
			return err
		}
	}
	_ = s.Secrets.Delete(tokenKey(source))
	return s.Store.DeleteInboxIntegration(ctx, source)
}

// HasCredentials reports whether a source's OAuth app is configured.
func (s *Service) HasCredentials(source string) bool {
	// GitHub and Freshdesk need no app: a token or API key is enough.
	if k := store.ConnKind(source); k == "github" || k == "freshdesk" || k == "whatsapp" {
		return true
	}
	_, err := LoadCredentials(s.Secrets, providerFor(store.ConnKind(source)))
	return err == nil
}

/**
 * ImportFocusCredentials copies the Google and Slack OAuth app credentials
 * from an equal-focus checkout's apps/api/.env into the keychain, so the
 * Inbox uses the same apps (and their registered redirect) without anyone
 * pasting secrets. Returns which providers were imported. Values are never
 * logged or returned.
 */
func (s *Service) ImportFocusCredentials(focusDir string) ([]string, error) {
	f, err := os.Open(filepath.Join(focusDir, "apps", "api", ".env"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	env := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		env[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	var done []string
	for provider, prefix := range map[string]string{"google": "GOOGLE", "slack": "SLACK", "microsoft": "MICROSOFT"} {
		id, secret := env[prefix+"_CLIENT_ID"], env[prefix+"_CLIENT_SECRET"]
		if id == "" || secret == "" {
			continue
		}
		if err := SaveCredentials(s.Secrets, provider, Credentials{ClientID: id, ClientSecret: secret, Tenant: env[prefix+"_TENANT_ID"]}); err != nil {
			return done, err
		}
		done = append(done, provider)
	}
	return done, nil
}

// DefaultFocusDir guesses where equal-focus is checked out: beside this repo.
func DefaultFocusDir() string {
	if wd, err := os.Getwd(); err == nil {
		for dir := wd; dir != "/" && dir != "."; dir = filepath.Dir(dir) {
			candidate := filepath.Join(filepath.Dir(dir), "equal-focus")
			if st, err := os.Stat(filepath.Join(candidate, "apps", "api")); err == nil && st.IsDir() {
				return candidate
			}
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Data", "Projects", "equal-focus")
}

// SlackReply posts as you in the item's DM or thread, then re-syncs that
// Slack account so the item leaves the Inbox (you replied last).
func (s *Service) SlackReply(ctx context.Context, itemID, text string, files ...SlackUpload) error {
	base, _ := store.SplitItemID(itemID)
	t, ok := ParseSlackItemID(base)
	if !ok {
		return errors.New("this item is not a Slack conversation")
	}
	conn := ItemConn(itemID, "slack")
	if err := s.slackFor(conn, s.slackUserID(ctx, conn)).ReplyWithFiles(ctx, t, text, files); err != nil {
		return err
	}
	go s.SyncSource(context.Background(), conn)
	return nil
}

// SlackMessage sends text to a person as you in a Slack DM (new or existing),
// on the first Slack account unless `conn` says which.
func (s *Service) SlackMessage(ctx context.Context, who, text string, conn ...string) (SlackPerson, error) {
	return s.SlackMessageFiles(ctx, who, text, nil, conn...)
}

// SlackMessageFiles is SlackMessage with files. "me" is you.
func (s *Service) SlackMessageFiles(ctx context.Context, who, text string, files []SlackUpload, conn ...string) (SlackPerson, error) {
	c := "slack"
	if len(conn) > 0 && strings.HasPrefix(conn[0], "slack") {
		c = conn[0]
	}
	self := s.slackUserID(ctx, c)
	p, err := s.slackFor(c, self).SendDMFiles(ctx, who, text, files, self)
	if err == nil {
		go s.SyncSource(context.Background(), c)
	}
	return p, err
}

// SlackReact adds a reaction as you; a reaction counts as a response, so a re-sync clears the item.
func (s *Service) SlackReact(ctx context.Context, itemID, emoji string) error {
	base, _ := store.SplitItemID(itemID)
	t, ok := ParseSlackItemID(base)
	if !ok {
		return errors.New("this item is not a Slack conversation")
	}
	conn := ItemConn(itemID, "slack")
	if err := s.slackFor(conn, s.slackUserID(ctx, conn)).React(ctx, t, emoji); err != nil {
		return err
	}
	go s.SyncSource(context.Background(), conn)
	return nil
}

func (s *Service) slackUserID(ctx context.Context, conn string) string {
	conns, _ := s.Store.InboxIntegrations(ctx)
	for _, c := range conns {
		if c.Source == conn {
			return c.Config["slackUserId"]
		}
	}
	return ""
}

// gmailTarget is an item's Gmail thread and the connection it belongs to.
func (s *Service) gmailTarget(ctx context.Context, itemID string) (threadID, conn, me string, err error) {
	base, _ := store.SplitItemID(itemID)
	threadID, ok := strings.CutPrefix(base, "gmail-thread-")
	if !ok || threadID == "" || strings.ContainsAny(threadID, "/?#") {
		return "", "", "", errors.New("this item is not a Gmail thread")
	}
	conn = ItemConn(itemID, "gmail")
	me = s.accountOf(ctx, conn)
	return threadID, conn, me, nil
}

// GmailForward sends a Gmail item's thread on to others, with a note.
func (s *Service) GmailForward(ctx context.Context, itemID string, to []string, note MailBody) error {
	threadID, conn, me, err := s.gmailTarget(ctx, itemID)
	if err != nil {
		return errors.New("only email can be forwarded")
	}
	var clean []string
	for _, a := range to {
		if addr, err := mail.ParseAddress(strings.TrimSpace(a)); err == nil {
			clean = append(clean, addr.String())
		}
	}
	if len(clean) == 0 {
		return errors.New("say who to forward it to (an email address)")
	}
	if me == "" {
		return errors.New("Gmail account unknown: reconnect Gmail")
	}
	return s.gmailFor(conn).Forward(ctx, threadID, me, clean, note)
}

// gmailAccount is the first Gmail account's address.
func (s *Service) gmailAccount(ctx context.Context) string { return s.accountOf(ctx, "gmail") }

// GmailReplyPlan is who a reply would go to by default, for the composer.
func (s *Service) GmailReplyPlan(ctx context.Context, itemID string) (GmailReplyPlan, error) {
	threadID, conn, me, err := s.gmailTarget(ctx, itemID)
	if err != nil {
		return GmailReplyPlan{}, err
	}
	if me == "" {
		return GmailReplyPlan{}, errors.New("Gmail account unknown: reconnect Gmail")
	}
	return s.gmailFor(conn).PlanReply(ctx, threadID, me)
}

// GmailReply answers a Gmail item's thread as the account it came to, then
// refreshes that account so the item moves to Done (you wrote last).
func (s *Service) GmailReply(ctx context.Context, itemID string, body MailBody, override ...ReplyRecipients) (GmailReplyPlan, error) {
	threadID, conn, me, err := s.gmailTarget(ctx, itemID)
	if err != nil {
		return GmailReplyPlan{}, err
	}
	if me == "" {
		return GmailReplyPlan{}, errors.New("Gmail account unknown: reconnect Gmail")
	}
	plan, err := s.gmailFor(conn).Reply(ctx, threadID, me, body, override...)
	if err != nil {
		return plan, err
	}
	go s.SyncSource(context.Background(), conn)
	return plan, nil
}

// OutlookConversation reads an Outlook item's conversation in full.
func (s *Service) OutlookConversation(ctx context.Context, itemID string) ([]GmailFullMessage, error) {
	base, suffix := store.SplitItemID(itemID)
	convID, ok := strings.CutPrefix(base, "outlook-conv-")
	if !ok || convID == "" {
		return nil, errors.New("this item is not an Outlook conversation")
	}
	return s.microsoftFor("microsoft"+suffix, s.accountOf(ctx, "outlook"+suffix)).OutlookConversation(ctx, convID)
}

// OutlookAttachment downloads one file from an Outlook message. Message ids belong to one mailbox, so the
// account the item came from is asked (conn, like "outlook" or "outlook~2"); with none, each is tried in turn.
func (s *Service) OutlookAttachment(ctx context.Context, messageID, attachmentID string, conn ...string) ([]byte, error) {
	if messageID == "" || attachmentID == "" || strings.ContainsAny(messageID+attachmentID, "/?#") {
		return nil, errors.New("bad attachment reference")
	}
	try := func(c string) ([]byte, error) {
		suffix := store.ConnSuffix(c)
		return s.microsoftFor("microsoft"+suffix, s.accountOf(ctx, "outlook"+suffix)).OutlookAttachment(ctx, messageID, attachmentID)
	}
	if len(conn) > 0 && strings.HasPrefix(conn[0], "outlook") {
		return try(conn[0])
	}
	var lastErr error
	for _, c := range s.connsOf(ctx, "outlook") {
		data, err := try(c)
		if err == nil {
			return data, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("no Outlook account connected")
	}
	return nil, lastErr
}

// GmailThread reads a thread in full for the reader.
func (s *Service) GmailThread(ctx context.Context, itemID string) ([]GmailFullMessage, error) {
	threadID, conn, _, err := s.gmailTarget(ctx, itemID)
	if err != nil {
		return nil, err
	}
	// Opened again within 10 minutes and nothing new in it (the stored
	// latest message is the same): the copy read then, not another call.
	latest := ""
	if it, err := s.Store.InboxItem(ctx, itemID); err == nil {
		latest = it.ExternalID
	}
	key := conn + "|" + threadID
	// Only when the stored latest message is known: otherwise there is no
	// way to tell a new reply arrived.
	// A draft is not "the latest message", so adding, discarding or restoring one never changes it. The
	// list's own draft flag (from the sync) does follow Gmail, so when the copy and the flag disagree the
	// copy is out of date and is read again.
	hasDraftNow := false
	if it, err := s.Store.InboxItem(ctx, itemID); err == nil {
		hasDraftNow = it.HasDraft
	}
	if v, ok := gmailFull.Load(key); ok && latest != "" {
		c := v.(gmailFullCached)
		if keptThreadUsable(c, latest, hasDraftNow, time.Now()) {
			return c.msgs, nil
		}
	}
	msgs, err := s.gmailFor(conn).Thread(ctx, threadID)
	if err == nil && latest != "" {
		gmailFull.Store(key, gmailFullCached{msgs: msgs, latest: latest, at: time.Now()})
	}
	return msgs, err
}

// keptThreadUsable says whether the copy of a thread read earlier may be shown again.
//
// Never for a thread that has a draft, on either side. Gmail gives a draft a new message id every time it changes (an agent
// rewriting it, a save from anywhere), and that is not "a new latest message", so the old copy matched on everything the check
// looked at and was shown for up to 10 minutes: the old text, and an id Gmail no longer has (Edit, Send and Discard failed
// on it). A thread with a draft is the one that changes under you, so it is read again each time it is opened.
func keptThreadUsable(c gmailFullCached, latest string, hasDraftNow bool, now time.Time) bool {
	if latest == "" || c.latest != latest || now.Sub(c.at) >= 10*time.Minute {
		return false
	}
	if hasDraftNow || hasDraftIn(c.msgs) {
		return false
	}
	return true
}

// hasDraftIn: one of the messages is an unsent draft.
func hasDraftIn(msgs []GmailFullMessage) bool {
	for _, m := range msgs {
		if m.Draft {
			return true
		}
	}
	return false
}

// forgetThread drops the kept copy of a thread, after something here changed it (a draft saved, discarded
// or sent, a reply or forward).
func forgetThread(conn, threadID string) { gmailFull.Delete(conn + "|" + threadID) }

type gmailFullCached struct {
	msgs   []GmailFullMessage
	latest string
	at     time.Time
}

var gmailFull sync.Map

// SlackConversation reads an item's DM or thread live, with files.
func (s *Service) SlackConversation(ctx context.Context, itemID string) ([]SlackFullMessage, error) {
	base, _ := store.SplitItemID(itemID)
	t, ok := ParseSlackItemID(base)
	if !ok {
		return nil, errors.New("this item is not a Slack conversation")
	}
	conn := ItemConn(itemID, "slack")
	return s.slackFor(conn, s.slackUserID(ctx, conn)).Conversation(ctx, t)
}

// SlackFile streams a private Slack file, with the given connection's token
// (the first Slack account when none is said).
func (s *Service) SlackFile(ctx context.Context, fileURL string, conn ...string) (*http.Response, error) {
	if len(conn) > 0 && strings.HasPrefix(conn[0], "slack") {
		return s.slackFor(conn[0], "").FetchFile(ctx, fileURL)
	}
	var lastErr error
	for _, c := range s.connsOf(ctx, "slack") {
		res, err := s.slackFor(c, "").FetchFile(ctx, fileURL)
		if err == nil && res.StatusCode == http.StatusOK {
			return res, nil
		}
		if res != nil {
			res.Body.Close()
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("no Slack account could read that file")
	}
	return nil, lastErr
}

// GmailAttachment downloads an attachment of a message (from the given
// connection; the first Gmail account when none is said).
func (s *Service) GmailAttachment(ctx context.Context, messageID, attachmentID string, conn ...string) ([]byte, error) {
	if messageID == "" || attachmentID == "" || strings.ContainsAny(messageID+attachmentID, "/?#") {
		return nil, errors.New("bad attachment reference")
	}
	if len(conn) > 0 && strings.HasPrefix(conn[0], "gmail") {
		return s.gmailFor(conn[0]).Attachment(ctx, messageID, attachmentID)
	}
	// Message ids belong to one mailbox: try each Gmail account in turn
	// (the first almost always has it).
	var lastErr error
	for _, c := range s.connsOf(ctx, "gmail") {
		data, err := s.gmailFor(c).Attachment(ctx, messageID, attachmentID)
		if err == nil {
			return data, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("no Gmail account connected")
	}
	return nil, lastErr
}

// connsOf lists the connection ids of a kind, first account first.
func (s *Service) connsOf(ctx context.Context, kind string) []string {
	conns, _ := s.Store.InboxIntegrations(ctx)
	var out []string
	for _, c := range conns {
		if store.ConnKind(c.Source) == kind {
			out = append(out, c.Source)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return len(out[i]) < len(out[j]) || (len(out[i]) == len(out[j]) && out[i] < out[j])
	})
	return out
}

// GmailDraft reads the thread's draft (messageID is the draft's message) to edit.
func (s *Service) GmailDraft(ctx context.Context, itemID, messageID string) (GmailDraft, error) {
	if ms, ok := s.outlookDraftTarget(ctx, itemID, messageID); ok {
		return ms.OutlookDraft(ctx, messageID)
	}
	threadID, conn, _, err := s.gmailTarget(ctx, itemID)
	if err != nil || messageID == "" || strings.ContainsAny(messageID, "/?#") {
		return GmailDraft{}, errors.New("this item is not a Gmail thread")
	}
	return s.gmailFor(conn).Draft(ctx, threadID, messageID)
}

// GmailDraftOnThread reads the thread's only draft, whichever message it is now (Gmail gives a draft a new
// message id each time it changes). ErrDraftGone when there is none, or more than one. For looking, never sending.
func (s *Service) GmailDraftOnThread(ctx context.Context, itemID string) (GmailDraft, error) {
	threadID, conn, _, err := s.gmailTarget(ctx, itemID)
	if err != nil {
		return GmailDraft{}, err
	}
	return s.gmailFor(conn).Draft(ctx, threadID, "")
}

// GmailThreadFresh reads a thread from Gmail now, ignoring the kept copy, and keeps what it read. For asking
// "is there a draft on it right now" (a routine's agent has just saved one; the list's flag has not caught up).
func (s *Service) GmailThreadFresh(ctx context.Context, itemID string) ([]GmailFullMessage, error) {
	threadID, conn, _, err := s.gmailTarget(ctx, itemID)
	if err != nil {
		return nil, err
	}
	forgetThread(conn, threadID)
	return s.GmailThread(ctx, itemID)
}

// SaveGmailDraft saves the edited draft back to Gmail, or sends it.
func (s *Service) SaveGmailDraft(ctx context.Context, itemID, messageID string, body MailBody, rcpt ReplyRecipients, send bool) (string, error) {
	if ms, ok := s.outlookDraftTarget(ctx, itemID, messageID); ok {
		if err := ms.OutlookSaveDraft(ctx, messageID, body, rcpt, send); err != nil {
			return "", err
		}
		_, suffix := store.SplitItemID(itemID)
		go s.SyncSource(context.Background(), "outlook"+suffix)
		if send {
			return "", nil
		}
		return messageID, nil
	}
	threadID, conn, me, err := s.gmailTarget(ctx, itemID)
	if err != nil || messageID == "" || strings.ContainsAny(messageID, "/?#") {
		return "", errors.New("this item is not a Gmail thread")
	}
	if me == "" {
		return "", errors.New("Gmail account unknown: reconnect Gmail")
	}
	id, err := s.gmailFor(conn).SaveDraft(ctx, threadID, messageID, me, body, rcpt, send)
	if err == nil {
		forgetThread(conn, threadID)
		go s.SyncSource(context.Background(), conn)
	}
	return id, err
}

// OnConnectedForTest runs the after-connect step (tests only).
func (s *Service) OnConnectedForTest(c Connected) { s.onConnected(c) }

// DiscardGmailDraft deletes the thread's draft in Gmail.
func (s *Service) DiscardGmailDraft(ctx context.Context, itemID, messageID string) error {
	if ms, ok := s.outlookDraftTarget(ctx, itemID, messageID); ok {
		if err := ms.OutlookDeleteDraft(ctx, messageID); err != nil {
			return err
		}
		_, suffix := store.SplitItemID(itemID)
		go s.SyncSource(context.Background(), "outlook"+suffix)
		return nil
	}
	threadID, conn, _, err := s.gmailTarget(ctx, itemID)
	if err != nil || messageID == "" || strings.ContainsAny(messageID, "/?#") {
		return errors.New("this item is not a Gmail thread")
	}
	if err := s.gmailFor(conn).DeleteDraft(ctx, threadID, messageID); err != nil {
		return err
	}
	forgetThread(conn, threadID)
	go s.SyncSource(context.Background(), conn)
	return nil
}

// SendGmailDraft sends the thread's draft as it stands in Gmail.
func (s *Service) SendGmailDraft(ctx context.Context, itemID, messageID string, noTrail ...bool) error {
	if ms, ok := s.outlookDraftTarget(ctx, itemID, messageID); ok {
		if err := ms.OutlookSendDraft(ctx, messageID); err != nil {
			return err
		}
		_, suffix := store.SplitItemID(itemID)
		go s.SyncSource(context.Background(), "outlook"+suffix)
		return nil
	}
	threadID, conn, _, err := s.gmailTarget(ctx, itemID)
	if err != nil || messageID == "" || strings.ContainsAny(messageID, "/?#") {
		return errors.New("this item is not a Gmail thread")
	}
	if err := s.gmailFor(conn).SendDraftAsIs(ctx, threadID, messageID, noTrail...); err != nil {
		return err
	}
	forgetThread(conn, threadID)
	go s.SyncSource(context.Background(), conn)
	return nil
}

// outlookDraftTarget: the Microsoft client when the item is an Outlook conversation and messageID is a usable draft id.
func (s *Service) outlookDraftTarget(ctx context.Context, itemID, messageID string) (*Microsoft, bool) {
	if messageID == "" || strings.ContainsAny(messageID, "/?#") {
		return nil, false
	}
	if base, _ := store.SplitItemID(itemID); !strings.HasPrefix(base, "outlook-conv-") {
		return nil, false
	}
	_, ms, err := s.outlookTarget(ctx, itemID)
	if err != nil {
		return nil, false
	}
	return ms, true
}

// outlookTarget is an Outlook item's conversation and the Microsoft client for its account.
func (s *Service) outlookTarget(ctx context.Context, itemID string) (string, *Microsoft, error) {
	base, suffix := store.SplitItemID(itemID)
	convID, ok := strings.CutPrefix(base, "outlook-conv-")
	if !ok || convID == "" {
		return "", nil, errors.New("this item is not an Outlook conversation")
	}
	me := s.accountOf(ctx, "outlook"+suffix)
	if me == "" {
		return "", nil, errors.New("Outlook account unknown: reconnect Microsoft")
	}
	return convID, s.microsoftFor("microsoft"+suffix, me), nil
}

// OutlookRespondInvite answers a meeting request message in an Outlook conversation, then re-syncs.
func (s *Service) OutlookRespondInvite(ctx context.Context, itemID, messageID, answer string) error {
	_, ms, err := s.outlookTarget(ctx, itemID)
	if err != nil {
		return err
	}
	if err := ms.RespondInvite(ctx, messageID, answer); err != nil {
		return err
	}
	_, suffix := store.SplitItemID(itemID)
	go s.SyncSource(context.Background(), "outlook"+suffix)
	return nil
}

// OutlookReplyPlan is who a reply-all to an Outlook conversation goes to by default.
func (s *Service) OutlookReplyPlan(ctx context.Context, itemID string) (ReplyRecipients, string, error) {
	convID, ms, err := s.outlookTarget(ctx, itemID)
	if err != nil {
		return ReplyRecipients{}, "", err
	}
	return ms.OutlookReplyPlan(ctx, convID)
}

// OutlookSend replies to (mode "reply") or forwards an Outlook conversation, then re-syncs.
func (s *Service) OutlookSend(ctx context.Context, itemID, mode string, body MailBody, rcpt ReplyRecipients) error {
	convID, ms, err := s.outlookTarget(ctx, itemID)
	if err != nil {
		return err
	}
	if err := ms.OutlookSend(ctx, convID, mode, body, rcpt); err != nil {
		return err
	}
	_, suffix := store.SplitItemID(itemID)
	go s.SyncSource(context.Background(), "outlook"+suffix)
	return nil
}

// TeamsReply posts text in the item's Teams chat, as you.
func (s *Service) TeamsReply(ctx context.Context, itemID, text string) error {
	base, suffix := store.SplitItemID(itemID)
	chatID, ok := strings.CutPrefix(base, "teams-")
	if !ok || chatID == "" {
		return errors.New("this item is not a Teams chat")
	}
	if err := s.microsoftFor("microsoft"+suffix, s.accountOf(ctx, "teams"+suffix)).TeamsSend(ctx, chatID, text); err != nil {
		return err
	}
	go s.SyncSource(context.Background(), "teams"+suffix)
	return nil
}

// MicrosoftPeople are the people and contacts of each connected Microsoft
// account (for To/Cc autocomplete). An account that has not granted the
// permissions contributes nothing.
func (s *Service) MicrosoftPeople(ctx context.Context) [][2]string {
	conns, _ := s.Store.InboxIntegrations(ctx)
	var out [][2]string
	for _, c := range conns {
		kind, suffix, _ := strings.Cut(c.Source, "~")
		if kind != "outlook" {
			continue
		}
		if suffix != "" {
			suffix = "~" + suffix
		}
		ppl, err := s.microsoftFor("microsoft"+suffix, c.Account).OutlookPeople(ctx)
		if err != nil {
			s.Log.Debug("microsoft people", "conn", c.Source, "error", err)
		}
		out = append(out, ppl...)
	}
	return out
}

// GooglePeople are the contacts of each connected Gmail account.
func (s *Service) GooglePeople(ctx context.Context) [][2]string {
	conns, _ := s.Store.InboxIntegrations(ctx)
	var out [][2]string
	for _, c := range conns {
		if kind, _, _ := strings.Cut(c.Source, "~"); kind != "gmail" {
			continue
		}
		ppl, err := s.gmailFor(c.Source).GooglePeople(ctx, c.Account)
		if err != nil {
			s.Log.Debug("google people", "conn", c.Source, "error", err)
		}
		out = append(out, ppl...)
	}
	return out
}

// rememberOrg keeps a connection's app as its organisation's, named by the
// account's domain, unless it is already known (or is the shared app).
func (s *Service) rememberOrg(ctx context.Context, source string, c Credentials) {
	if c.ClientID == "" {
		return
	}
	if shared, err := LoadCredentials(s.Secrets, "microsoft"); err == nil && shared.ClientID == c.ClientID {
		return
	}
	for _, o := range MicrosoftOrgs(s.Secrets) {
		if o.ClientID == c.ClientID {
			return
		}
	}
	domain := ""
	if at := strings.LastIndex(s.accountOf(ctx, "outlook"+store.ConnSuffix(source)), "@"); at >= 0 {
		domain = s.accountOf(ctx, "outlook"+store.ConnSuffix(source))[at+1:]
	}
	if domain == "" {
		return
	}
	_ = SaveMicrosoftOrg(s.Secrets, MicrosoftOrg{Domain: domain, Label: domain, Credentials: c})
}

// gmailExcludes picks the leave-out rules Gmail can apply itself: plain
// addresses and from:address. Anything else stays a local rule.
func gmailExcludes(rules []string) []string {
	var out []string
	for _, r := range rules {
		v := strings.TrimSpace(r)
		v = strings.TrimPrefix(v, "from:")
		if strings.ContainsAny(v, " \"()") || !strings.Contains(v, "@") || strings.HasPrefix(v, "-") {
			continue
		}
		out = append(out, v)
		if len(out) == 40 { // Gmail queries have a length limit
			break
		}
	}
	return out
}

// MirrorStatus carries a done or reopen made here to the source, when the
// account's settings ask for it (ArchiveOnDone). Best effort: the source
// agreeing is helpful, not required, and a failure is logged only.
func (s *Service) MirrorStatus(ctx context.Context, it *store.InboxItem, status string) {
	conn := it.Conn
	if conn == "" {
		conn = it.Source
	}
	if !s.Store.InboxSettingsFor(ctx, conn).ArchiveOnDone {
		return
	}
	base, _ := store.SplitItemID(it.ID)
	var err error
	switch store.ConnKind(conn) {
	case "gmail":
		thread := strings.TrimPrefix(base, "gmail-thread-")
		g := s.gmailFor(conn)
		if status == store.InboxDone {
			err = g.ModifyThread(ctx, thread, nil, []string{"INBOX"})
		} else if status == store.InboxPending {
			err = g.ModifyThread(ctx, thread, []string{"INBOX"}, nil)
		}
	case "github":
		// Done here is done on GitHub; reopening cannot undo that there,
		// and new activity brings the thread back on its own.
		if status == store.InboxDone {
			err = s.GitHubMark(ctx, it.ID, true)
		}
	case "freshdesk":
		// Done resolves the ticket; reopening here opens it again.
		if status == store.InboxDone || status == store.InboxPending {
			err = s.FreshdeskStatus(ctx, it.ID, status == store.InboxDone)
		}
	case "outlook":
		if it.ExternalID == "" {
			return
		}
		m := s.microsoftFor("microsoft"+store.ConnSuffix(conn), "")
		folder := "archive"
		if status == store.InboxPending {
			folder = "inbox"
		} else if status != store.InboxDone {
			return
		}
		var moved struct {
			ID string `json:"id"`
		}
		err = m.do(ctx, http.MethodPost, "/me/messages/"+url.PathEscape(it.ExternalID)+"/move", map[string]string{"destinationId": folder}, &moved)
		if err == nil && moved.ID != "" {
			// A move gives the message a new id; keep it, so a later
			// reopen moves the right one back.
			_ = s.Store.SetInboxExternalID(ctx, it.ID, moved.ID)
		}
	default:
		return
	}
	if err != nil {
		s.Log.Warn("inbox: could not mirror to the source", "source", conn, "status", status, "error", err)
	}
}

// MarkReadAtSource marks an item read in its source (Gmail, Outlook).
func (s *Service) MarkReadAtSource(ctx context.Context, it *store.InboxItem) {
	conn := it.Conn
	if conn == "" {
		conn = it.Source
	}
	switch store.ConnKind(conn) {
	case "github":
		if err := s.GitHubMark(ctx, it.ID, false); err != nil {
			s.Log.Warn("inbox: could not mark read on GitHub", "error", err)
		}
	case "outlook":
		if it.ExternalID == "" {
			return
		}
		m := s.microsoftFor("microsoft"+store.ConnSuffix(conn), "")
		if err := m.do(ctx, http.MethodPatch, "/me/messages/"+url.PathEscape(it.ExternalID), map[string]bool{"isRead": true}, nil); err != nil {
			s.Log.Warn("inbox: could not mark read in Outlook", "error", err)
		}
	}
}

// SourceAction does one thing to an email at its source: archive, trash,
// star or unstar (Gmail labels; Outlook move or flag). Unlike MirrorStatus
// it always runs: the person pressed the button.
func (s *Service) SourceAction(ctx context.Context, it *store.InboxItem, action string) error {
	conn := it.Conn
	if conn == "" {
		conn = it.Source
	}
	base, _ := store.SplitItemID(it.ID)
	switch store.ConnKind(conn) {
	case "gmail":
		thread := strings.TrimPrefix(base, "gmail-thread-")
		g := s.gmailFor(conn)
		switch action {
		case "archive":
			return g.ModifyThread(ctx, thread, nil, []string{"INBOX"})
		case "unarchive":
			return g.ModifyThread(ctx, thread, []string{"INBOX"}, nil)
		case "star":
			return g.ModifyThread(ctx, thread, []string{"STARRED"}, nil)
		case "unstar":
			return g.ModifyThread(ctx, thread, nil, []string{"STARRED"})
		case "trash":
			token, err := g.Token(ctx)
			if err != nil {
				return err
			}
			var out map[string]any
			return g.do(ctx, token, http.MethodPost, "/threads/"+thread+"/trash", map[string]any{}, &out)
		case "untrash":
			token, err := g.Token(ctx)
			if err != nil {
				return err
			}
			var out map[string]any
			return g.do(ctx, token, http.MethodPost, "/threads/"+thread+"/untrash", map[string]any{}, &out)
		}
	case "outlook":
		if it.ExternalID == "" {
			return errors.New("Outlook did not give this message an id yet; try after the next sync")
		}
		m := s.microsoftFor("microsoft"+store.ConnSuffix(conn), "")
		path := "/me/messages/" + url.PathEscape(it.ExternalID)
		move := func(folder string) error {
			var moved struct {
				ID string `json:"id"`
			}
			if err := m.do(ctx, http.MethodPost, path+"/move", map[string]string{"destinationId": folder}, &moved); err != nil {
				return err
			}
			if moved.ID != "" {
				_ = s.Store.SetInboxExternalID(ctx, it.ID, moved.ID)
			}
			return nil
		}
		switch action {
		case "archive":
			return move("archive")
		case "unarchive", "untrash":
			return move("inbox")
		case "trash":
			return move("deleteditems")
		case "star":
			return m.do(ctx, http.MethodPatch, path, map[string]any{"flag": map[string]string{"flagStatus": "flagged"}}, nil)
		case "unstar":
			return m.do(ctx, http.MethodPatch, path, map[string]any{"flag": map[string]string{"flagStatus": "notFlagged"}}, nil)
		}
	case "slack", "teams":
		// Saved for later (C7): kept on this Mac. Slack's own saved items
		// and Teams' are not open to apps, so nothing changes there.
		if action == "star" || action == "unstar" {
			return nil
		}
		return errors.New("chats can be saved here, not archived or deleted")
	default:
		return errors.New("only email can be archived, deleted or starred here")
	}
	return errors.New("unknown action: " + action)
}

// MoveItem files an email in another folder of its account, as dragging it
// there in Gmail or Outlook does. Gmail: the thread gets the label and
// leaves the inbox (folder "INBOX" brings it back; "TRASH" trashes it).
// Outlook: the message moves to that folder (an id from Mailboxes, or a
// well-known name such as "inbox" or "archive").
func (s *Service) MoveItem(ctx context.Context, it *store.InboxItem, folder string, from ...string) error {
	if folder == "" || strings.ContainsAny(folder, "/?#") {
		return errors.New("bad folder")
	}
	conn := it.Conn
	if conn == "" {
		conn = it.Source
	}
	base, _ := store.SplitItemID(it.ID)
	switch store.ConnKind(conn) {
	case "gmail":
		thread := strings.TrimPrefix(base, "gmail-thread-")
		g := s.gmailFor(conn)
		switch folder {
		case "INBOX":
			// Undo of a move: back in the inbox, and out of the label it went to.
			var remove []string
			for _, f := range from {
				if f != "" && f != "INBOX" && !strings.ContainsAny(f, "/?#") {
					remove = append(remove, f)
				}
			}
			return g.ModifyThread(ctx, thread, []string{"INBOX"}, remove)
		case "ARCHIVE":
			return g.ModifyThread(ctx, thread, nil, []string{"INBOX"})
		case "TRASH":
			return s.SourceAction(ctx, it, "trash")
		case "STARRED":
			return g.ModifyThread(ctx, thread, []string{"STARRED"}, nil)
		case "SENT", "DRAFT", "SPAM":
			return errors.New("emails cannot be moved to " + strings.ToLower(folder))
		}
		return g.ModifyThread(ctx, thread, []string{folder}, []string{"INBOX"})
	case "outlook":
		if it.ExternalID == "" {
			return errors.New("Outlook did not give this message an id yet; try after the next sync")
		}
		if folder == "flagged" {
			return s.SourceAction(ctx, it, "star")
		}
		m := s.microsoftFor("microsoft"+store.ConnSuffix(conn), "")
		var moved struct {
			ID string `json:"id"`
		}
		if err := m.do(ctx, http.MethodPost, "/me/messages/"+url.PathEscape(it.ExternalID)+"/move", map[string]string{"destinationId": folder}, &moved); err != nil {
			return err
		}
		if moved.ID != "" {
			_ = s.Store.SetInboxExternalID(ctx, it.ID, moved.ID)
		}
		return nil
	}
	return errors.New("only Gmail and Outlook emails can be moved to a folder")
}

// SetGmailBaseForTest points every Gmail call at a test server ("" resets).
func SetGmailBaseForTest(base string) { setGmailAPIOverride(base) }

// UnsubscribeFrom leaves a mailing list the way the sender asked: a
// one-click POST (RFC 8058) when offered, else an email to the list's
// unsubscribe address from the same account. A plain web link is returned
// for the person to open themselves (it may need a confirmation page).
func (s *Service) UnsubscribeFrom(ctx context.Context, itemID string) (how, link string, err error) {
	threadID, conn, me, err := s.gmailTarget(ctx, itemID)
	if err != nil {
		return "", "", errors.New("unsubscribe works on Gmail messages")
	}
	msgs, err := s.gmailFor(conn).Thread(ctx, threadID)
	if err != nil {
		return "", "", err
	}
	var u *Unsubscribe
	for i := len(msgs) - 1; i >= 0 && u == nil; i-- {
		if !msgs[i].Sent {
			u = msgs[i].Unsubscribe
		}
	}
	if u == nil {
		return "", "", errors.New("this sender does not say how to unsubscribe")
	}
	switch {
	case u.OneClick:
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, u.URL, strings.NewReader("List-Unsubscribe=One-Click"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		hc := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, err := hc.Do(req)
		if err != nil {
			return "", "", err
		}
		res.Body.Close()
		if res.StatusCode >= 400 {
			return "", "", fmt.Errorf("the sender's unsubscribe answered %d", res.StatusCode)
		}
		return "one-click", "", nil
	case u.Mailto != "":
		addr, q, _ := strings.Cut(u.Mailto, "?")
		subject := "unsubscribe"
		if vals, err := url.ParseQuery(q); err == nil && vals.Get("subject") != "" {
			subject = vals.Get("subject")
		}
		if err := s.SendNewMail(ctx, conn, NewMail{To: []string{addr}, Subject: subject, Body: PlainBody("unsubscribe")}); err != nil {
			return "", "", err
		}
		_ = me
		return "email", "", nil
	default:
		return "link", u.URL, nil
	}
}

// MailTrail is the earlier emails a reply on this item would carry, so the person sees what the people on the thread
// will see under the new text. Gmail's trail is built here; Outlook adds the conversation itself, so it has none to show.
func (s *Service) MailTrail(ctx context.Context, itemID string) (TrailPreview, bool, error) {
	if strings.HasPrefix(itemID, "gmail-thread-") {
		threadID, conn, _, err := s.gmailTarget(ctx, itemID)
		if err != nil {
			return TrailPreview{}, false, err
		}
		t, err := s.gmailFor(conn).TrailFor(ctx, threadID)
		return t, true, err
	}
	return TrailPreview{}, false, nil
}

// isDemo: a seeded demo connection has no account behind it, so it is never synced.
func (s *Service) isDemo(ctx context.Context, conn string) bool {
	conns, _ := s.Store.InboxIntegrations(ctx)
	for _, c := range conns {
		if c.Source == conn {
			return store.IsDemoConn(c.Config)
		}
	}
	return false
}
