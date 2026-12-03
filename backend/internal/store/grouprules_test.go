package store

import (
	"context"
	"testing"
)

func filingOf(t *testing.T, s *Store, id string) *InboxSpace {
	t.Helper()
	all, err := s.InboxSpacesAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return all[id]
}

// The store itself keeps the order of authority, whoever calls it: what the person moved can only be replaced by
// the person; what a rule filed can be replaced by the person or another rule, never by a model's guess; a
// model's guess can be replaced by a rule.
func TestFilingAuthorityIsKeptByTheStore(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	// A person's own move: nothing but the person replaces it.
	_ = s.PutInboxSpace(ctx, InboxSpace{ItemID: "p", Space: "Mine", ByPerson: true})
	if ok, _ := s.PutRuleFiling(ctx, "p", "Rule", "", "r1"); ok {
		t.Error("a rule reported replacing a person's move")
	}
	_ = s.PutInboxSpace(ctx, InboxSpace{ItemID: "p", Space: "Model"})
	if f := filingOf(t, s, "p"); f.Space != "Mine" || !f.ByPerson || f.RuleID != "" {
		t.Errorf("person's move replaced: %+v", f)
	}
	// A model's guess is replaced by a rule.
	_ = s.PutInboxSpace(ctx, InboxSpace{ItemID: "m", Space: "Guess"})
	if ok, _ := s.PutRuleFiling(ctx, "m", "Rule", "Sub", "r1"); !ok {
		t.Error("a rule could not replace a model's guess")
	}
	if f := filingOf(t, s, "m"); f.Space != "Rule" || f.Issue != "Sub" || f.RuleID != "r1" {
		t.Errorf("rule filing: %+v", f)
	}
	// A rule's filing is not replaced by a model's guess ...
	_ = s.PutInboxSpace(ctx, InboxSpace{ItemID: "m", Space: "Guess again"})
	if f := filingOf(t, s, "m"); f.Space != "Rule" || f.RuleID != "r1" {
		t.Errorf("a model replaced a rule: %+v", f)
	}
	// ... but it is by the person, which clears the marker.
	_ = s.PutInboxSpace(ctx, InboxSpace{ItemID: "m", Space: "Moved", ByPerson: true})
	if f := filingOf(t, s, "m"); f.Space != "Moved" || f.RuleID != "" || !f.ByPerson {
		t.Errorf("person's move over a rule: %+v", f)
	}
}

func TestGroupRuleStoreNeedsGroupAndFilterAndDeleteKeepsFilings(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	if _, err := s.SaveGroupRule(ctx, GroupRule{Space: "", Filter: "from:x"}); err == nil {
		t.Error("saved a rule with no group")
	}
	if _, err := s.SaveGroupRule(ctx, GroupRule{Space: "G", Filter: " "}); err == nil {
		t.Error("saved a rule with no filter")
	}
	r, err := s.SaveGroupRule(ctx, GroupRule{Space: "G", Issue: "I", Filter: "domain:x.in", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = s.PutRuleFiling(ctx, "a", "G", "I", r.ID)
	r.Filter, r.Enabled = "domain:y.in", false
	if _, err := s.SaveGroupRule(ctx, r); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GroupRules(ctx)
	if len(got) != 1 || got[0].Filter != "domain:y.in" || got[0].Enabled {
		t.Fatalf("%+v", got)
	}
	if err := s.DeleteGroupRule(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if f := filingOf(t, s, "a"); f == nil || f.Space != "G" || f.RuleID != "" {
		t.Fatalf("after delete: %+v", f)
	}
	if left, _ := s.GroupRules(ctx); len(left) != 0 {
		t.Fatal("not deleted")
	}
}

// The store keeps the whole order of authority itself, whoever calls it: you > a filter > a group description > the
// model's guess. A description replaces only a model's guess or nothing; a filter replaces a description.
func TestDescriptionFilingAuthorityIsKeptByTheStore(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	// Your own move: a description cannot replace it.
	_ = s.PutInboxSpace(ctx, InboxSpace{ItemID: "p", Space: "Mine", ByPerson: true})
	if ok, _ := s.PutDescFiling(ctx, "p", "Desc", ""); ok {
		t.Error("a description reported replacing your move")
	}
	if f := filingOf(t, s, "p"); f.Space != "Mine" || !f.ByPerson || f.ByDesc {
		t.Errorf("your move: %+v", f)
	}
	// A filter's filing: a description cannot replace it.
	_, _ = s.PutRuleFiling(ctx, "r", "Rule", "G", "r1")
	if ok, _ := s.PutDescFiling(ctx, "r", "Desc", ""); ok {
		t.Error("a description reported replacing a filter's filing")
	}
	if f := filingOf(t, s, "r"); f.Space != "Rule" || f.RuleID != "r1" || f.ByDesc {
		t.Errorf("filter's filing: %+v", f)
	}
	// A model's guess is replaced by a description, which is then not replaced by a guess.
	_ = s.PutInboxSpace(ctx, InboxSpace{ItemID: "m", Space: "Guess"})
	if ok, _ := s.PutDescFiling(ctx, "m", "Desc", "Sub"); !ok {
		t.Error("a description could not replace a guess")
	}
	if f := filingOf(t, s, "m"); f.Space != "Desc" || f.Issue != "Sub" || !f.ByDesc {
		t.Errorf("description filing: %+v", f)
	}
	_ = s.PutInboxSpace(ctx, InboxSpace{ItemID: "m", Space: "Guess again"})
	if f := filingOf(t, s, "m"); f.Space != "Desc" || !f.ByDesc {
		t.Errorf("a guess replaced a description: %+v", f)
	}
	// A filter replaces a description (and clears its marker); you replace anything.
	if ok, _ := s.PutRuleFiling(ctx, "m", "Rule", "Exact", "r2"); !ok {
		t.Error("a filter could not replace a description")
	}
	if f := filingOf(t, s, "m"); f.Space != "Rule" || f.ByDesc || f.RuleID != "r2" {
		t.Errorf("filter over description: %+v", f)
	}
	_ = s.PutInboxSpace(ctx, InboxSpace{ItemID: "m", Space: "Moved", ByPerson: true})
	if f := filingOf(t, s, "m"); f.Space != "Moved" || f.ByDesc || f.RuleID != "" || !f.ByPerson {
		t.Errorf("your move over a filter: %+v", f)
	}
	// Decisions are kept once.
	_ = s.PutGroupDescMatch(ctx, GroupDescMatch{ItemID: "d", Space: "A", Issue: "B", Reason: "first"})
	_ = s.PutGroupDescMatch(ctx, GroupDescMatch{ItemID: "d", Space: "Z", Reason: "second"})
	if m, ok := s.GroupDescMatchFor(ctx, "d"); !ok || m.Space != "A" || m.Issue != "B" || m.Reason != "first" {
		t.Errorf("a later decision overwrote the first: %+v", m)
	}
}
