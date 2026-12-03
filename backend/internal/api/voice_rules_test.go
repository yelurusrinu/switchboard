package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func TestHighPriorityWorkWaitsForAnApprover(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	usePack(t, s, store.PackFactory)
	raw, _ := json.Marshal(map[string]any{"kind": "create_work_order", "asset_id": "P-3", "priority": "high", "title": "Replace bearing 6205"})
	id := s.proposeAction(ctx, raw)["action_id"].(string)
	before, _ := s.Store.FieldStateAll(ctx)

	out := s.runActionAs(ctx, id, "Ravi Kumar")
	if out["status"] != "awaiting_approval" || out["approver"] != "Suresh Patil" {
		t.Fatalf("a technician's high-priority order should wait for Suresh: %+v", out)
	}
	if mid, _ := s.Store.FieldStateAll(ctx); len(mid.WorkOrders) != len(before.WorkOrders) {
		t.Fatal("nothing may be written before approval")
	}
	waiting, _ := s.Store.AwaitingApproval(ctx, "suresh")
	if len(waiting) != 1 || waiting[0].Requester != "ravi" {
		t.Fatalf("Suresh should see it waiting: %+v", waiting)
	}
	msgs, _ := s.Store.OrgMessages(ctx)
	if last := msgs[len(msgs)-1]; last.To != "suresh" || !strings.Contains(last.Text, "Approval needed") {
		t.Fatalf("Suresh should get a message: %+v", last)
	}
	if res := s.decideAction(ctx, id, "ravi", true); res["error"] == nil {
		t.Fatal("the requester cannot approve their own action")
	}
	if res := s.decideAction(ctx, id, "suresh", true); res["status"] != "done" {
		t.Fatalf("approval should write it: %+v", res)
	}
	if after, _ := s.Store.FieldStateAll(ctx); len(after.WorkOrders) != len(before.WorkOrders)+1 {
		t.Fatal("work order not written after approval")
	}

	low, _ := json.Marshal(map[string]any{"kind": "create_work_order", "asset_id": "C-2", "priority": "low", "title": "Clean breather"})
	if out := s.runActionAs(ctx, s.proposeAction(ctx, low)["action_id"].(string), "Ravi Kumar"); out["status"] != "done" {
		t.Fatalf("low-priority work needs no approval: %+v", out)
	}
	raw2, _ := json.Marshal(map[string]any{"kind": "create_work_order", "asset_id": "M-7", "priority": "high", "title": "Motor overheating"})
	id2 := s.proposeAction(ctx, raw2)["action_id"].(string)
	s.runActionAs(ctx, id2, "Murugan S")
	if res := s.decideAction(ctx, id2, "meena", false); res["status"] != "rejected" {
		t.Fatalf("reject: %+v", res)
	}
}

func TestUploadedDocBecomesSearchableAndOwnedByAUnit(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	usePack(t, s, store.PackFactory)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("title", "Circular 19/2026: compressor K-1 oil pressure")
	_ = mw.WriteField("kind", "circular")
	_ = mw.WriteField("unit", "fa-maint")
	_ = mw.WriteField("date", "2026-11-30")
	_ = mw.WriteField("keywords_en", "compressor k-1 oil pressure trip 2.5 bar")
	fw, _ := mw.CreateFormFile("file", "k1.md")
	_, _ = fw.Write([]byte("कंप्रेसर K-1: तेल का दबाव 2.5 bar से नीचे जाए तो मशीन बंद करें।"))
	mw.Close()
	req := httptest.NewRequest("POST", "/api/v1/voice/docs", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	s.handleDocUpload(rec, req)
	if rec.Code != 200 {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	var d store.FieldDoc
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	if !strings.HasPrefix(d.ID, "UP-") || d.Lang != "hi" || d.Authority != 3 {
		t.Fatalf("doc = %+v", d)
	}
	if hits := s.searchKnowledge(ctx, "compressor oil pressure low what to do", ""); rank(hits, d.ID) != 0 {
		t.Fatalf("an English question should find the Hindi upload first: %+v", hits)
	}
	nodes, _ := s.buildOrgTree(ctx)
	found := false
	for _, n := range nodes {
		for _, doc := range n.Docs {
			if n.ID == "fa-maint" && doc.ID == d.ID {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("the upload should sit under Maintenance in the org tree")
	}
	if err := s.Store.DeleteUploadedDoc(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.DeleteUploadedDoc(ctx, "DOC-P3-MAN"); err == nil {
		t.Fatal("seeded documents must not be deletable")
	}
}
