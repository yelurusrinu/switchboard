package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func TestVoiceInboxToolsOnlyForSuperAdminOnServerInbox(t *testing.T) {
	srv, _ := newTestServer(t)
	ctx := context.Background()
	super, _, _ := srv.Store.UpsertSSOUser(ctx, "sub-super", "boss@equal.in", "Boss", store.RoleSuperAdmin)
	op, _, _ := srv.Store.UpsertSSOUser(ctx, "sub-op", "op@equal.in", "Op", store.RoleOperator)
	superCtx := context.WithValue(ctx, ctxUser, super)
	opCtx := context.WithValue(ctx, ctxUser, op)

	if srv.voiceInboxEnabled(superCtx) {
		t.Fatal("inbox tools on without the admin-only server inbox")
	}
	srv.Inbox = inbox.NewServerService(srv.Store, srv.Log)
	if srv.voiceInboxEnabled(opCtx) || !srv.voiceInboxEnabled(superCtx) {
		t.Fatal("voiceInboxEnabled gate is wrong")
	}
	if got := srv.voiceInboxTool(opCtx, "inbox_summary", nil); got["error"] == nil {
		t.Fatalf("operator got inbox data: %v", got)
	}

	now := time.Now()
	seed := map[string][]store.InboxItem{
		"slack":     {{ID: "slack-1", Title: "Deploy blocked", Sender: "Ravi", Summary: "Prod deploy is blocked on review", Priority: "high", Status: store.InboxPending, SourceTime: now.Add(-2 * time.Hour)}},
		"outlook":   {{ID: "outlook-1", Title: "Invoice March", Sender: "Accounts", Summary: "Please approve the invoice", Priority: "low", Status: store.InboxPending, Read: true, SourceTime: now.Add(-time.Hour)}},
		"freshdesk": {{ID: "fd-1", Title: "Ticket #42 refund", Sender: "Meena", Summary: "Customer wants a refund", FullContent: strings.Repeat("refund details ", 300), Priority: "urgent", Status: store.InboxPending, SourceTime: now.Add(-3 * 24 * time.Hour)}},
	}
	for conn, items := range seed {
		if _, _, err := srv.Store.UpsertInboxItems(ctx, conn, items, false); err != nil {
			t.Fatal(err)
		}
	}

	sum := srv.voiceInboxTool(superCtx, "inbox_summary", nil)
	top, _ := sum["top"].([]map[string]any)
	if len(top) != 3 || top[0]["id"] != "fd-1" || top[1]["id"] != "slack-1" {
		t.Fatalf("summary top = %v", sum)
	}
	if sum["needsReply"] != 3 {
		t.Fatalf("needsReply = %v", sum["needsReply"])
	}

	res := srv.voiceInboxTool(superCtx, "inbox_search", map[string]any{"query": "ravi deploy"})
	hits, _ := res["results"].([]map[string]any)
	if len(hits) != 1 || hits[0]["sender"] != "Ravi" {
		t.Fatalf("search = %v", res)
	}

	read := srv.voiceInboxTool(superCtx, "inbox_read", map[string]any{"id": "fd-1"})
	body, _ := read["body"].(string)
	if read["subject"] != "Ticket #42 refund" || len([]rune(body)) > 1501 || !strings.HasPrefix(body, "refund details") {
		t.Fatalf("read = %v", read)
	}
	if got := srv.voiceInboxTool(superCtx, "inbox_read", map[string]any{"id": "nope"}); got["note"] == nil {
		t.Fatalf("missing id = %v", got)
	}
	if names := voiceInboxFunctions(); len(names) != 3 || names[0].Name != "inbox_summary" {
		t.Fatalf("functions = %v", names)
	}
}
