package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// The hosted Manager's shared Inbox: team sources only, keys sealed in the
// database, administrators connect, everyone signed in reads.
func TestSharedInboxOffersTeamSourcesOnly(t *testing.T) {
	key, _ := store.NewContentKey()
	if err := store.SetContentKey(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.SetContentKey(nil) })

	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /agents/me":
			_, _ = w.Write([]byte(`{"id":7,"contact":{"name":"Support Bot","email":"support@acme.com"}}`))
		case "GET /tickets":
			_, _ = w.Write([]byte(`[{"id":9,"subject":"Help","status":2,"priority":2,"created_at":"` + time.Now().Add(-5*time.Hour).UTC().Format(time.RFC3339) + `","updated_at":"` + time.Now().Add(-5*time.Hour).UTC().Format(time.RFC3339) + `","requester":{"name":"Asha","email":"asha@cust.com"}}]`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer fake.Close()
	inbox.SetFreshdeskBaseForTest(fake.URL)
	defer inbox.SetFreshdeskBaseForTest("")

	srv, _ := newTestServer(t)
	srv.Inbox = inbox.NewSharedService(srv.Store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.Inbox.NoWatch = true
	handler := srv.Routes(nil)
	admin := adminToken(t, srv)
	operator := operatorToken(t, srv)

	var list struct {
		Available bool             `json:"available"`
		Shared    bool             `json:"shared"`
		Sources   []map[string]any `json:"sources"`
	}
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox", operator, "").Body.Bytes(), &list)
	if !list.Available || !list.Shared || len(list.Sources) != 1 || list.Sources[0]["source"] != "freshdesk" {
		t.Fatalf("list: %+v", list)
	}
	// Your own mail never connects here.
	if res := do(handler, "POST", "/api/v1/inbox/sources/gmail/connect", admin, ""); res.Code != http.StatusPreconditionFailed || !strings.Contains(res.Body.String(), "desktop app") {
		t.Fatalf("gmail on the shared server: %d %s", res.Code, res.Body.String())
	}
	// Only an administrator connects the team's helpdesk.
	body := `{"domain":"acme","key":"key1"}`
	if res := do(handler, "POST", "/api/v1/inbox/sources/freshdesk/connect", operator, body); res.Code != http.StatusForbidden {
		t.Fatalf("operator connect: %d %s", res.Code, res.Body.String())
	}
	res := do(handler, "POST", "/api/v1/inbox/sources/freshdesk/connect", admin, body)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "support@acme.com · acme.freshdesk.com") {
		t.Fatalf("admin connect: %d %s", res.Code, res.Body.String())
	}
	// The key is kept sealed in the database, not in plain text.
	if v, err := srv.Store.ServerSecret(t.Context(), "tokens:freshdesk"); err != nil || !strings.Contains(v, "key1") {
		t.Fatalf("secret: %q %v", v, err)
	}
	// Settings and disconnect are the administrator's too.
	if res := do(handler, "DELETE", "/api/v1/inbox/sources/freshdesk", operator, ""); res.Code != http.StatusForbidden {
		t.Fatalf("operator disconnect: %d", res.Code)
	}
}

// Without a content key nothing is kept: the key is refused, not stored in clear.
func TestServerSecretsRefuseWithoutAContentKey(t *testing.T) {
	_ = store.SetContentKey(nil)
	srv, _ := newTestServer(t)
	sec := &inbox.DBSecrets{Store: srv.Store}
	if sec.Durable() {
		t.Fatal("durable without a key")
	}
	if err := sec.Set("tokens:freshdesk", "key1"); err == nil {
		t.Fatal("kept without a key")
	}
}

// End to end on the shared Manager: connect, sync into the store, the ticket
// listed with its group; replying posts to Freshdesk; done resolves it there
// when "Resolve when done" is on; a newer customer message reopens it.
func TestSharedInboxSyncReplyAndResolve(t *testing.T) {
	key, _ := store.NewContentKey()
	_ = store.SetContentKey(key)
	t.Cleanup(func() { _ = store.SetContentKey(nil) })
	requesterAt := time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339)
	var mu sync.Mutex
	got := map[string]string{}
	created := time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		got[r.Method+" "+r.URL.Path] = string(raw)
		at := requesterAt
		mu.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "GET /agents/me":
			_, _ = w.Write([]byte(`{"id":7,"contact":{"email":"support@acme.com"}}`))
		case "GET /tickets":
			_, _ = w.Write([]byte(`[{"id":9,"subject":"Help","status":2,"priority":3,"created_at":"` + created + `","updated_at":"` + at + `",
				"requester":{"name":"Asha","email":"asha@cust.com"},"stats":{"requester_responded_at":"` + at + `"}}]`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer fake.Close()
	inbox.SetFreshdeskBaseForTest(fake.URL)
	defer inbox.SetFreshdeskBaseForTest("")
	srv, _ := newTestServer(t)
	srv.Inbox = inbox.NewSharedService(srv.Store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.Inbox.NoWatch = true
	handler := srv.Routes(nil)
	admin := adminToken(t, srv)
	if res := do(handler, "POST", "/api/v1/inbox/sources/freshdesk/connect", admin, `{"domain":"acme","key":"k"}`); res.Code != http.StatusOK {
		t.Fatalf("connect: %d %s", res.Code, res.Body.String())
	}
	syncNow(t, srv.Inbox, "freshdesk")
	var list struct {
		Items []store.InboxItem `json:"items"`
	}
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox", admin, "").Body.Bytes(), &list)
	if len(list.Items) != 1 || list.Items[0].ID != "freshdesk-9" || list.Items[0].Status != "pending" || list.Items[0].Folder != "Unassigned" || list.Items[0].Priority != "high" {
		t.Fatalf("synced: %+v", list.Items)
	}
	if res := do(handler, "POST", "/api/v1/inbox/items/freshdesk-9/reply", admin, `{"text":"On it","note":true}`); res.Code != http.StatusOK {
		t.Fatalf("note: %d %s", res.Code, res.Body.String())
	}
	mu.Lock()
	note := got["POST /tickets/9/notes"]
	mu.Unlock()
	if !strings.Contains(note, "On it") || !strings.Contains(note, `"private":true`) {
		t.Fatalf("note body: %q", note)
	}
	if res := do(handler, "PUT", "/api/v1/inbox/sources/freshdesk/settings", admin, `{"archiveOnDone":true}`); res.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", res.Code, res.Body.String())
	}
	if res := do(handler, "PATCH", "/api/v1/inbox/items/freshdesk-9", admin, `{"status":"done"}`); res.Code != http.StatusOK {
		t.Fatalf("done: %d", res.Code)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		put, ok := got["PUT /tickets/9"]
		mu.Unlock()
		if ok {
			if put != `{"status":4}` {
				t.Fatalf("resolve body: %q", put)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("done did not resolve the ticket")
		}
		time.Sleep(50 * time.Millisecond)
	}
	// The customer writes again: back in Waiting.
	mu.Lock()
	requesterAt = time.Now().Add(-1 * time.Hour).UTC().Format(time.RFC3339)
	mu.Unlock()
	syncNow(t, srv.Inbox, "freshdesk")
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox", admin, "").Body.Bytes(), &list)
	if len(list.Items) != 1 || list.Items[0].Status != "pending" {
		t.Fatalf("reopen: %+v", list.Items)
	}
}

// syncNow waits for any background sync a connect started, then syncs once itself. SyncSource returns straight away
// when one is already running, so calling it right after a connect read the list before either had finished.
func syncNow(t *testing.T, svc *inbox.Service, source string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for svc.Syncing()[source] && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	svc.SyncSource(t.Context(), source)
}
