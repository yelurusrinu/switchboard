package api

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func defineGroup(t *testing.T, srv *Server, space, issue, body string) {
	t.Helper()
	if err := srv.Store.SetGroupDefinition(context.Background(), space, issue, body); err != nil {
		t.Fatal(err)
	}
}

// fakeDescriber says which group each mail goes to, by a word in its subject.
func fakeDescriber(asked *atomic.Int32, got *[]string) func(context.Context, mailText, []described) (string, string, error) {
	return func(_ context.Context, m mailText, c []described) (string, string, error) {
		asked.Add(1)
		for _, d := range c {
			sp, is := splitGroupKey(d.ID)
			if strings.Contains(m.Subject, "Kit") && is == "Onboarding" {
				return d.ID, "kit", nil
			}
			if strings.Contains(m.Subject, "UAN") && is == "UAN" {
				return d.ID, "uan", nil
			}
			_ = sp
		}
		if got != nil {
			*got = append(*got, m.Subject)
		}
		return "", "none", nil
	}
}

// A group's description files mail: one group or none, decided once, and a mail it files is kept there.
func TestGroupDescriptionFilesMail(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	var asked atomic.Int32
	groupDescriber = fakeDescriber(&asked, nil)
	t.Cleanup(func() {
		groupDescriber = func(ctx context.Context, m mailText, c []described) (string, string, error) {
			return matchDescribed(ctx, m, c, "group")
		}
	})
	defineGroup(t, srv, "HDFC", "Onboarding", "candidates who cannot submit the kit")
	defineGroup(t, srv, "HDFC", "UAN", "UAN or PF verification problems")
	putMail(t, srv, "k", "Kit stuck", "M <m@hdfc.bank.in>", "kit")
	putMail(t, srv, "u", "UAN help", "R <r@hdfc.bank.in>", "uan")
	putMail(t, srv, "l", "Lunch?", "A <a@x.in>", "lunch")
	n, err := srv.applyGroupDescriptions(ctx, allItems(srv), false)
	if err != nil || n != 2 {
		t.Fatalf("filed %d %v", n, err)
	}
	if f := spaceOf(srv, "k"); f == nil || f.Issue != "Onboarding" || !f.ByDesc || f.RuleID != "" || f.ByPerson {
		t.Fatalf("k: %+v", f)
	}
	if f := spaceOf(srv, "u"); f == nil || f.Issue != "UAN" || !f.ByDesc {
		t.Fatalf("u: %+v", f)
	}
	if spaceOf(srv, "l") != nil {
		t.Fatal("an unrelated mail was filed")
	}
	// 'none' is kept too, so the lunch mail is not asked about again; and nothing is asked twice.
	first := asked.Load()
	if first < 3 {
		t.Fatalf("asked %d times for 3 mails", first)
	}
	if m, ok := srv.Store.GroupDescMatchFor(ctx, "l"); !ok || m.Space != "" {
		t.Fatalf("none not kept: %+v %v", m, ok)
	}
	if n, _ := srv.applyGroupDescriptions(ctx, allItems(srv), false); n != 0 || asked.Load() != first {
		t.Fatalf("second pass filed %d, asked %d more", n, asked.Load()-first)
	}
}

// Order of authority: you > a filter > a description > the model's guess; and a description never overrides the
// first two, nor does the model's guess override it.
func TestAuthorityWithDescriptions(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	var asked atomic.Int32
	groupDescriber = fakeDescriber(&asked, nil)
	t.Cleanup(func() {
		groupDescriber = func(ctx context.Context, m mailText, c []described) (string, string, error) {
			return matchDescribed(ctx, m, c, "group")
		}
	})
	defineGroup(t, srv, "HDFC", "Onboarding", "kit problems")
	for _, id := range []string{"hand", "filter", "free", "guess"} {
		putMail(t, srv, id, "Kit "+id, "M <m@hdfc.bank.in>", "kit")
	}
	_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: "hand", Space: "Mine", ByPerson: true})
	_, _ = srv.Store.PutRuleFiling(ctx, "filter", "Rule", "Group", "r1")
	_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: "guess", Space: "Guess"})
	n, _ := srv.applyGroupDescriptions(ctx, allItems(srv), false)
	if n != 1 {
		t.Fatalf("filed %d, want only the free one", n)
	}
	if f := spaceOf(srv, "hand"); f.Space != "Mine" || !f.ByPerson {
		t.Fatalf("hand: %+v", f)
	}
	if f := spaceOf(srv, "filter"); f.Space != "Rule" || f.RuleID != "r1" {
		t.Fatalf("filter: %+v", f)
	}
	if f := spaceOf(srv, "free"); f.Space != "HDFC" || !f.ByDesc {
		t.Fatalf("free: %+v", f)
	}
	if f := spaceOf(srv, "guess"); f.Space != "Guess" {
		t.Fatalf("a model guess was re-read without being asked: %+v", f)
	}
	// A later model guess does not replace a description's filing.
	_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: "free", Space: "Model", Issue: "again"})
	if f := spaceOf(srv, "free"); f.Space != "HDFC" {
		t.Fatalf("a model guess replaced a description: %+v", f)
	}
	// A filter DOES replace a description (a filter is exact), and you can always move it.
	if ok, _ := srv.Store.PutRuleFiling(ctx, "free", "Rule", "Better", "r2"); !ok {
		t.Fatal("a filter could not replace a description's filing")
	}
	if f := spaceOf(srv, "free"); f.Space != "Rule" || f.ByDesc || f.RuleID != "r2" {
		t.Fatalf("filter over description: %+v", f)
	}
	_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: "free", Space: "Moved", ByPerson: true})
	if f := spaceOf(srv, "free"); f.Space != "Moved" || f.ByDesc || f.RuleID != "" {
		t.Fatalf("your move: %+v", f)
	}
	// A description never moves a filter's or your own filing, even when asked to re-read everything.
	_, _ = srv.applyGroupDescriptions(ctx, allItems(srv), true)
	if f := spaceOf(srv, "free"); f.Space != "Moved" {
		t.Fatalf("a description pulled back a mail you moved: %+v", f)
	}
	if f := spaceOf(srv, "filter"); f.Space != "Rule" {
		t.Fatalf("a description moved a filter's mail: %+v", f)
	}
}

// No description, no call. A failing matcher keeps nothing. AI off: never read. Capped per pass.
func TestGroupDescriptionCostRules(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	var asked atomic.Int32
	groupDescriber = func(context.Context, mailText, []described) (string, string, error) {
		asked.Add(1)
		return "", "none", nil
	}
	t.Cleanup(func() {
		groupDescriber = func(ctx context.Context, m mailText, c []described) (string, string, error) {
			return matchDescribed(ctx, m, c, "group")
		}
	})
	putMail(t, srv, "a", "Anything", "M <m@x.in>", "x")
	if n, _ := srv.applyGroupDescriptions(ctx, allItems(srv), false); n != 0 || asked.Load() != 0 {
		t.Fatalf("with no description it asked %d times", asked.Load())
	}
	defineGroup(t, srv, "HDFC", "", "hdfc things")
	// A failing matcher keeps nothing, so it is asked again next time.
	groupDescriber = func(context.Context, mailText, []described) (string, string, error) {
		asked.Add(1)
		return "", "", errors.New("down")
	}
	_, _ = srv.applyGroupDescriptions(ctx, allItems(srv), false)
	if _, found := srv.Store.GroupDescMatchFor(ctx, "a"); found {
		t.Fatal("a failed match was stored")
	}
	// Capped per pass.
	groupDescriber = func(context.Context, mailText, []described) (string, string, error) {
		asked.Add(1)
		return "", "none", nil
	}
	asked.Store(0)
	for i := 0; i < descMatchPerPass+10; i++ {
		putMail(t, srv, "m"+string(rune('A'+i/26))+string(rune('a'+i%26)), "Mail", "M <m@x.in>", "x")
	}
	_, _ = srv.applyGroupDescriptions(ctx, allItems(srv), false)
	if asked.Load() != descMatchPerPass {
		t.Fatalf("asked %d, the cap is %d", asked.Load(), descMatchPerPass)
	}
	// AI off for the account: never read.
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail"})
	_ = srv.Store.PutInboxSettings(ctx, "gmail", store.InboxSettings{NoAI: true})
	asked.Store(0)
	_, _ = srv.applyGroupDescriptions(ctx, allItems(srv), false)
	if asked.Load() != 0 {
		t.Fatalf("a no-AI account was read %d times", asked.Load())
	}
}

// In the filing pass: a mail a description files is not sent to the model; the rest still is.
func TestDescriptionFiledMailIsNotSentToTheModel(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	var asked atomic.Int32
	groupDescriber = fakeDescriber(&asked, nil)
	t.Cleanup(func() {
		groupDescriber = func(ctx context.Context, m mailText, c []described) (string, string, error) {
			return matchDescribed(ctx, m, c, "group")
		}
	})
	defineGroup(t, srv, "HDFC", "Onboarding", "kit problems")
	putMail(t, srv, "described", "Kit stuck", "M <m@hdfc.bank.in>", "kit")
	putMail(t, srv, "free", "Newsletter", "N <n@news.in>", "news")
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
	if calls.Load() != 1 || strings.Contains(prompt, "id: described") || !strings.Contains(prompt, "id: free") {
		t.Fatalf("calls %d; the filed mail was sent to the model: %v", calls.Load(), strings.Contains(prompt, "id: described"))
	}
	if f := spaceOf(srv, "described"); f == nil || f.Space != "HDFC" || !f.ByDesc {
		t.Fatalf("%+v", f)
	}
	if f := spaceOf(srv, "free"); f == nil || f.Space != "Other" || f.ByDesc {
		t.Fatalf("%+v", f)
	}
}
