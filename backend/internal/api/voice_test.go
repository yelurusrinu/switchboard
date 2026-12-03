package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func TestVoiceSearchFindsHindiCircularFromEnglishQuery(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	usePack(t, s, store.PackFactory)
	hits := s.searchKnowledge(ctx, "pump bearing temperature limit stop", "bearing garam hai")
	if len(hits) == 0 {
		t.Fatal("no hits")
	}
	var circ, manual = -1, -1
	for i, h := range hits {
		switch h.ID {
		case "DOC-SAFE-CIRC":
			circ = i
		case "DOC-P3-MAN":
			manual = i
		}
	}
	if circ < 0 || manual < 0 {
		t.Fatalf("want circular and manual in results, got %+v", hits)
	}
	if circ > manual {
		t.Fatalf("newer, more authoritative circular should rank above the 2023 manual: %+v", hits)
	}
	if hits[circ].Lang != "hi" {
		t.Fatalf("circular should keep its language, got %q", hits[circ].Lang)
	}
}

func TestVoiceActionChangesNothingUntilConfirmed(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	usePack(t, s, store.PackFactory)
	args, _ := json.Marshal(map[string]any{"kind": "update_inventory", "sku": "BRG-6205", "qty_change": -1})
	res := s.proposeAction(ctx, args)
	id, _ := res["action_id"].(string)
	if id == "" || !strings.Contains(res["readback"].(string), "BRG-6205") {
		t.Fatalf("bad proposal: %+v", res)
	}
	stock, _ := s.Store.FindStock(ctx, "BRG-6205")
	if stock[0].Qty != 4 {
		t.Fatalf("stock changed before confirm: %d", stock[0].Qty)
	}
	if out := s.runAction(ctx, id); out["status"] != "done" {
		t.Fatalf("confirm failed: %+v", out)
	}
	stock, _ = s.Store.FindStock(ctx, "BRG-6205")
	if stock[0].Qty != 3 {
		t.Fatalf("want 3 after confirm, got %d", stock[0].Qty)
	}
	if out := s.runAction(ctx, id); out["error"] == nil {
		t.Fatal("a confirmed action must not run twice")
	}
}

func TestVoiceWorkOrderCarriesEvidence(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	_ = s.Store.SetVoiceConfig(ctx, "approvals", "off")
	usePack(t, s, store.PackFactory)
	args, _ := json.Marshal(map[string]any{"kind": "create_work_order", "asset_id": "P-3", "title": "Replace bearing 6205", "priority": "high", "evidence_ids": []string{"DOC-SAFE-CIRC", "TKT-0987"}})
	id := s.proposeAction(ctx, args)["action_id"].(string)
	out := s.runAction(ctx, id)
	b, _ := json.Marshal(out["record"])
	if !strings.Contains(string(b), "DOC-SAFE-CIRC") || !strings.Contains(string(b), `"id":"WO-`) {
		t.Fatalf("work order should be a WO- record with evidence, got %s", b)
	}
}

func TestVoiceCapturedTipIsFoundByEnglishSearch(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	usePack(t, s, store.PackFactory)
	args, _ := json.Marshal(map[string]any{"kind": "capture_knowledge", "org": "plant", "lang": "hi-en", "title": "C-2 gearbox oil leak fix",
		"notes": "C-2 gearbox se oil leak ho to breather cap saaf karo, pressure ki wajah se seal se oil nikalta hai", "keywords_en": "conveyor c-2 gearbox oil leak breather cap clean seal"})
	id, _ := s.proposeAction(ctx, args)["action_id"].(string)
	if out := s.runAction(ctx, id); out["status"] != "done" {
		t.Fatalf("capture failed: %+v", out)
	}
	hits := s.searchKnowledge(ctx, "conveyor gearbox oil leak", "")
	if len(hits) == 0 || !strings.HasPrefix(hits[0].ID, "TIP-") {
		t.Fatalf("captured tip should rank first, got %+v", hits)
	}
}

func TestVoiceHandOffCreatesDispatchTaskAndReportListsIt(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	usePack(t, s, store.PackFactory)
	args, _ := json.Marshal(map[string]any{"kind": "hand_off_to_agent", "title": "Draft a P-3 bearing failure analysis", "notes": "Use TKT-0987 and the October circular", "evidence_ids": []string{"TKT-0987"}})
	id, _ := s.proposeAction(ctx, args)["action_id"].(string)
	out := s.runAction(ctx, id)
	if out["status"] != "done" {
		t.Fatalf("hand-off failed: %+v", out)
	}
	_ = s.Store.LogVoice(ctx, "t1", "user", "P-3 ka analysis bana do", "hi-en")
	md, err := s.shiftReport(ctx, time.Now().UTC().Format("2006-01-02"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Draft a P-3 bearing failure analysis", "TKT-0987", "P-3 ka analysis bana do", "**1** questions"} {
		if !strings.Contains(md, want) {
			t.Fatalf("report missing %q:\n%s", want, md)
		}
	}
}

func usePack(t *testing.T, s *Server, pack string) {
	t.Helper()
	if err := s.Store.SetVoicePack(context.Background(), pack); err != nil {
		t.Fatal(err)
	}
}

func rank(hits []hit, id string) int {
	for i, h := range hits {
		if h.ID == id {
			return i
		}
	}
	return -1
}

func TestVoiceSoftwarePackPrefersNewHindiPolicyAndFlipsFlagsOnlyOnConfirm(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	_ = s.Store.SetVoiceConfig(ctx, "approvals", "off")
	usePack(t, s, store.PackSoftware)
	hits := s.searchKnowledge(ctx, "payments error rate threshold declare incident severity", "payments ka error rate 1.6 hai")
	policy, runbook := rank(hits, "DOC-SEV-POLICY"), rank(hits, "DOC-RB-PAY")
	if policy < 0 || runbook < 0 || policy > runbook {
		t.Fatalf("the 2026 Hindi policy should outrank the 2025 runbook: %+v", hits)
	}
	args, _ := json.Marshal(map[string]any{"kind": "set_feature_flag", "flag": "checkout_v2", "rollout_percent": 0})
	res := s.proposeAction(ctx, args)
	if !strings.Contains(res["readback"].(string), "checkout_v2 off") {
		t.Fatalf("bad readback: %+v", res)
	}
	if f, _ := s.Store.FindStock(ctx, "checkout_v2"); f[0].Qty != 50 {
		t.Fatal("flag changed before confirm")
	}
	if out := s.runAction(ctx, res["action_id"].(string)); out["status"] != "done" {
		t.Fatalf("confirm failed: %+v", out)
	}
	if f, _ := s.Store.FindStock(ctx, "checkout_v2"); f[0].Qty != 0 {
		t.Fatalf("want flag at 0%%, got %d", f[0].Qty)
	}
	args, _ = json.Marshal(map[string]any{"kind": "open_incident", "severity": "SEV1", "service": "payments-api", "title": "Payments error rate above 1%"})
	out := s.runAction(ctx, s.proposeAction(ctx, args)["action_id"].(string))
	if rec, _ := out["record"].(store.FieldRecord); !strings.HasPrefix(rec.ID, "INC-") || rec.Org != "eng" || rec.Priority != "SEV1" {
		t.Fatalf("bad incident: %+v", out)
	}
}

func TestVoicePacksSwitchDataAndToolsButKeepCapturedTips(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	usePack(t, s, store.PackFactory)
	if _, err := s.Store.CaptureKnowledge(ctx, "plant", "C-2 tip", "en", "clean the breather", "conveyor breather", "test"); err != nil {
		t.Fatal(err)
	}
	usePack(t, s, store.PackFieldService)
	hits := s.searchKnowledge(ctx, "warranty gas top-up free charge", "")
	if newer, older := rank(hits, "DOC-WARRANTY"), rank(hits, "DOC-WARRANTY-OLD"); newer < 0 || newer > older {
		t.Fatalf("2026 Hindi warranty policy should outrank the 2025 FAQ: %+v", hits)
	}
	if st, _ := s.Store.FindStock(ctx, "BRG-6205"); len(st) != 0 {
		t.Fatal("factory stock leaked into the field-service pack")
	}
	if tips, _ := s.Store.CapturedDocs(ctx); len(tips) != 0 {
		t.Fatalf("a factory tip leaked into field service: %d", len(tips))
	}
	usePack(t, s, store.PackFactory)
	if tips, _ := s.Store.CapturedDocs(ctx); len(tips) != 1 {
		t.Fatalf("captured tips must survive a pack switch, got %d", len(tips))
	}
	usePack(t, s, store.PackFieldService)
	names := func(pack string) string {
		var n []string
		for _, f := range voiceFunctions(pack) {
			n = append(n, f.Name)
		}
		return strings.Join(n, ",")
	}
	if got := names(store.PackSoftware); !strings.Contains(got, "check_service") || strings.Contains(got, "check_stock") {
		t.Errorf("software tools: %s", got)
	}
	if got := names(store.PackFactory); !strings.Contains(got, "check_stock") || strings.Contains(got, "find_customer") {
		t.Errorf("factory tools: %s", got)
	}
	if !strings.Contains(voiceSystemPrompt(store.PackFieldService), "field service") {
		t.Error("field service prompt should describe field service")
	}
}

func TestVoiceSpotsRecurringProblemsInEveryPack(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	for pack, key := range map[string]string{store.PackSoftware: "payments-api", store.PackFactory: "P-3", store.PackFieldService: "E4"} {
		usePack(t, s, pack)
		br, err := s.Store.Briefing(ctx)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, r := range br.Recurring {
			if r.Key == key && r.Count >= 2 {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: want %s flagged as recurring, got %+v", pack, key, br.Recurring)
		}
	}
	usePack(t, s, store.PackSoftware)
	if block := s.contextBlock(ctx, store.Person{}); !strings.Contains(block, "payments-api is degraded") || !strings.Contains(block, "Recurring: payments-api") {
		t.Errorf("session context should carry the live state and the pattern:\n%s", block)
	}
}

func TestVoiceLearnsFromConfirmedAndCancelledActions(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	usePack(t, s, store.PackFactory)
	base := s.searchKnowledge(ctx, "pump bearing lockout before maintenance", "")
	before := map[string]float64{}
	for _, h := range base {
		before[h.ID] = h.Score
	}
	for i := 0; i < 3; i++ {
		args, _ := json.Marshal(map[string]any{"kind": "create_work_order", "asset_id": "P-3", "title": "Lock out P-3 before bearing work", "notes": "Applied LOTO at MCC", "evidence_ids": []string{"DOC-LOTO"}})
		s.runActionAs(ctx, s.proposeAction(ctx, args)["action_id"].(string), "Ravi Kumar")
	}
	args, _ := json.Marshal(map[string]any{"kind": "create_work_order", "asset_id": "P-3", "title": "Run P-3 hotter", "evidence_ids": []string{"DOC-P3-MAN"}})
	s.cancelAction(ctx, s.proposeAction(ctx, args)["action_id"].(string))

	after := map[string]float64{}
	var learned *hit
	for _, h := range s.searchKnowledge(ctx, "pump bearing lockout before maintenance", "") {
		after[h.ID] = h.Score
		if strings.HasPrefix(h.ID, "LRN-") && learned == nil {
			h := h
			learned = &h
		}
	}
	if after["DOC-LOTO"] <= before["DOC-LOTO"] {
		t.Errorf("a source behind confirmed actions should rank higher: %v -> %v", before["DOC-LOTO"], after["DOC-LOTO"])
	}
	if b, a := before["DOC-P3-MAN"], after["DOC-P3-MAN"]; b > 0 && a >= b {
		t.Errorf("a source behind a cancelled action should rank lower: %v -> %v", b, a)
	}
	if learned == nil || !strings.Contains(learned.Snippet, "Ravi Kumar") {
		t.Errorf("a confirmed action should become searchable knowledge naming who did it, got %+v", learned)
	}
}

func TestVoiceRemembersEachPerson(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	usePack(t, s, store.PackSoftware)
	rohan, ok := s.Store.PersonByID(ctx, "rohan")
	if !ok {
		t.Fatal("software pack should seed Rohan")
	}
	s.learnPerson(ctx, rohan.ID, "payments-api ka error rate phir badh gaya, checkout_v2 off karun?", "hi-en")
	s.learnPerson(ctx, rohan.ID, "payments-api pool waits kitne hain", "hi-en")
	_ = s.Store.LogVoiceAs(ctx, "s1", rohan.ID, "user", "payments-api pool waits kitne hain", "hi-en")
	pr, _ := s.Store.Profile(ctx, rohan.ID)
	if len(pr.Topics) == 0 || pr.Topics[0].Key != "payments-api" || pr.Topics[0].Count != 2 {
		t.Fatalf("want payments-api as Rohan's top topic, got %+v", pr.Topics)
	}
	block := s.contextBlock(ctx, rohan)
	for _, want := range []string{"Rohan Mehta", "On-call SRE", "Hinglish", "Often asks about: payments-api", "pool waits kitne hain"} {
		if !strings.Contains(block, want) {
			t.Errorf("context missing %q:\n%s", want, block)
		}
	}
}

func TestVoiceGoldenQuestionsFindTheRightSourceInEveryPack(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	for _, pack := range []string{store.PackSoftware, store.PackFactory, store.PackFieldService} {
		usePack(t, s, pack)
		sum := s.runEval(ctx)
		for _, r := range sum.Results {
			if r.Rank != 1 {
				t.Errorf("%s: %q should find %s first, got rank %d (top %s)", pack, r.Original, r.Expect, r.Rank, r.Top)
			}
		}
		t.Logf("%s: top1 %d/%d, cross-language top1 %d/%d", pack, sum.Top1, sum.Total, sum.CrossTop1, sum.CrossLang)
	}
}

func TestVoiceContextGraphConnectsPeopleThingsSourcesAndActions(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	_ = s.Store.SetVoiceConfig(ctx, "approvals", "off")
	usePack(t, s, store.PackSoftware)
	args, _ := json.Marshal(map[string]any{"kind": "open_incident", "severity": "SEV1", "service": "payments-api", "title": "Payments error rate above 1%", "evidence_ids": []string{"DOC-SEV-POLICY"}})
	s.runActionAs(ctx, s.proposeAction(ctx, args)["action_id"].(string), "Rohan Mehta")
	g, err := s.buildContextGraph(ctx)
	if err != nil {
		t.Fatal(err)
	}
	has := func(a, b, kind string) bool {
		for _, e := range g.Edges {
			if e.Source == a && e.Target == b && e.Kind == kind {
				return true
			}
		}
		return false
	}
	for _, c := range [][3]string{
		{"person:rohan", "asset:payments-api", "works on"},
		{"doc:DOC-SEV-POLICY", "asset:payments-api", "describes"},
		{"doc:DOC-SEV-POLICY", "doc:DOC-RB-PAY", "supersedes"},
		{"rec:INC-0231", "asset:payments-api", "about"},
		{"item:checkout_v2", "asset:payments-api", "part of"},
		{"doc:DOC-WHO", "person:neha", "lists expert"},
	} {
		if !has(c[0], c[1], c[2]) {
			t.Errorf("missing edge %s -%s-> %s", c[0], c[2], c[1])
		}
	}
	var act string
	for _, n := range g.Nodes {
		if n.Type == "action" {
			act = n.ID
		}
		if n.ID == "asset:payments-api" && n.Recurring < 3 {
			t.Errorf("payments-api should carry its recurrence count, got %d", n.Recurring)
		}
	}
	if act == "" || !has(act, "doc:DOC-SEV-POLICY", "based on") {
		t.Errorf("the confirmed action should link to the source it was based on")
	}
}
