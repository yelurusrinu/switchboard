package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func startLoopBody(t *testing.T, h http.Handler, rig *loopRig, body string) (int, store.Loop, string) {
	t.Helper()
	res := do(h, "POST", "/api/v1/loops", rig.tok, body)
	var l store.Loop
	_ = json.Unmarshal(res.Body.Bytes(), &l)
	return res.Code, l, res.Body.String()
}

// No folder is asked for: it comes from the agent a role already has, else from the project the work names.
func TestLoopNeedsNoFolder(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	ctx := context.Background()
	repo := t.TempDir()
	other := t.TempDir()
	var dirs []string
	srv.loopCreate = func(_ context.Context, dir, prompt string) (string, error) {
		dirs = append(dirs, dir)
		rig.created = append(rig.created, "n")
		return "s-new", nil
	}
	if _, err := srv.Store.UpsertProject(ctx, store.Project{ServerID: "local", Name: "other", Path: other}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Store.UpsertProject(ctx, store.Project{ServerID: "local", Name: "hub", Path: repo, Repository: "https://github.com/acme/hub"}); err != nil {
		t.Fatal(err)
	}
	roles := `"roles":[{"name":"Author","instruction":"a"},{"name":"Reviewer","instruction":"b"}]`

	// The work names a repository: the project of that repository is the folder.
	code, l, raw := startLoopBody(t, h, rig, `{"brief":"Review https://github.com/acme/hub/pull/9",`+roles+`}`)
	if code != http.StatusCreated || l.Workdir != repo || len(dirs) != 1 || dirs[0] != repo {
		t.Fatalf("by repository: %d %s dirs=%v", code, raw, dirs)
	}
	if l.Name == "" || !strings.HasPrefix(l.Name, "Review https://github.com/acme/hub") {
		t.Errorf("no name given: should come from the work, got %q", l.Name)
	}

	// Nothing to go on: the latest project, rather than a question.
	_, l2, _ := startLoopBody(t, h, rig, `{"brief":"Tidy the docs",`+roles+`}`)
	if l2.Workdir == "" {
		t.Fatalf("no folder was found: %+v", l2)
	}
}

func TestLoopWithNoProjectsAsksForAnAgentInstead(t *testing.T) {
	_, h, rig := newLoopRig(t)
	code, _, raw := startLoopBody(t, h, rig, `{"brief":"Tidy the docs","roles":[{"name":"A"},{"name":"B"}]}`)
	if code != http.StatusBadRequest || !strings.Contains(raw, "Pick an existing agent") {
		t.Fatalf("want a plain refusal, got %d %s", code, raw)
	}
}

// A role can be an agent the person already has: it is briefed where it is, not started again, and its folder is used.
func TestLoopUsesAnExistingAgentForARole(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	srv.loopSessionDir = func(_ context.Context, id string) (string, bool) {
		if id == "session_mine" {
			return "/work/mine", true
		}
		return "", false
	}
	body := `{"brief":"Fix the bug","roles":[{"name":"Author","instruction":"a","sessionId":"session_mine"},{"name":"Reviewer","instruction":"b"}]}`
	code, l, raw := startLoopBody(t, h, rig, body)
	if code != http.StatusCreated {
		t.Fatalf("%d %s", code, raw)
	}
	if l.Workdir != "/work/mine" || l.Roles[0].SessionID != "session_mine" {
		t.Fatalf("existing agent not used: %+v", l)
	}
	if len(rig.created) != 0 {
		t.Fatalf("a new session was started for a role that had one: %v", rig.created)
	}
	if got := rig.sent["session_mine"]; len(got) != 1 || !strings.Contains(got[0], "Fix the bug") || !strings.Contains(got[0], "VERDICT") {
		t.Fatalf("the agent was not briefed in its own conversation: %v", got)
	}

	// When its turn ends, the loop hands over to the second role (a new agent), as for any loop.
	rig.replies["session_mine"] = []string{"Done.\nVERDICT: handoff"}
	srv.loopTurnEnded(context.Background(), "session_mine")
	l = getLoop(t, h, rig, l.ID)
	if l.Turn != 1 || l.Roles[1].SessionID == "" {
		t.Fatalf("no hand-over: %+v", l)
	}
}

func TestLoopRefusesAnAgentThatIsGoneTwiceNamedOrBusy(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	srv.loopSessionDir = func(_ context.Context, id string) (string, bool) { return "/w", id != "session_gone" }
	mk := func(a, b string) string {
		return `{"brief":"x","workdir":"/w","roles":[{"name":"A","sessionId":"` + a + `"},{"name":"B","sessionId":"` + b + `"}]}`
	}
	if code, _, raw := startLoopBody(t, h, rig, mk("session_gone", "")); code != http.StatusBadRequest || !strings.Contains(raw, "not there") {
		t.Errorf("gone: %d %s", code, raw)
	}
	if code, _, raw := startLoopBody(t, h, rig, mk("session_x", "session_x")); code != http.StatusBadRequest || !strings.Contains(raw, "cannot take two roles") {
		t.Errorf("twice: %d %s", code, raw)
	}
	if code, _, raw := startLoopBody(t, h, rig, mk("session_x", "")); code != http.StatusCreated {
		t.Fatalf("first use: %d %s", code, raw)
	}
	if code, _, raw := startLoopBody(t, h, rig, mk("session_x", "")); code != http.StatusBadRequest || !strings.Contains(raw, "already in a loop") {
		t.Errorf("busy: %d %s", code, raw)
	}
}

// The list says which project each loop belongs to and which groups its agents are in, for grouping.
func TestLoopListSaysProjectAndGroups(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	ctx := context.Background()
	dir := t.TempDir()
	if _, err := srv.Store.UpsertProject(ctx, store.Project{ServerID: "local", Name: "hub", Path: dir}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir+"/sub", 0o755); err != nil {
		t.Fatal(err)
	}
	g, err := srv.Store.CreateGroup(ctx, "local", "IHub", nil)
	if err != nil {
		t.Fatal(err)
	}
	srv.loopSessionDir = func(context.Context, string) (string, bool) { return dir + "/sub", true }
	if err := srv.Store.AssignSession(ctx, "local", "session_in_group", g.ID, nil); err != nil {
		t.Fatal(err)
	}
	_, l, raw := startLoopBody(t, h, rig, `{"brief":"x","roles":[{"name":"A","sessionId":"session_in_group"},{"name":"B"}]}`)
	if l.ID == "" {
		t.Fatal(raw)
	}
	res := do(h, "GET", "/api/v1/loops", rig.tok, "")
	var out struct{ Loops []store.Loop }
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if len(out.Loops) != 1 || out.Loops[0].Project != "hub" || len(out.Loops[0].Groups) != 1 || out.Loops[0].Groups[0] != "IHub" {
		t.Fatalf("list lacks project or groups: %+v", out.Loops)
	}
}

// Sleep never tidies away an agent that is part of a loop still going, and lets go once it is over.
func TestSleepLeavesLoopAgentsAlone(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	ctx := context.Background()
	srv.loopSessionDir = func(context.Context, string) (string, bool) { return "/w", true }
	_, l, raw := startLoopBody(t, h, rig, `{"brief":"x","roles":[{"name":"A","sessionId":"session_loop_agent"},{"name":"B"}]}`)
	if l.ID == "" {
		t.Fatal(raw)
	}
	busy, _ := srv.Store.ActiveLoopSessions(ctx)
	if busy["session_loop_agent"] != l.ID {
		t.Fatalf("not reported busy: %v", busy)
	}
	do(h, "POST", "/api/v1/loops/"+l.ID+"/decide", rig.tok, `{"action":"stop"}`)
	if busy, _ = srv.Store.ActiveLoopSessions(ctx); len(busy) != 0 {
		t.Fatalf("a stopped loop still holds its agent: %v", busy)
	}
}
