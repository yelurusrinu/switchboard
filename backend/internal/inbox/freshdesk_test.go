package inbox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// A fake helpdesk: agent 7 is "me". Tickets: 101 open, unassigned, the
// customer wrote last; 102 assigned to me; 103 pending (waiting on the
// customer); 104 answered by an agent after the customer; 105 resolved.
func fakeFreshdesk(t *testing.T) *sync.Map {
	t.Helper()
	calls := &sync.Map{}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("key1:X"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != want {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"invalid_credentials","message":"You have to be logged in to perform this action."}`))
			return
		}
		key := r.Method + " " + r.URL.Path
		if r.Body != nil {
			raw, _ := io.ReadAll(r.Body)
			if len(raw) > 0 {
				calls.Store(key, string(raw))
			} else {
				calls.Store(key, "")
			}
		}
		switch key {
		case "GET /agents/me":
			_, _ = w.Write([]byte(`{"id":7,"contact":{"name":"Me Agent","email":"me@acme.com"}}`))
		case "GET /agents":
			_, _ = w.Write([]byte(`[{"id":7,"contact":{"name":"Me Agent"}},{"id":8,"contact":{"name":"Ravi"}}]`))
		case "GET /groups":
			_, _ = w.Write([]byte(`[{"id":1,"name":"Billing"}]`))
		case "GET /tickets":
			q := r.URL.Query()
			if q.Get("include") != "requester,stats,description" || q.Get("updated_since") == "" {
				t.Errorf("list query: %v", q)
			}
			_, _ = w.Write([]byte(`[
				{"id":101,"subject":"Cannot log in","status":2,"priority":4,"responder_id":null,"group_id":1,
				 "created_at":"2026-10-10T10:00:00Z","updated_at":"2026-10-12T10:00:00Z","description_text":"Help, locked out",
				 "requester":{"name":"Asha Rao","email":"asha@cust.com"},
				 "stats":{"agent_responded_at":"2026-10-11T10:00:00Z","requester_responded_at":"2026-10-12T09:00:00Z"}},
				{"id":102,"subject":"Invoice copy","status":2,"priority":2,"responder_id":7,
				 "created_at":"2026-10-11T10:00:00Z","updated_at":"2026-10-11T10:00:00Z","description_text":"Send invoice",
				 "requester":{"name":"Bo","email":"bo@cust.com"},"stats":{}},
				{"id":103,"subject":"Waiting on them","status":3,"priority":1,"responder_id":8,
				 "created_at":"2026-10-11T10:00:00Z","updated_at":"2026-10-11T11:00:00Z","description_text":"x",
				 "requester":{"name":"Cy","email":"cy@cust.com"},"stats":{}},
				{"id":104,"subject":"Answered","status":2,"priority":2,"responder_id":8,
				 "created_at":"2026-10-11T10:00:00Z","updated_at":"2026-10-11T12:00:00Z","description_text":"y",
				 "requester":{"name":"Di","email":"di@cust.com"},"stats":{"agent_responded_at":"2026-10-11T12:00:00Z"}},
				{"id":105,"subject":"Done","status":4,"priority":2,"created_at":"2026-10-11T10:00:00Z","updated_at":"2026-10-11T12:00:00Z"}]`))
		case "GET /tickets/101":
			_, _ = w.Write([]byte(`{"id":101,"subject":"Cannot log in","description_text":"Help, locked out","created_at":"2026-10-10T10:00:00Z","requester":{"name":"Asha Rao","email":"asha@cust.com"}}`))
		case "GET /tickets/101/conversations":
			_, _ = w.Write([]byte(`[
				{"id":3,"body_text":"Still locked","incoming":true,"private":false,"user_id":50,"from_email":"asha@cust.com","created_at":"2026-10-12T09:00:00Z"},
				{"id":2,"body_text":"Try a reset","incoming":false,"private":false,"user_id":7,"from_email":"support@acme.com","created_at":"2026-10-11T10:00:00Z"},
				{"id":4,"body_text":"Check SSO","incoming":false,"private":true,"user_id":8,"created_at":"2026-10-12T09:30:00Z"}]`))
		case "POST /tickets/101/reply", "POST /tickets/101/notes":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		case "PUT /tickets/101":
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected %s", key)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	SetFreshdeskBaseForTest(srv.URL)
	t.Cleanup(func() { SetFreshdeskBaseForTest(""); srv.Close() })
	return calls
}

func fd(shared bool) *Freshdesk {
	return &Freshdesk{Domain: "acme.freshdesk.com", Me: 7, Shared: shared, Key: func() (string, error) { return "key1", nil }}
}

func TestFreshdeskFetchItems(t *testing.T) {
	_ = fakeFreshdesk(t)
	items, complete, err := fd(false).Fetch(context.Background())
	if err != nil || !complete || len(items) != 4 {
		t.Fatalf("fetch: %d %v %v", len(items), complete, err)
	}
	byID := map[string]int{}
	for i, it := range items {
		byID[it.ID] = i
	}
	if _, ok := byID["freshdesk-105"]; ok {
		t.Fatal("a resolved ticket came in")
	}
	a := items[byID["freshdesk-101"]]
	if a.Source != "freshdesk" || a.Title != "#101 Cannot log in" || a.Sender != "Asha Rao" || a.Folder != FreshdeskUnassigned ||
		a.Priority != "high" || a.Channel != "Billing" || a.Answered || a.ExternalID != "2026-10-12T09:00:00Z" ||
		a.ExternalURL != "https://acme.freshdesk.com/a/tickets/101" {
		t.Fatalf("ticket 101: %+v", a)
	}
	// The address goes in the From line, so the reader shows it.
	if !strings.HasPrefix(a.FullContent, "From: Asha Rao <asha@cust.com>\nTicket #101 · Open · Urgent priority · Billing") || !strings.Contains(a.FullContent, "Help, locked out") {
		t.Fatalf("content: %q", a.FullContent)
	}
	if items[byID["freshdesk-102"]].Folder != FreshdeskMine {
		t.Fatal("mine not in Assigned to me")
	}
	if p := items[byID["freshdesk-103"]]; !p.Answered || p.Priority != "low" || p.Folder != FreshdeskOthers || !strings.Contains(p.FullContent, "Assigned to Ravi") {
		t.Fatalf("pending: %+v", p)
	}
	if !items[byID["freshdesk-104"]].Answered {
		t.Fatal("an agent answered last but it is waiting")
	}
	// On the hosted Manager, the key's owner is not the reader: no "mine".
	shared, _, _ := fd(true).Fetch(context.Background())
	for _, it := range shared {
		if it.Folder == FreshdeskMine || it.Folder == FreshdeskOthers {
			t.Fatalf("shared folder: %s", it.Folder)
		}
	}
}

func TestFreshdeskConversationReplyNoteAndStatus(t *testing.T) {
	calls := fakeFreshdesk(t)
	f := fd(false)
	msgs, err := f.Conversation(context.Background(), "101")
	if err != nil || len(msgs) != 4 {
		t.Fatalf("conversation: %+v %v", msgs, err)
	}
	if msgs[0].Who != "Asha Rao" || msgs[0].Text != "Help, locked out" || msgs[1].Text != "Try a reset" || !msgs[1].Mine ||
		msgs[2].Who != "asha@cust.com" || msgs[3].Text != "(private note) Check SSO" {
		t.Fatalf("order/content: %+v", msgs)
	}
	if err := f.Reply(context.Background(), "101", "Hi <Asha>\n\nDone", false); err != nil {
		t.Fatal(err)
	}
	raw, _ := calls.Load("POST /tickets/101/reply")
	var body map[string]any
	_ = json.Unmarshal([]byte(raw.(string)), &body)
	if body["body"] != "<p>Hi &lt;Asha&gt;</p><p>Done</p>" {
		t.Fatalf("reply body: %v", body)
	}
	if err := f.Reply(context.Background(), "101", "internal", true); err != nil {
		t.Fatal(err)
	}
	if raw, _ := calls.Load("POST /tickets/101/notes"); !strings.Contains(raw.(string), `"private":true`) {
		t.Fatalf("note: %v", raw)
	}
	if err := f.SetStatus(context.Background(), "101", fdResolved); err != nil {
		t.Fatal(err)
	}
	if raw, _ := calls.Load("PUT /tickets/101"); raw != `{"status":4}` {
		t.Fatalf("status: %v", raw)
	}
}

func TestFreshdeskConnect(t *testing.T) {
	_ = fakeFreshdesk(t)
	s := &Service{Secrets: NewMemorySecrets(), syncing: map[string]bool{}}
	for _, d := range []string{"", "evil.com", "a.freshdesk.com.evil.com"} {
		if _, err := FreshdeskDomain(d); err == nil {
			t.Errorf("domain %q accepted", d)
		}
	}
	for in, want := range map[string]string{"acme": "acme.freshdesk.com", "https://Acme.freshdesk.com/a/tickets/5": "acme.freshdesk.com"} {
		if got, err := FreshdeskDomain(in); err != nil || got != want {
			t.Errorf("domain %q: %q %v", in, got, err)
		}
	}
	// Memory secrets are not durable: a key is not taken where it would be lost.
	if _, err := s.ConnectFreshdesk(context.Background(), "freshdesk", "acme", "key1"); err == nil || !strings.Contains(err.Error(), "cannot keep the key") {
		t.Fatalf("non-durable: %v", err)
	}
	if got, _ := LoadTokens(s.Secrets, "freshdesk"); got.AccessToken != "" {
		t.Fatal("a key was kept")
	}
}

func TestFreshdeskWrongKey(t *testing.T) {
	_ = fakeFreshdesk(t)
	bad := &Freshdesk{Domain: "acme.freshdesk.com", Key: func() (string, error) { return "nope", nil }}
	if _, _, _, err := bad.WhoAmI(context.Background()); err == nil || !strings.Contains(err.Error(), "reconnect") {
		t.Fatalf("401: %v", err)
	}
}
