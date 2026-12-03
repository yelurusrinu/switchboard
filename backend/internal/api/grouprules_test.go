package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func putMail(t *testing.T, srv *Server, id, title, from, body string) {
	t.Helper()
	_, _, err := srv.Store.UpsertInboxItems(context.Background(), "gmail", []store.InboxItem{{ID: id, Title: title, Sender: from, ExternalID: "e-" + id, SourceTime: time.Now(),
		FullContent: "--- d ---\nFrom: " + from + "\nTo: me@x.in\n\n" + body}}, false)
	if err != nil {
		t.Fatal(err)
	}
}

func spaceOf(srv *Server, id string) *store.InboxSpace {
	all, _ := srv.Store.InboxSpacesAll(context.Background())
	return all[id]
}

func saveRule(t *testing.T, srv *Server, space, issue, filter string) store.GroupRule {
	t.Helper()
	r, err := srv.Store.SaveGroupRule(context.Background(), store.GroupRule{Space: space, Issue: issue, Filter: filter, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	return r
}

func allItems(srv *Server) []*store.InboxItem {
	items, _ := srv.Store.InboxItems(context.Background())
	return items
}

// A rule files mail by sender domain, subject and body, ANDed inside the rule; the first rule that matches wins;
// several rules into one group are an "or".
func TestGroupRulesFileMailInCode(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	putMail(t, srv, "kit", "Kit not submitting RH1", "Mamta <m@hdfc.bank.in>", "the pre-offer kit fails")
	putMail(t, srv, "uan", "UAN help", "Ravi <r@hdfc.bank.in>", "UAN not active")
	putMail(t, srv, "evil", "Kit not submitting", "x <x@hdfc.bank.in.evil.com>", "the pre-offer kit fails")
	putMail(t, srv, "other", "Lunch", "Asha <a@friend.in>", "lunch friday")
	saveRule(t, srv, "HDFC", "Onboarding", "domain:hdfc.bank.in subject:kit")
	saveRule(t, srv, "HDFC", "UAN", "domain:hdfc.bank.in body:uan")
	saveRule(t, srv, "HDFC", "Anything", "domain:hdfc.bank.in") // only reached by what the first two missed
	n, err := srv.applyGroupRules(ctx, allItems(srv), false)
	if err != nil || n != 2 {
		t.Fatalf("filed %d %v", n, err)
	}
	if f := spaceOf(srv, "kit"); f == nil || f.Space != "HDFC" || f.Issue != "Onboarding" || f.RuleID == "" {
		t.Fatalf("kit: %+v", f)
	}
	if f := spaceOf(srv, "uan"); f == nil || f.Issue != "UAN" {
		t.Fatalf("uan: %+v", f)
	}
	if spaceOf(srv, "evil") != nil || spaceOf(srv, "other") != nil {
		t.Fatal("a lookalike domain or an unrelated mail was filed")
	}
	// Counted per rule.
	rules, _ := srv.Store.GroupRules(ctx)
	if rules[0].Applied != 1 || rules[1].Applied != 1 || rules[2].Applied != 0 {
		t.Fatalf("applied: %+v", rules)
	}
	// Running again changes nothing.
	if n, _ := srv.applyGroupRules(ctx, allItems(srv), false); n != 0 {
		t.Fatalf("second run filed %d", n)
	}
}

// Order of authority: what you moved yourself > a rule > the model's guess.
func TestAuthorityOrderMoveThenRuleThenModel(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	putMail(t, srv, "a", "Kit a", "M <m@hdfc.bank.in>", "kit")
	putMail(t, srv, "b", "Kit b", "M <m@hdfc.bank.in>", "kit")
	putMail(t, srv, "c", "Kit c", "M <m@hdfc.bank.in>", "kit")
	_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: "a", Space: "Mine", Issue: "By hand", ByPerson: true}) // you moved it
	_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: "b", Space: "Guess", Issue: ""})                       // the model's guess
	saveRule(t, srv, "HDFC", "Onboarding", "domain:hdfc.bank.in")
	// New mail only: a model-filed mail is left alone without withExisting.
	if n, _ := srv.applyGroupRules(ctx, allItems(srv), false); n != 1 {
		t.Fatalf("new mail only filed %d", n)
	}
	if f := spaceOf(srv, "c"); f == nil || f.Space != "HDFC" {
		t.Fatalf("c: %+v", f)
	}
	if f := spaceOf(srv, "b"); f.Space != "Guess" {
		t.Fatalf("b was re-filed without being asked: %+v", f)
	}
	// Applying to existing mail re-files the model's guess, never the person's own move.
	if n, _ := srv.applyGroupRules(ctx, allItems(srv), true); n != 1 {
		t.Fatalf("with existing filed %d", n)
	}
	if f := spaceOf(srv, "b"); f.Space != "HDFC" || f.RuleID == "" {
		t.Fatalf("b: %+v", f)
	}
	if f := spaceOf(srv, "a"); f.Space != "Mine" || !f.ByPerson {
		t.Fatalf("your own move was overridden: %+v", f)
	}
	// A later model guess does not replace a rule's filing; moving it by hand does, and clears the marker.
	_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: "c", Space: "Model", Issue: "again"})
	if f := spaceOf(srv, "c"); f.Space != "HDFC" {
		t.Fatalf("a model guess replaced a rule: %+v", f)
	}
	_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: "c", Space: "Elsewhere", ByPerson: true})
	if f := spaceOf(srv, "c"); f.Space != "Elsewhere" || f.RuleID != "" {
		t.Fatalf("your move did not win: %+v", f)
	}
	// And the rule does not pull it back.
	_, _ = srv.applyGroupRules(ctx, allItems(srv), true)
	if f := spaceOf(srv, "c"); f.Space != "Elsewhere" {
		t.Fatalf("a rule pulled back a mail you moved: %+v", f)
	}
}

// A mail a rule files is never sent to the model to be filed; the rest still is.
func TestRuleFiledMailIsNotSentToTheModel(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	putMail(t, srv, "ruled", "Kit stuck", "M <m@hdfc.bank.in>", "kit")
	putMail(t, srv, "free", "Newsletter", "N <n@news.in>", "news")
	saveRule(t, srv, "HDFC", "", "domain:hdfc.bank.in")
	var prompt string
	var calls atomic.Int32
	runAssistant = func(_ context.Context, _, p string) (assistantRun, error) {
		calls.Add(1)
		prompt = p
		return assistantRun{Text: `[{"id":"free","space":"Other","issue":""}]`}, nil
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	if _, err := srv.fileSpaces(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || strings.Contains(prompt, "id: ruled") || !strings.Contains(prompt, "id: free") {
		t.Fatalf("calls %d, prompt has ruled: %v", calls.Load(), strings.Contains(prompt, "id: ruled"))
	}
	if f := spaceOf(srv, "ruled"); f == nil || f.Space != "HDFC" || f.RuleID == "" {
		t.Fatalf("%+v", f)
	}
	if f := spaceOf(srv, "free"); f == nil || f.Space != "Other" {
		t.Fatalf("%+v", f)
	}
}

// Preview writes nothing, says what would change, and flags mail you filed yourself.
func TestGroupRulePreviewWritesNothing(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	putMail(t, srv, "a", "Kit a", "M <m@hdfc.bank.in>", "kit")
	putMail(t, srv, "b", "Kit b", "M <m@hdfc.bank.in>", "kit")
	putMail(t, srv, "c", "Other", "O <o@other.in>", "x")
	_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: "b", Space: "Mine", ByPerson: true})
	h := srv.Routes(nil)
	tok := adminToken(t, srv)
	res := do(h, "POST", "/api/v1/inbox/group-rules/preview", tok, `{"space":"HDFC","issue":"","filter":"domain:hdfc.bank.in"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	var got struct {
		Total       int               `json:"total"`
		WouldChange int               `json:"wouldChange"`
		Rows        []groupPreviewRow `json:"rows"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &got)
	if got.Total != 2 || got.WouldChange != 1 {
		t.Fatalf("%+v", got)
	}
	for _, r := range got.Rows {
		if r.ID == "b" && (!r.ByYou || r.Changes) {
			t.Fatalf("your own filing would move: %+v", r)
		}
	}
	if spaceOf(srv, "a") != nil {
		t.Fatal("the preview filed something")
	}
	if rules, _ := srv.Store.GroupRules(ctx); len(rules) != 0 {
		t.Fatal("the preview saved a rule")
	}
	if res := do(h, "POST", "/api/v1/inbox/group-rules/preview", tok, `{"space":"HDFC","filter":"  "}`); !strings.Contains(res.Body.String(), `"empty":true`) {
		t.Fatalf("empty filter: %s", res.Body.String())
	}
}

// The routes: a rule needs a group and a real filter; applyNow files existing mail; delete keeps what it filed.
func TestGroupRuleRoutes(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	putMail(t, srv, "a", "Kit a", "M <m@hdfc.bank.in>", "kit")
	h := srv.Routes(nil)
	tok := adminToken(t, srv)
	for _, bad := range []string{`{"space":"","filter":"domain:x.in","enabled":true}`, `{"space":"HDFC","filter":"","enabled":true}`, `{"space":"No group","filter":"domain:x.in","enabled":true}`, `{"space":"HDFC","filter":"   ","enabled":true}`} {
		if res := do(h, "PUT", "/api/v1/inbox/group-rules", tok, bad); res.Code != http.StatusBadRequest {
			t.Errorf("%s -> %d", bad, res.Code)
		}
	}
	res := do(h, "PUT", "/api/v1/inbox/group-rules", tok, `{"space":"HDFC","issue":"Onboarding","filter":"domain:hdfc.bank.in","enabled":true,"applyNow":true}`)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"filed":1`) {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if f := spaceOf(srv, "a"); f == nil || f.Issue != "Onboarding" {
		t.Fatalf("%+v", f)
	}
	var list struct{ Rules []store.GroupRule }
	_ = json.Unmarshal(do(h, "GET", "/api/v1/inbox/group-rules", tok, "").Body.Bytes(), &list)
	if len(list.Rules) != 1 || list.Rules[0].Applied != 1 {
		t.Fatalf("%+v", list.Rules)
	}
	// A paused rule files nothing.
	list.Rules[0].Enabled = false
	b, _ := json.Marshal(list.Rules[0])
	do(h, "PUT", "/api/v1/inbox/group-rules", tok, string(b))
	putMail(t, srv, "b", "Kit b", "M <m@hdfc.bank.in>", "kit")
	if n, _ := srv.applyGroupRules(ctx, allItems(srv), false); n != 0 {
		t.Fatalf("a paused rule filed %d", n)
	}
	// Deleting the rule leaves the mail where it is, no longer marked as a rule's.
	if res := do(h, "DELETE", "/api/v1/inbox/group-rules/"+list.Rules[0].ID, tok, ""); res.Code != http.StatusOK {
		t.Fatal(res.Code)
	}
	if f := spaceOf(srv, "a"); f == nil || f.Issue != "Onboarding" || f.RuleID != "" {
		t.Fatalf("%+v", f)
	}
}

// A move plus the reason proposes filters: the sender's domain (or address for a generic mailbox), and words from
// what you said that really are in the mail. Each is measured on today's Inbox, nothing is saved.
func TestMoveProposesMeasuredFilters(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	for _, id := range []string{"k1", "k2", "k3"} {
		putMail(t, srv, id, "Pre-offer kit stuck "+id, "Mamta <m@hdfc.bank.in>", "the pre-offer kit fails to submit")
	}
	putMail(t, srv, "u1", "UAN help", "Ravi <r@hdfc.bank.in>", "UAN not active")
	putMail(t, srv, "g1", "Hello", "Asha <asha@gmail.com>", "hi")
	putMail(t, srv, "g2", "Again", "Asha <asha@gmail.com>", "hi again")
	for _, id := range []string{"k2", "k3"} {
		_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: id, Space: "HDFC", Issue: "Onboarding"})
	}
	_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: "u1", Space: "HDFC", Issue: "UAN", ByPerson: true})
	it, _ := srv.Store.InboxItem(ctx, "k1")
	got := srv.proposeFilters(ctx, it, "HDFC", "Onboarding", "it is a kit problem from their HR")
	have := map[string]FilterProposal{}
	for _, p := range got {
		have[p.Filter] = p
	}
	d, ok := have["domain:hdfc.bank.in"]
	if !ok || d.Matches != 4 || d.InGroup != 2 || d.WouldMove != 1 {
		t.Fatalf("domain: %+v (all: %+v)", d, got)
	}
	// u1 was filed by hand into another group: it counts as a match but is never one a rule would move.
	k, ok := have["word:kit"]
	if !ok || k.Matches != 3 || k.InGroup != 2 || k.WouldMove != 1 {
		t.Fatalf("word: %+v (all: %+v)", k, got)
	}
	// A word you said that is NOT in the mail ("problem"/"HR") does not become a filter.
	for f := range have {
		if strings.Contains(f, "problem") || strings.Contains(f, "their") || strings.Contains(f, ":hr") {
			t.Errorf("a word not in the mail became a filter: %s", f)
		}
	}
	// Best first: the more precise one leads.
	if got[0].Filter != "word:kit" {
		t.Errorf("order: %+v", got)
	}
	// A generic mailbox proposes the address, never the whole provider.
	for _, id := range []string{"g1", "g2"} {
		_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: id, Space: "Friends"})
	}
	g, _ := srv.Store.InboxItem(ctx, "g1")
	gp := srv.proposeFilters(ctx, g, "Friends", "", "my friend")
	if len(gp) == 0 || gp[0].Filter != "from:asha@gmail.com" {
		t.Fatalf("generic: %+v", gp)
	}
	for _, p := range gp {
		if strings.Contains(p.Filter, "domain:gmail.com") {
			t.Fatal("proposed filing all of gmail.com")
		}
	}
	// Nothing was saved by proposing.
	if rules, _ := srv.Store.GroupRules(ctx); len(rules) != 0 {
		t.Fatalf("saved %d rules", len(rules))
	}
}

// The lesson route still saves the lesson and now also returns the proposals; a mail that is gone gives none.
func TestLessonRouteReturnsProposals(t *testing.T) {
	srv, _ := mcpTestServer(t)
	putMail(t, srv, "a", "Kit a", "M <m@hdfc.bank.in>", "kit")
	putMail(t, srv, "b", "Kit b", "M <m@hdfc.bank.in>", "kit")
	for _, id := range []string{"a", "b"} {
		_ = srv.Store.PutInboxSpace(context.Background(), store.InboxSpace{ItemID: id, Space: "HDFC", Issue: "Onboarding"})
	}
	h := srv.Routes(nil)
	tok := adminToken(t, srv)
	res := do(h, "POST", "/api/v1/inbox/group-notes/lesson", tok, `{"itemId":"a","space":"HDFC","issue":"Onboarding","why":"kit problems"}`)
	var got struct {
		Saved     bool             `json:"saved"`
		Proposals []FilterProposal `json:"proposals"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &got)
	if res.Code != http.StatusOK || !got.Saved || len(got.Proposals) == 0 {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	res = do(h, "POST", "/api/v1/inbox/group-notes/lesson", tok, `{"itemId":"gone","space":"HDFC","why":"kit problems"}`)
	_ = json.Unmarshal(res.Body.Bytes(), &got)
	if res.Code != http.StatusOK || len(got.Proposals) != 0 {
		t.Fatalf("gone mail: %d %s", res.Code, res.Body.String())
	}
}

// A short word you said is proposed as a WHOLE word: "pan" must not file every mail about a "company".
func TestProposedWordsAreWholeWords(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	putMail(t, srv, "p1", "Wrong PAN number RH1", "A <a@hdfc.bank.in>", "pan fix")
	putMail(t, srv, "p2", "Wrong PAN number RH2", "A <a@hdfc.bank.in>", "pan fix")
	for _, id := range []string{"p1", "p2"} {
		_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: id, Space: "HDFC", Issue: "PAN"})
	}
	for _, id := range []string{"c1", "c2", "c3", "c4"} {
		putMail(t, srv, id, "Change of company name "+id, "B <b@elsewhere.in>", "company details")
	}
	it, _ := srv.Store.InboxItem(ctx, "p1")
	got := srv.proposeFilters(ctx, it, "HDFC", "PAN", "it is a PAN problem")
	for _, p := range got {
		if p.Filter == "word:pan" && p.Matches != 2 {
			t.Fatalf("word:pan caught %d mails, want the 2 PAN ones, not the company ones: %+v", p.Matches, p)
		}
		if strings.HasPrefix(p.Filter, "subject:pan") || strings.HasPrefix(p.Filter, "body:pan") {
			t.Fatalf("proposed a substring filter for a short word: %s", p.Filter)
		}
	}
	found := false
	for _, p := range got {
		found = found || p.Filter == "word:pan"
	}
	if !found {
		t.Fatalf("word:pan not proposed: %+v", got)
	}
}

// A filter that mostly catches mail from OTHER groups (a whole company's domain against one sub-group) is not
// offered: one tap would send everything new there. A narrow one is.
func TestBroadFiltersAreNotOffered(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	// 1 mail just moved into HDFC > Kit; 9 others from the same domain sit in other groups.
	putMail(t, srv, "moved", "Kit stuck", "M <m@hdfc.bank.in>", "kit")
	_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: "moved", Space: "HDFC", Issue: "Kit", ByPerson: true})
	for i := 0; i < 9; i++ {
		id := "o" + string(rune('a'+i))
		putMail(t, srv, id, "Other topic "+id, "M <m@hdfc.bank.in>", "something else")
		_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: id, Space: "HDFC", Issue: "Other " + id})
	}
	it, _ := srv.Store.InboxItem(ctx, "moved")
	for _, p := range srv.proposeFilters(ctx, it, "HDFC", "Kit", "kit") {
		if p.Filter == "domain:hdfc.bank.in" {
			t.Fatalf("a filter that is 10%% in the group was offered: %+v", p)
		}
	}
	// Add enough kit mails and the domain becomes specific enough to be worth offering.
	for i := 0; i < 8; i++ {
		id := "k" + string(rune('a'+i))
		putMail(t, srv, id, "Kit again "+id, "M <m@hdfc.bank.in>", "kit")
		_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: id, Space: "HDFC", Issue: "Kit"})
	}
	found := false
	for _, p := range srv.proposeFilters(ctx, it, "HDFC", "Kit", "kit") {
		found = found || p.Filter == "domain:hdfc.bank.in"
	}
	if !found {
		t.Fatal("a filter that is about half in the group was not offered")
	}
}
