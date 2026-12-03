package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Starring a label pins it beside Inbox (kept with its name), without
// adding it to what syncs into Waiting; unstarring removes it.
func TestPinFolderBesideInbox(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@acme.com"})
	_ = srv.Store.PutInboxSettings(ctx, "gmail", store.InboxSettings{Labels: []string{"INBOX"}})

	res := do(handler, http.MethodPost, "/api/v1/inbox/sources/gmail/pinned", token, `{"id":"Label_7","name":"1. HDFC","pin":true}`)
	if res.Code != http.StatusOK {
		t.Fatalf("pin: %d %s", res.Code, res.Body.String())
	}
	st := srv.Store.InboxSettingsFor(ctx, "gmail")
	if len(st.Pinned) != 1 || st.Pinned[0] != "Label_7" || st.Names["Label_7"] != "1. HDFC" {
		t.Fatalf("not pinned: %+v", st)
	}
	if len(st.Labels) != 1 || st.Labels[0] != "INBOX" {
		t.Fatalf("pinning must not change what syncs: %v", st.Labels)
	}
	// Pinning twice keeps one.
	_ = do(handler, http.MethodPost, "/api/v1/inbox/sources/gmail/pinned", token, `{"id":"Label_7","name":"1. HDFC","pin":true}`)
	if n := len(srv.Store.InboxSettingsFor(ctx, "gmail").Pinned); n != 1 {
		t.Fatalf("duplicate pin: %d", n)
	}
	res = do(handler, http.MethodPost, "/api/v1/inbox/sources/gmail/pinned", token, `{"id":"Label_7","pin":false}`)
	if res.Code != http.StatusOK || len(srv.Store.InboxSettingsFor(ctx, "gmail").Pinned) != 0 {
		t.Fatalf("unpin: %d %s", res.Code, res.Body.String())
	}
	// Slack has no folders to pin.
	if res := do(handler, http.MethodPost, "/api/v1/inbox/sources/slack/pinned", token, `{"id":"C1","pin":true}`); res.Code != http.StatusBadRequest {
		t.Fatalf("slack pin should be refused: %d", res.Code)
	}
}
