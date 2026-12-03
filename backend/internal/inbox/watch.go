package inbox

import (
	"context"
	"net/url"
	"sort"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Live delivery (Inbox v2, Phase A2).
 *
 * A full sync reads every conversation and takes 20–45 s, so it cannot run
 * every few seconds. Instead each connection gets a cheap "anything new?"
 * check (a few hundred bytes from the source), and only a connection whose
 * answer changed is synced. Everything runs on this Mac against the source's
 * own API: no push server of ours, no webhook (privacy rule P1).
 *
 *   Gmail     the mailbox's historyId from users.getProfile (Google's own
 *             change counter; one cheap call).
 *   Outlook   the newest message in the inbox ($top=1, id and time only).
 *   Teams     the newest message preview across your chats (/me/chats).
 *   Slack     the newest DM and the newest mention of you (search.messages,
 *             count 1 each).
 *
 * The full sync every 5 minutes stays, so a check that misses something
 * (a deletion, a moved message) is caught there.
 */

// Watch interval and per-source cadence.
const (
	watchTick  = 5 * time.Second
	gmailEvery = 30 * time.Second
	// gmailSyncGap: at most one change-driven Gmail sync this often.
	gmailSyncGap = 3 * time.Minute
	graphEvery   = 20 * time.Second
	slackEvery   = 20 * time.Second
	githubEvery  = 60 * time.Second
	watchTimeout = 15 * time.Second
)

type watchState struct {
	mu    sync.Mutex
	marks map[string]string    // conn → last seen marker
	next  map[string]time.Time // conn → when to check next
	fails map[string]int       // conn → consecutive check errors (backs off)
	// synced: when a change last synced the connection (Gmail is spaced).
	synced map[string]time.Time
}

// Marker is what a change check returns: an opaque value that differs once
// something new has arrived. "" means "could not tell" (no sync forced).
type marker func(ctx context.Context) (string, error)

func (s *Service) watchMarker(ctx context.Context, c store.InboxIntegration) (marker, time.Duration) {
	kind := store.ConnKind(c.Source)
	suffix := store.ConnSuffix(c.Source)
	switch kind {
	case "gmail":
		g := s.gmailFor(c.Source)
		return func(ctx context.Context) (string, error) { return g.changeMarker(ctx) }, gmailEvery
	case "outlook":
		m := s.microsoftFor("microsoft"+suffix, c.Account)
		return func(ctx context.Context) (string, error) {
			var out struct {
				Value []struct {
					ID               string `json:"id"`
					ReceivedDateTime string `json:"receivedDateTime"`
				} `json:"value"`
			}
			if err := m.get(ctx, "/me/mailFolders/inbox/messages", url.Values{"$top": {"1"}, "$select": {"id,receivedDateTime"}, "$orderby": {"receivedDateTime desc"}}, &out); err != nil {
				return "", err
			}
			if len(out.Value) == 0 {
				return "empty", nil
			}
			return out.Value[0].ReceivedDateTime + "|" + out.Value[0].ID, nil
		}, graphEvery
	case "teams":
		m := s.microsoftFor("microsoft"+suffix, c.Account)
		return func(ctx context.Context) (string, error) {
			// The newest message in any chat. Measured: a chat's own
			// lastUpdatedDateTime lags its messages, so the preview is used.
			var out struct {
				Value []struct {
					LastMessagePreview *struct {
						ID              string `json:"id"`
						CreatedDateTime string `json:"createdDateTime"`
					} `json:"lastMessagePreview"`
				} `json:"value"`
			}
			if err := m.get(ctx, "/me/chats", url.Values{"$top": {"50"}, "$expand": {"lastMessagePreview"}}, &out); err != nil {
				return "", err
			}
			latest := ""
			for _, v := range out.Value {
				if p := v.LastMessagePreview; p != nil && p.CreatedDateTime+"|"+p.ID > latest {
					latest = p.CreatedDateTime + "|" + p.ID
				}
			}
			return latest, nil
		}, graphEvery
	case "slack":
		sl := s.slackFor(c.Source, c.Config["slackUserId"])
		return func(ctx context.Context) (string, error) { return sl.changeMarker(ctx) }, slackEvery
	case "github":
		// GitHub asks clients to poll notifications at most once a minute.
		g := s.githubFor(ctx, c.Source)
		return func(ctx context.Context) (string, error) { return g.changeMarker(ctx) }, githubEvery
	}
	return nil, 0
}

// changeMarker: Gmail's history id for the mailbox. It only moves forward,
// and moves on any change (new mail, labels, read state), which errs on the
// side of syncing.
func (g *Gmail) changeMarker(ctx context.Context) (string, error) {
	token, err := g.Token(ctx)
	if err != nil {
		return "", err
	}
	var p struct {
		HistoryID string `json:"historyId"`
	}
	if err := g.get(ctx, token, "/profile", nil, &p); err != nil {
		return "", err
	}
	return p.HistoryID, nil
}

// changeMarker: the newest DM to you and the newest mention of you, from
// search (two calls, count 1). Measured: the DM list's own "updated" field
// lags by months, so it cannot be used for this.
func (s *Slack) changeMarker(ctx context.Context) (string, error) {
	t, err := s.Token()
	if err != nil {
		return "", err
	}
	newest := func(q string) (string, error) {
		var m struct {
			Messages struct {
				Matches []struct {
					TS string `json:"ts"`
				} `json:"matches"`
			} `json:"messages"`
		}
		if err := s.call(ctx, t.AccessToken, "search.messages", url.Values{"query": {q}, "count": {"1"}, "sort": {"timestamp"}, "sort_dir": {"desc"}}, &m); err != nil {
			return "", err
		}
		if len(m.Messages.Matches) == 0 {
			return "-", nil
		}
		return m.Messages.Matches[0].TS, nil
	}
	dm, err := newest("is:dm")
	if err != nil {
		return "", err
	}
	mention := "-"
	if s.UserID != "" {
		mention, _ = newest("<@" + s.UserID + ">")
	}
	return dm + "|" + mention, nil
}

// Watch runs the change checks until ctx ends. Started by Start.
func (s *Service) Watch(ctx context.Context) {
	st := &watchState{marks: map[string]string{}, next: map[string]time.Time{}, fails: map[string]int{}, synced: map[string]time.Time{}}
	tick := watchTick
	if s.watchTick > 0 {
		tick = s.watchTick
	}
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		conns, err := s.Store.InboxIntegrations(ctx)
		if err != nil {
			continue
		}
		sort.Slice(conns, func(i, j int) bool { return conns[i].Source < conns[j].Source })
		now := time.Now()
		var wg sync.WaitGroup
		for _, c := range conns {
			if store.IsDemoConn(c.Config) {
				continue
			}
			st.mu.Lock()
			due := !now.Before(st.next[c.Source])
			st.mu.Unlock()
			if !due || s.Syncing()[c.Source] {
				continue
			}
			markerFor := s.watchMarker
			if s.markerHook != nil {
				markerFor = s.markerHook
			}
			check, every := markerFor(ctx, c)
			if check == nil {
				continue
			}
			wg.Add(1)
			go func(c store.InboxIntegration) {
				defer wg.Done()
				cctx, cancel := context.WithTimeout(ctx, watchTimeout)
				mark, err := check(cctx)
				cancel()
				st.mu.Lock()
				if err != nil || mark == "" {
					// Back off on errors (token expired, offline): 2×, 4×… up to 5 min.
					st.fails[c.Source]++
					wait := every << min(st.fails[c.Source], 4)
					if wait > 5*time.Minute {
						wait = 5 * time.Minute
					}
					st.next[c.Source] = time.Now().Add(wait)
					st.mu.Unlock()
					return
				}
				st.fails[c.Source] = 0
				st.next[c.Source] = time.Now().Add(every)
				prev, seen := st.marks[c.Source]
				st.marks[c.Source] = mark
				st.mu.Unlock()
				// The first check only learns where things stand.
				// Gmail's history id moves on every change in the mailbox,
				// including mail from muted senders (thousands a week here),
				// so a change there syncs at most every 3 minutes: on 4 Oct
				// a sync every 15 s read hundreds of full threads each time
				// and Gmail cut the account off for a day.
				if seen && prev != mark && store.ConnKind(c.Source) == "gmail" {
					st.mu.Lock()
					last := st.synced[c.Source]
					if time.Since(last) < gmailSyncGap {
						st.marks[c.Source] = prev // still unsynced: try again later
						st.mu.Unlock()
						return
					}
					st.synced[c.Source] = time.Now()
					st.mu.Unlock()
				}
				if seen && prev != mark {
					s.Log.Info("inbox: change seen, syncing", "source", c.Source)
					if s.syncHook != nil {
						s.syncHook(c.Source)
					} else {
						s.SyncSource(ctx, c.Source)
					}
				}
			}(c)
		}
		wg.Wait()
	}
}
