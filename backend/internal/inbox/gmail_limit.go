package inbox

import (
	"encoding/json"
	"fmt"
	"github.com/bhargava/equal-work-manager/backend/internal/brand"
	"os"
	"path/filepath"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"
)

/**
 * Gmail's per-user rate limit. When Gmail answers 429 ("User-rate limit
 * exceeded. Retry after <time>") every call for that account stops until
 * then, instead of retrying and extending the ban (a sync every 5 minutes
 * reading hundreds of threads, plus each email opened, kept it going all
 * evening on 4 Oct). The reader says when Gmail will answer again.
 */

// ErrGmailWait is returned while Gmail has asked this account to wait.
type ErrGmailWait struct{ Until time.Time }

func (e ErrGmailWait) Error() string {
	return fmt.Sprintf("Gmail asked Dispatch to wait until %s (too many requests); emails open again then", e.Until.Local().Format("3:04 PM"))
}

var gmailWaits sync.Map // token key (account) → time.Time

// gmailStrikes counts 429s in a row (within 2 h) per account.
var gmailStrikes sync.Map

type gmailStrike struct {
	n  int
	at time.Time
}

// The waits are kept on disk too: a restart (an update) must not forget
// Gmail asked to wait, or its first sync calls again and Gmail extends it.
var gmailWaitFile = func() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, brand.Name, "gmail-wait.json")
}()

var loadWaits sync.Once

func loadGmailWaits() {
	loadWaits.Do(func() {
		if gmailWaitFile == "" {
			return
		}
		b, err := os.ReadFile(gmailWaitFile)
		if err != nil {
			return
		}
		var m map[string]time.Time
		if json.Unmarshal(b, &m) != nil {
			return
		}
		for k, t := range m {
			if time.Now().Before(t) {
				gmailWaits.Store(k, t)
			}
		}
	})
}

func saveGmailWaits() {
	if gmailWaitFile == "" {
		return
	}
	m := map[string]time.Time{}
	gmailWaits.Range(func(k, v any) bool {
		if t := v.(time.Time); time.Now().Before(t) {
			m[k.(string)] = t
		}
		return true
	})
	b, _ := json.Marshal(m)
	_ = os.MkdirAll(filepath.Dir(gmailWaitFile), 0o700)
	_ = os.WriteFile(gmailWaitFile, b, 0o600)
}

var retryAfterText = regexp.MustCompile(`Retry after (\d{4}-\d\d-\d\dT[0-9:.]+Z)`)

// Gmail's per-user limit is 250 units a second; reading a thread costs 10.
// Sync used to read eight threads at a time with no pause: a few hundred
// threads in a burst on every start blew through it, and a ban followed.
// Every call for an account now waits its turn: at most 20 a second.
var gmailPaces sync.Map // account → *gmailPace

type gmailPace struct {
	mu   sync.Mutex
	next time.Time
}

const gmailGap = 50 * time.Millisecond

func gmailPaceWait(key string) {
	v, _ := gmailPaces.LoadOrStore(key, &gmailPace{})
	p := v.(*gmailPace)
	p.mu.Lock()
	now := time.Now()
	at := p.next
	if at.Before(now) {
		at = now
	}
	p.next = at.Add(gmailGap)
	p.mu.Unlock()
	time.Sleep(time.Until(at))
}

// gmailHold says whether calls for this account must wait, and paces them.
func gmailHold(key string) error {
	defer gmailPaceWait(key)
	loadGmailWaits()
	if v, ok := gmailWaits.Load(key); ok {
		if until := v.(time.Time); time.Now().Before(until) {
			return ErrGmailWait{Until: until}
		}
		gmailWaits.Delete(key)
	}
	return nil
}

// gmailLimited records a 429 and returns the error to give back.
func gmailLimited(key string, res *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	until := time.Now().Add(5 * time.Minute)
	if m := retryAfterText.FindSubmatch(body); m != nil {
		if t, err := time.Parse(time.RFC3339Nano, string(m[1])); err == nil {
			until = t
		}
	} else if s := res.Header.Get("Retry-After"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			until = time.Now().Add(time.Duration(n) * time.Second)
		}
	}
	// Refused again right after a wait: Gmail's own time was not the end,
	// and each early try extends it. Back off longer each time (30 min, 1 h,
	// 2 h, at most 4 h), whichever is later.
	if v, ok := gmailStrikes.Load(key); ok {
		st := v.(gmailStrike)
		if time.Since(st.at) < 2*time.Hour {
			n := st.n + 1
			back := time.Duration(15<<min(n, 4)) * time.Minute
			if back > 4*time.Hour {
				back = 4 * time.Hour
			}
			if t := time.Now().Add(back); t.After(until) {
				until = t
			}
			gmailStrikes.Store(key, gmailStrike{n: n, at: time.Now()})
		} else {
			gmailStrikes.Store(key, gmailStrike{n: 0, at: time.Now()})
		}
	} else {
		gmailStrikes.Store(key, gmailStrike{n: 0, at: time.Now()})
	}
	gmailWaits.Store(key, until)
	saveGmailWaits()
	return ErrGmailWait{Until: until}
}

// GmailWaitUntil is when the account may call Gmail again (zero: now).
func GmailWaitUntil(key string) time.Time {
	if v, ok := gmailWaits.Load(key); ok {
		if t := v.(time.Time); time.Now().Before(t) {
			return t
		}
	}
	return time.Time{}
}

type storeItem = store.InboxItem

// gmailCache keeps, per account, each thread's item as last built and the
// history id it was built at: a thread whose history id has not moved has
// not changed, so sync does not read it again.
type gmailCache struct {
	mu sync.Mutex
	m  map[string]gmailCached
}

type gmailCached struct {
	history string
	item    storeItem
	ok      bool
}

var gmailCaches sync.Map // account → *gmailCache

func gmailThreadCache(key string) *gmailCache {
	v, _ := gmailCaches.LoadOrStore(key, &gmailCache{m: map[string]gmailCached{}})
	return v.(*gmailCache)
}

func (c *gmailCache) get(id, history string) (gmailCached, bool) {
	if history == "" {
		return gmailCached{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[id]
	return v, ok && v.history == history
}

func (c *gmailCache) put(id, history string, item storeItem, ok bool) {
	if history == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[id] = gmailCached{history: history, item: item, ok: ok}
}
