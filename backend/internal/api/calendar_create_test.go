package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func inviteBody(account string, extra string) string {
	start := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Hour)
	return `{"account":"` + account + `","title":"HDFC sync","start":"` + start.Format(time.RFC3339) + `","end":"` + start.Add(30*time.Minute).Format(time.RFC3339) + `","attendees":["priya@hdfc.com","Itla <itla@equal.in>","priya@hdfc.com"]` + extra + `}`
}

// An invite is made in the chosen account, with the guests once each, in UTC, and the provider is asked to email them.
func TestCreateInviteInGoogleAndOutlook(t *testing.T) {
	srv, h := mcpTestServer(t)
	var mu sync.Mutex
	var google, graph map[string]any
	var googleQuery url.Values
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/calendars/primary/events"):
			googleQuery = r.URL.Query()
			_ = json.Unmarshal(b, &google)
			_, _ = w.Write([]byte(`{"id":"g1","htmlLink":"https://calendar.google.com/e/g1","hangoutLink":"https://meet.google.com/abc"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/me/events"):
			_ = json.Unmarshal(b, &graph)
			_, _ = w.Write([]byte(`{"id":"o1","webLink":"https://outlook.office.com/o1","onlineMeeting":{"joinUrl":"https://teams.microsoft.com/l/meetup-join/x"}}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()
	u, _ := url.Parse(fake.URL)
	srv.Inbox.HTTP = &http.Client{Transport: rewrite{u}}
	ctx := context.Background()
	exp := time.Now().Add(time.Hour).Format(time.RFC3339)
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "microsoft", inbox.Tokens{AccessToken: "m", RefreshToken: "r", ExpiresAt: exp})
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "g", RefreshToken: "r", ExpiresAt: exp})
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "outlook", Account: "me@x.in", Status: "connected"})
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@g.in", Status: "connected"})

	res := do(h, "POST", "/api/v1/calendar/events", "", inviteBody("gmail", `,"online":true,"description":"weekly"`))
	if res.Code != 200 || !strings.Contains(res.Body.String(), "meet.google.com/abc") || !strings.Contains(res.Body.String(), `"account":"me@g.in"`) {
		t.Fatalf("google: %d %s", res.Code, res.Body.String())
	}
	if googleQuery.Get("sendUpdates") != "all" || googleQuery.Get("conferenceDataVersion") != "1" {
		t.Errorf("google must email the guests and add the call: %v", googleQuery)
	}
	guests := google["attendees"].([]any)
	if len(guests) != 2 || guests[1].(map[string]any)["email"] != "itla@equal.in" {
		t.Errorf("guests once each, bare addresses: %v", guests)
	}
	if google["start"].(map[string]any)["timeZone"] != "UTC" || google["summary"] != "HDFC sync" || google["conferenceData"] == nil {
		t.Errorf("google body: %v", google)
	}

	res = do(h, "POST", "/api/v1/calendar/events", "", inviteBody("outlook", `,"online":true`))
	if res.Code != 200 || !strings.Contains(res.Body.String(), "meetup-join") {
		t.Fatalf("outlook: %d %s", res.Code, res.Body.String())
	}
	if graph["subject"] != "HDFC sync" || graph["isOnlineMeeting"] != true || len(graph["attendees"].([]any)) != 2 {
		t.Errorf("graph body: %v", graph)
	}
	if st := graph["start"].(map[string]any); st["timeZone"] != "UTC" || strings.ContainsAny(st["dateTime"].(string), "Z+") {
		t.Errorf("graph wants UTC without an offset: %v", st)
	}
}

// Bad input never reaches a provider, and an account that is not a connected mail account is refused.
func TestCreateInviteRefusesBadInput(t *testing.T) {
	srv, h := mcpTestServer(t)
	calls := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; _, _ = w.Write([]byte(`{}`)) }))
	defer fake.Close()
	u, _ := url.Parse(fake.URL)
	srv.Inbox.HTTP = &http.Client{Transport: rewrite{u}}
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "g", RefreshToken: "r", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	_ = srv.Store.PutInboxIntegration(context.Background(), store.InboxIntegration{Source: "gmail", Account: "me@g.in", Status: "connected"})
	at := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Hour)
	ok := func(mod map[string]any) string {
		m := map[string]any{"account": "gmail", "title": "T", "start": at.Format(time.RFC3339), "end": at.Add(time.Hour).Format(time.RFC3339), "attendees": []string{"a@b.in"}}
		for k, v := range mod {
			m[k] = v
		}
		b, _ := json.Marshal(m)
		return string(b)
	}
	for name, body := range map[string]string{
		"no title":        ok(map[string]any{"title": " "}),
		"ends before":     ok(map[string]any{"end": at.Add(-time.Hour).Format(time.RFC3339)}),
		"no offset":       ok(map[string]any{"start": "2026-11-20T10:00:00"}),
		"bad guest":       ok(map[string]any{"attendees": []string{"not an address"}}),
		"a day and more":  ok(map[string]any{"end": at.Add(30 * time.Hour).Format(time.RFC3339)}),
		"far future":      ok(map[string]any{"start": at.AddDate(5, 0, 0).Format(time.RFC3339), "end": at.AddDate(5, 0, 0).Add(time.Hour).Format(time.RFC3339)}),
		"unknown account": ok(map[string]any{"account": "slack"}),
		"another account": ok(map[string]any{"account": "gmail~9"}),
		"too many guests": ok(map[string]any{"attendees": manyGuests(60)}),
	} {
		if res := do(h, "POST", "/api/v1/calendar/events", "", body); res.Code == 200 {
			t.Errorf("%s was accepted: %s", name, res.Body.String())
		}
	}
	if calls != 0 {
		t.Fatalf("%d bad requests reached the provider", calls)
	}
}

// An account connected before Dispatch asked to create events is told to reconnect, not given a raw error.
func TestCreateInviteSaysReconnectWithoutWritePermission(t *testing.T) {
	srv, h := mcpTestServer(t)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer fake.Close()
	u, _ := url.Parse(fake.URL)
	srv.Inbox.HTTP = &http.Client{Transport: rewrite{u}}
	exp := time.Now().Add(time.Hour).Format(time.RFC3339)
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "g", RefreshToken: "r", ExpiresAt: exp})
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "microsoft", inbox.Tokens{AccessToken: "m", RefreshToken: "r", ExpiresAt: exp})
	_ = srv.Store.PutInboxIntegration(context.Background(), store.InboxIntegration{Source: "gmail", Account: "me@g.in", Status: "connected"})
	_ = srv.Store.PutInboxIntegration(context.Background(), store.InboxIntegration{Source: "outlook", Account: "me@x.in", Status: "connected"})
	for _, acct := range []string{"gmail", "outlook"} {
		res := do(h, "POST", "/api/v1/calendar/events", "", inviteBody(acct, ""))
		if res.Code == 200 || !strings.Contains(res.Body.String(), "reconnect this account") {
			t.Errorf("%s: %d %s", acct, res.Code, res.Body.String())
		}
	}
}

// From an agent, an invite is held until the person approves it, and nothing is created while it waits.
func TestCalendarCreateToolIsHeldForApproval(t *testing.T) {
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	created := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { created++; _, _ = w.Write([]byte(`{"id":"g1"}`)) }))
	defer fake.Close()
	u, _ := url.Parse(fake.URL)
	srv.Inbox.HTTP = &http.Client{Transport: rewrite{u}}
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "g", RefreshToken: "r", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@g.in", Status: "connected"})
	_, tok, _ := srv.Store.AddMCPClient(ctx, "agent", "send", false)
	at := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Hour)
	args, _ := json.Marshal(map[string]any{"account": "gmail", "title": "Board prep", "start": at.Format(time.RFC3339), "end": at.Add(time.Hour).Format(time.RFC3339), "attendees": []string{"cfo@acme.com"}})
	done := make(chan map[string]any, 1)
	go func() {
		_, out := rpc(t, h, tok, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"calendar_create","arguments":`+string(args)+`}}`)
		done <- out
	}()
	var pending store.MCPApproval
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if list, _ := srv.Store.MCPApprovals(ctx, 10); len(list) > 0 && list[0].Status == "pending" {
			pending = list[0]
			break
		}
	}
	if pending.Tool != "calendar_create" || !strings.Contains(pending.Summary, "cfo@acme.com") || !strings.Contains(pending.Summary, "Board prep") {
		t.Fatalf("not held, or the approval does not say who is invited: %+v", pending)
	}
	if created != 0 {
		t.Fatal("the invite was created before it was approved")
	}
	if res := do(h, "POST", "/api/v1/mcp/approvals/"+pending.ID, "", `{"decision":"decline"}`); res.Code != 200 {
		t.Fatalf("decline: %d", res.Code)
	}
	<-done
	if created != 0 {
		t.Fatal("a declined invite was created")
	}
}

// A read-only agent is never offered the tool.
func TestCalendarCreateIsNotOfferedToReadOnlyAgents(t *testing.T) {
	srv, h := mcpTestServer(t)
	_, tok, _ := srv.Store.AddMCPClient(context.Background(), "reader", "read", false)
	_, out := rpc(t, h, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	for _, x := range out["result"].(map[string]any)["tools"].([]any) {
		if x.(map[string]any)["name"] == "calendar_create" {
			t.Fatal("a read-only agent is offered calendar_create")
		}
	}
}

func manyGuests(n int) []string {
	var out []string
	for i := 0; i < n; i++ {
		out = append(out, "guest"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+string(rune('a'+i/26))+"@acme.com")
	}
	return out
}
