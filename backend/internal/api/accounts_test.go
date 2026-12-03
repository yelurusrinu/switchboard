package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func TestTwoGmailAccounts(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	srv.Inbox.OAuth = &inbox.OAuth{Secrets: srv.Inbox.Secrets, RedirectBase: "http://127.0.0.1:38918"}
	_ = inbox.SaveCredentials(srv.Inbox.Secrets, "google", inbox.Credentials{ClientID: "cid", ClientSecret: "sec"})
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@acme.com"})
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail~2", Account: "support@acme.com"})
	// The same thread seen by both accounts is two items.
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-t1", Title: "Mine", Sender: "A", SourceTime: time.Now()}}, true)
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail~2", []store.InboxItem{{ID: "gmail-thread-t1~2", Title: "Support", Sender: "B", SourceTime: time.Now()}}, true)
	var list struct {
		Items   []store.InboxItem
		Sources []struct {
			Source, Conn, Account string
			Connected             bool
		}
	}
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox", token, "").Body.Bytes(), &list)
	if len(list.Items) != 2 {
		t.Fatalf("items: %+v", list.Items)
	}
	for _, it := range list.Items {
		if it.Source != "gmail" || (it.ID == "gmail-thread-t1~2") != (it.Conn == "gmail~2") {
			t.Errorf("item: %+v", it)
		}
	}
	var gm []string
	for _, s := range list.Sources {
		if s.Source == "gmail" {
			gm = append(gm, s.Conn+"="+s.Account)
		}
	}
	if strings.Join(gm, ",") != "gmail=me@acme.com,gmail~2=support@acme.com" {
		t.Fatalf("gmail sources: %v", gm)
	}
	// A full sync of the first account does not touch the second's items.
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", nil, true)
	if it, _ := srv.Store.InboxItem(ctx, "gmail-thread-t1~2"); it == nil {
		t.Fatal("second account's item gone")
	}
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-t1", Title: "Mine", Sender: "A", SourceTime: time.Now()}}, true)
	// Adding another account asks for a new connection with the account picker.
	res := do(handler, "POST", "/api/v1/inbox/sources/gmail/connect?another=1", token, "")
	var out struct{ URL string }
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if res.Code != http.StatusOK || !strings.Contains(out.URL, "select_account") {
		t.Fatalf("connect another: %d %s", res.Code, res.Body.String())
	}
	if got := srv.Inbox.NextConn(ctx, "gmail"); got != "gmail~3" {
		t.Errorf("next conn: %s", got)
	}
	// Settings and disconnect address one account.
	if r := do(handler, "PUT", "/api/v1/inbox/sources/gmail~2/settings", token, `{"windowDays":3}`); r.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", r.Code, r.Body.String())
	}
	if st := srv.Store.InboxSettingsFor(ctx, "gmail"); st.WindowDays != 0 {
		t.Error("settings leaked to the first account")
	}
	do(handler, "DELETE", "/api/v1/inbox/sources/gmail~2", token, "")
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox", token, "").Body.Bytes(), &list)
	if len(list.Items) != 1 || list.Items[0].ID != "gmail-thread-t1" {
		t.Fatalf("after disconnecting support@: %+v", list.Items)
	}
	if r := do(handler, "PUT", "/api/v1/inbox/sources/gmail~99/settings", token, `{}`); r.Code != http.StatusBadRequest {
		t.Errorf("bad conn id: %d", r.Code)
	}
}

func TestSecondAccountRepliesAsItself(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail~2", Account: "support@acme.com"})
	if got := inbox.ItemConn("gmail-thread-x~2", "gmail"); got != "gmail~2" {
		t.Fatalf("conn: %s", got)
	}
	if got := inbox.ItemConn("gmail-thread-x", "gmail"); got != "gmail" {
		t.Fatalf("conn: %s", got)
	}
	// No tokens for gmail~2 here: the reply must fail on that account's
	// token, not quietly use the first account's.
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "first", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	_, err := srv.Inbox.GmailReply(ctx, "gmail-thread-x~2", inbox.PlainBody("hi"))
	if err == nil {
		t.Fatal("replied with the wrong account's token")
	}
}

func TestSameAccountAgainIsNotADuplicate(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = inbox.NewService(srv.Store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.Inbox.Secrets = inbox.NewMemorySecrets()
	ctx := context.Background()
	for _, kind := range []string{"microsoft", "gmail"} {
		first, second := kind, kind+"~2"
		for _, conn := range []string{first, second} {
			_ = inbox.SaveTokens(srv.Inbox.Secrets, conn, inbox.Tokens{AccessToken: conn})
			srv.Inbox.OnConnectedForTest(inbox.Connected{Source: kind, Conn: conn, Account: "me@x.com"})
		}
	}
	conns, _ := srv.Store.InboxIntegrations(ctx)
	var ids []string
	for _, c := range conns {
		ids = append(ids, c.Source)
	}
	if strings.Join(ids, ",") != "gmail,outlook,teams" {
		t.Fatalf("connections: %v", ids)
	}
	// The newer sign-in's tokens replaced the first's; the extra ones are gone.
	if tok, _ := inbox.LoadTokens(srv.Inbox.Secrets, "microsoft"); tok.AccessToken != "microsoft~2" {
		t.Errorf("microsoft token: %q", tok.AccessToken)
	}
	if _, err := inbox.LoadTokens(srv.Inbox.Secrets, "microsoft~2"); err == nil {
		t.Error("duplicate token kept")
	}
}

func TestMicrosoftAccountWithItsOwnApp(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	srv.Inbox.OAuth = &inbox.OAuth{Secrets: srv.Inbox.Secrets, RedirectBase: "http://127.0.0.1:38919"}
	_ = inbox.SaveCredentials(srv.Inbox.Secrets, "microsoft", inbox.Credentials{ClientID: "shared", ClientSecret: "s", Tenant: "11111111-1111-1111-1111-111111111111"})
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "outlook", Account: "me@moneyone.in"})
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "teams", Account: "me@moneyone.in"})
	body := `{"clientId":"22222222-2222-2222-2222-222222222222","clientSecret":"their-secret","tenant":"0685f9b5-9ad4-4b77-ad3f-3a86f3fa9338"}`
	res := do(handler, "POST", "/api/v1/inbox/sources/outlook/connect?another=1", token, body)
	var out struct{ URL string }
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if res.Code != http.StatusOK || !strings.Contains(out.URL, "login.microsoftonline.com/0685f9b5-9ad4-4b77-ad3f-3a86f3fa9338/") || !strings.Contains(out.URL, "client_id=22222222") {
		t.Fatalf("own app connect: %d %s", res.Code, res.Body.String())
	}
	own, err := inbox.CredentialsFor(srv.Inbox.Secrets, "microsoft", "microsoft~2")
	if err != nil || own.ClientID != "22222222-2222-2222-2222-222222222222" {
		t.Fatalf("own creds: %+v %v", own, err)
	}
	if shared, _ := inbox.LoadCredentials(srv.Inbox.Secrets, "microsoft"); shared.ClientID != "shared" {
		t.Fatal("the shared app was overwritten")
	}
	// The first account still uses the shared app.
	if c, _ := inbox.CredentialsFor(srv.Inbox.Secrets, "microsoft", "microsoft"); c.ClientID != "shared" {
		t.Error("first account lost the shared app")
	}
	// Bad ids are refused; Gmail cannot bring its own app this way.
	if r := do(handler, "POST", "/api/v1/inbox/sources/outlook/connect?another=1", token, `{"clientId":"nope","clientSecret":"x","tenant":"y"}`); r.Code != http.StatusBadRequest {
		t.Errorf("bad ids: %d", r.Code)
	}
	if r := do(handler, "POST", "/api/v1/inbox/sources/gmail/connect?another=1", token, body); r.Code != http.StatusBadRequest {
		t.Errorf("gmail own app: %d", r.Code)
	}
	// Disconnecting it removes its app too.
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "outlook~2", Account: "me@onemoney.in"})
	do(handler, "DELETE", "/api/v1/inbox/sources/outlook~2", token, "")
	if _, err := inbox.LoadCredentials(srv.Inbox.Secrets, "microsoft~2"); err == nil {
		t.Error("own app kept after disconnect")
	}
}
