package api

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/insights"
)

func writeWorkSession(t *testing.T, jc, id, dir, first string, mtime time.Time) {
	t.Helper()
	msgs := []map[string]any{{"role": "user", "content": []map[string]any{{"type": "text", "text": "<system-reminder>ctx</system-reminder>"}, {"type": "text", "text": first}}}}
	for i := 0; i < 8; i++ {
		role := "assistant"
		if i%2 == 1 {
			role = "user"
		}
		msgs = append(msgs, map[string]any{"role": role, "content": []map[string]any{{"type": "text", "text": strings.Repeat("work on it ", 200)}}})
	}
	body, _ := json.Marshal(map[string]any{"id": id, "working_dir": dir, "messages": msgs})
	p := filepath.Join(jc, "sessions", id+".json")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, body, 0o644)
	_ = os.Chtimes(p, mtime, mtime)
}

func TestSkillMinerFindsHabitsQueuesAndOnlyInstallsOnApproval(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	srv, _ := newTestServer(t)
	jc := filepath.Join(home, ".jcode")
	srv.InsightsRoot = &insights.Root{Dir: jc, Home: home}
	ctx := context.Background()
	now := time.Now()
	day := func(n int) time.Time { return now.Add(-time.Duration(n) * 24 * time.Hour) }

	// A real habit: the same job, three times, on three days.
	for i, d := range []int{1, 3, 5} {
		writeWorkSession(t, jc, "session_hab"+string(rune('a'+i)), "/Users/x/idg", "Clear the HDFC onboarding follow-up emails: read each thread, check the candidate status, draft a reply for review (mail from a.b@hdfc.bank.in, RH504301)", day(d))
	}
	// The same words, all on one day: not a habit.
	for i := 0; i < 3; i++ {
		writeWorkSession(t, jc, "session_one"+string(rune('a'+i)), "/Users/x/app", "Implement ONE task from the plan: build the notes feature carefully and test everything", day(2))
	}
	// Pet one-shot and test folders are never read.
	for i := 0; i < 3; i++ {
		writeWorkSession(t, jc, "session_pet"+string(rune('a'+i)), AssistantDir(), "Clear the HDFC onboarding follow-up emails: read each thread, check the candidate status, draft a reply for review", day(i+1))
		writeWorkSession(t, jc, "session_tst"+string(rune('a'+i)), "/private/tmp/x", "Count slowly from 1 to 40 writing each number on its own line", day(i+1))
	}

	var asked []string
	skillDrafter = func(_ context.Context, h habit) (string, string, string, bool, error) {
		for _, m := range h.members {
			asked = append(asked, m.id)
		}
		return "Clear HDFC follow-ups", "Clear onboarding follow-up emails. Use when mail from the client asks for status. Contact ana@hdfc.bank.in.", "# Clear follow-ups\n\n1. Read the thread.\n2. Check status for RH504301.\n3. Draft a reply for review.", true, nil
	}
	t.Cleanup(func() { skillDrafter = draftSkillWithModel })

	added, err := srv.MineSkills(ctx, now)
	if err != nil || len(added) != 1 {
		t.Fatalf("mine: %v %+v", err, added)
	}
	for _, id := range asked {
		if !strings.HasPrefix(id, "session_hab") {
			t.Errorf("the model was shown %s, which is not a habit", id)
		}
	}
	c := added[0]
	if c.Sessions != 3 || c.Days != 3 || c.Name != "clear-hdfc-follow-ups" {
		t.Errorf("candidate: %+v", c)
	}
	if strings.Contains(c.Description+c.Body, "ana@hdfc") || strings.Contains(c.Body, "RH504301") {
		t.Errorf("an email or id reached the draft: %q %q", c.Description, c.Body)
	}
	for _, ex := range c.Examples {
		if strings.Contains(ex, "a.b@hdfc") || strings.Contains(ex, "RH504301") {
			t.Errorf("an example shows private values: %q", ex)
		}
	}
	// Nothing installed yet.
	if _, err := os.Stat(filepath.Join(home, ".jcode", "skills", "clear-hdfc-follow-ups")); err == nil {
		t.Fatal("a skill was installed before approval")
	}
	// The same habit is not drafted twice.
	asked = nil
	if again, _ := srv.MineSkills(ctx, now); len(again) != 0 || len(asked) != 0 {
		t.Errorf("the same habit came back: %+v asked=%v", again, asked)
	}
	// Approve writes the file with frontmatter; doing it twice is refused.
	got, err := srv.ApproveSkill(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(got.Path)
	if !strings.HasPrefix(string(raw), "---\nname: clear-hdfc-follow-ups\ndescription: \"") || !strings.Contains(string(raw), "Draft a reply for review") {
		t.Errorf("SKILL.md: %s", raw)
	}
	if _, err := srv.ApproveSkill(ctx, c.ID); err == nil {
		t.Error("approving twice should be refused")
	}
	found := false
	for _, sk := range (insights.Root{Dir: jc, Home: home}).Skills("") {
		found = found || sk.Name == "clear-hdfc-follow-ups"
	}
	if !found {
		t.Error("jcode's skill discovery does not see the new skill")
	}
}

func TestSkillMinerRejectionNotAskedAgainAndNeverOverwrites(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	srv, _ := newTestServer(t)
	jc := filepath.Join(home, ".jcode")
	srv.InsightsRoot = &insights.Root{Dir: jc, Home: home}
	ctx := context.Background()
	now := time.Now()
	for i, d := range []int{1, 3, 5} {
		writeWorkSession(t, jc, "session_h"+string(rune('a'+i)), "/Users/x/p", "Reconcile the weekly billing export against the ledger and list the differences found", now.Add(-time.Duration(d)*24*time.Hour))
	}
	calls := 0
	skillDrafter = func(context.Context, habit) (string, string, string, bool, error) {
		calls++
		return "billing-reconcile", "Reconcile the billing export.", "# Reconcile\n\n1. Export.\n2. Compare.", true, nil
	}
	t.Cleanup(func() { skillDrafter = draftSkillWithModel })
	added, _ := srv.MineSkills(ctx, now)
	if len(added) != 1 {
		t.Fatal("no draft")
	}
	if err := srv.RejectSkill(ctx, added[0].ID); err != nil {
		t.Fatal(err)
	}
	if again, _ := srv.MineSkills(ctx, now); len(again) != 0 || calls != 1 {
		t.Errorf("a rejected habit was offered again (calls %d)", calls)
	}

	// An existing skill of that name is never overwritten.
	dir := filepath.Join(home, ".jcode", "skills", "other")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("mine"), 0o644)
	srv.saveSkillQueue(ctx, []SkillCandidate{{ID: "skill_x", Name: "other", Description: "d", Body: "b", State: "pending"}})
	if _, err := srv.ApproveSkill(ctx, "skill_x"); err == nil {
		t.Error("overwrote an existing skill")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "SKILL.md")); string(b) != "mine" {
		t.Error("the existing skill changed")
	}
}

func TestSkillMinerKeepsNotASkillAndFailuresRetry(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	srv, _ := newTestServer(t)
	jc := filepath.Join(home, ".jcode")
	srv.InsightsRoot = &insights.Root{Dir: jc, Home: home}
	ctx := context.Background()
	now := time.Now()
	for i, d := range []int{1, 3, 5} {
		writeWorkSession(t, jc, "session_n"+string(rune('a'+i)), "/Users/x/p", "Compose the quarterly newsletter draft from the product changelog entries", now.Add(-time.Duration(d)*24*time.Hour))
	}
	fail := true
	skillDrafter = func(context.Context, habit) (string, string, string, bool, error) {
		if fail {
			return "", "", "", false, errors.New("model down")
		}
		return "", "", "", false, nil // "not a skill"
	}
	t.Cleanup(func() { skillDrafter = draftSkillWithModel })
	if a, _ := srv.MineSkills(ctx, now); len(a) != 0 {
		t.Fatal("a failed call produced a draft")
	}
	if len(srv.loadSkillQueue(ctx)) != 0 {
		t.Fatal("a failed call was recorded, so it would never be retried")
	}
	fail = false
	_, _ = srv.MineSkills(ctx, now)
	q := srv.loadSkillQueue(ctx)
	if len(q) != 1 || q[0].State != "notskill" {
		t.Fatalf("expected one notskill record: %+v", q)
	}
	if skillsPending(q) != 0 {
		t.Error("a not-a-skill habit reached the review list")
	}
}

func skillsPending(q []SkillCandidate) int {
	n := 0
	for _, c := range q {
		if c.State == "pending" {
			n++
		}
	}
	return n
}
