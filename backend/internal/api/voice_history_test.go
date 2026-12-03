package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func TestVoiceHistoryListsOwnSessionsAndSuperAdminSeesAll(t *testing.T) {
	srv, handler := newTestServer(t)
	ctx := context.Background()
	_, superToken, _ := srv.Store.UpsertSSOUser(ctx, "sub-super", "boss@equal.in", "Boss", store.RoleSuperAdmin)
	op, opToken, _ := srv.Store.UpsertSSOUser(ctx, "sub-op", "op@equal.in", "Op", store.RoleOperator)
	_ = srv.Store.LogVoiceAs(ctx, "s-op", op.ID, "user", "Hello, can you check my mails? and then tell me everything that came in from Ravi this week please", "en")
	_ = srv.Store.LogVoiceAs(ctx, "s-op", op.ID, "agent", "You have three new mails.", "")
	_ = srv.Store.LogVoiceAs(ctx, "s-other", "someone-else", "user", "Namaste", "te")

	get := func(path, token string, out any) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		handler.ServeHTTP(rec, req)
		if out != nil && rec.Code == http.StatusOK {
			_ = json.Unmarshal(rec.Body.Bytes(), out)
		}
		return rec.Code
	}
	var list struct {
		Sessions []store.VoiceSessionSummary `json:"sessions"`
	}
	if code := get("/api/v1/voice/history?limit=20", opToken, &list); code != http.StatusOK || len(list.Sessions) != 1 {
		t.Fatalf("operator list %d %+v", code, list)
	}
	got := list.Sessions[0]
	if got.Session != "s-op" || got.Turns != 1 || len([]rune(got.Preview)) > 80 || got.StartedAt == "" || got.LastAt == "" {
		t.Fatalf("summary = %+v", got)
	}
	var one struct {
		Session string                   `json:"session"`
		Turns   []store.VoiceHistoryTurn `json:"turns"`
	}
	if code := get("/api/v1/voice/history/s-op", opToken, &one); code != http.StatusOK || len(one.Turns) != 2 || one.Turns[0].Role != "user" || one.Turns[1].Role != "agent" {
		t.Fatalf("operator session %d %+v", code, one)
	}
	if code := get("/api/v1/voice/history/s-other", opToken, nil); code != http.StatusNotFound {
		t.Fatalf("foreign session = %d", code)
	}
	if code := get("/api/v1/voice/history/nope", superToken, nil); code != http.StatusNotFound {
		t.Fatalf("unknown session = %d", code)
	}
	list.Sessions = nil
	if code := get("/api/v1/voice/history", superToken, &list); code != http.StatusOK || len(list.Sessions) != 2 || list.Sessions[0].Session != "s-other" {
		t.Fatalf("super list %d %+v", code, list)
	}
}
