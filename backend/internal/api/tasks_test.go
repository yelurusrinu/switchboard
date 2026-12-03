package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

type taskReply struct {
	Items []struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		Status    string `json:"status"`
		SessionID string `json:"sessionId"`
		NeedsYou  bool   `json:"needsYou"`
	} `json:"items"`
	Counts map[string]int `json:"counts"`
}

func listTasks(t *testing.T, handler http.Handler, token, query string) taskReply {
	t.Helper()
	res := do(handler, "GET", "/api/v1/tasks"+query, token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("list tasks: %d %s", res.Code, res.Body.String())
	}
	var out taskReply
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	return out
}

/**
 * Tasks follow their session's visibility: someone who cannot see a session
 * cannot list, add to, or close its tasks, and gets 404 rather than 403.
 */
func TestTasksFollowSessionVisibility(t *testing.T) {
	srv, handler := newTestServer(t)
	alice := developerToken(t, srv, "alice")
	bob := developerToken(t, srv, "bob")
	aliceUser := userForToken(t, srv, alice)
	ctx := context.Background()
	if err := srv.Store.SetSessionOwner(ctx, "local", "s-alice", aliceUser.ID, ""); err != nil {
		t.Fatal(err)
	}

	res := do(handler, "POST", "/api/v1/tasks", alice, `{"sessionId":"s-alice","title":"deploy to stage"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("alice could not add a task: %d %s", res.Code, res.Body.String())
	}
	var created struct{ ID string }
	_ = json.Unmarshal(res.Body.Bytes(), &created)

	if got := listTasks(t, handler, alice, ""); len(got.Items) != 1 || !got.Items[0].NeedsYou {
		t.Fatalf("alice's open task not listed as needs-you: %+v", got)
	}
	if got := listTasks(t, handler, bob, ""); len(got.Items) != 0 {
		t.Fatalf("bob sees alice's task: %+v", got)
	}
	if res := do(handler, "POST", "/api/v1/tasks", bob, `{"sessionId":"s-alice","title":"x"}`); res.Code != http.StatusNotFound {
		t.Errorf("bob added to alice's session: %d", res.Code)
	}
	if res := do(handler, "PATCH", "/api/v1/tasks/"+created.ID, bob, `{"status":"done"}`); res.Code != http.StatusNotFound {
		t.Errorf("bob completed alice's task: %d", res.Code)
	}

	// Alice completes it: gone from the default (open) list, present under done.
	if res := do(handler, "PATCH", "/api/v1/tasks/"+created.ID, alice, `{"status":"done"}`); res.Code != http.StatusOK {
		t.Fatalf("complete: %d", res.Code)
	}
	if got := listTasks(t, handler, alice, ""); len(got.Items) != 0 {
		t.Errorf("completed task still in open list: %+v", got.Items)
	}
	if got := listTasks(t, handler, alice, "?status=done"); len(got.Items) != 1 {
		t.Errorf("completed task not under done: %+v", got.Items)
	}
}

// Closing a task the agent listed tells the agent on its next message, once.
func TestClosedTaskIsAnnouncedToTheAgentOnce(t *testing.T) {
	srv, _ := newTestServer(t)
	ctx := context.Background()
	_ = srv.Store.SyncTasks(ctx, "s1", "p", store.TaskSourcePlan, []store.SourceTask{{Key: "1", Title: "write the migration", State: "pending"}}, true)
	all, _ := srv.Store.Tasks(ctx, nil)
	_, _ = srv.Store.SetTaskUserState(ctx, all[0].ID, store.TaskUserClosed, "u")

	first := srv.withClosedTaskNote(ctx, "s1", "carry on")
	if !strings.Contains(first, "write the migration") || !strings.Contains(first, "closed") || !strings.HasSuffix(first, "carry on") {
		t.Fatalf("note missing or malformed: %q", first)
	}
	if second := srv.withClosedTaskNote(ctx, "s1", "next"); second != "next" {
		t.Fatalf("announced twice: %q", second)
	}
}

// A message that never reached the agent must not use up the note: undo puts
// the tasks back, and the next message carries them.
func TestClosedTaskNoteSurvivesAFailedSend(t *testing.T) {
	srv, _ := newTestServer(t)
	ctx := context.Background()
	_ = srv.Store.SyncTasks(ctx, "s1", "p", store.TaskSourcePlan, []store.SourceTask{{Key: "1", Title: "write the migration", State: "pending"}}, true)
	all, _ := srv.Store.Tasks(ctx, nil)
	_, _ = srv.Store.SetTaskUserState(ctx, all[0].ID, store.TaskUserDone, "u")

	failed, undo := srv.closedTaskNote(ctx, "s1", "try")
	if !strings.Contains(failed, "write the migration: completed") {
		t.Fatalf("note missing: %q", failed)
	}
	undo() // the send failed

	retried := srv.withClosedTaskNote(ctx, "s1", "again")
	if !strings.Contains(retried, "write the migration: completed") {
		t.Fatalf("note lost after a failed send: %q", retried)
	}
	if next := srv.withClosedTaskNote(ctx, "s1", "then"); next != "then" {
		t.Fatalf("note repeated after a delivered send: %q", next)
	}
}

// The agent is on it: the list shows it among open work, and a person cannot
// complete or close it until the turn ends.
func TestInProgressTaskIsListedAndLocked(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	ctx := context.Background()
	_ = srv.Store.SyncTasks(ctx, "s1", "p", store.TaskSourcePlan, []store.SourceTask{{Key: "1", Title: "Wire it", State: "in_progress"}}, false)

	list := listTasks(t, handler, token, "")
	if len(list.Items) != 1 || list.Items[0].Status != "in_progress" || list.Counts["open"] != 1 {
		t.Fatalf("default list should include the running task: %+v", list)
	}
	var res *httptest.ResponseRecorder
	for _, status := range []string{"done", "closed"} {
		res = do(handler, "PATCH", "/api/v1/tasks/"+list.Items[0].ID, token, `{"status":"`+status+`"}`)
		if res.Code != http.StatusConflict {
			t.Fatalf("%s on a running task: %d %s", status, res.Code, res.Body.String())
		}
	}
}

// The session's live state decides whether an in-progress item is really
// being worked on, whatever the todo file's age suggests.
func TestLiveStateSettlesInProgress(t *testing.T) {
	srv, _ := newTestServer(t)
	ctx := context.Background()
	items := []store.SourceTask{{Key: "1", Title: "Wire it", State: "in_progress"}}
	// The file has sat long enough to look idle: the store alone says open.
	_ = srv.Store.SyncTasks(ctx, "s1", "p", store.TaskSourcePlan, items, true)
	all, _ := srv.Store.Tasks(ctx, nil)
	task := all[0]
	if task.Status != store.TaskOpen {
		t.Fatalf("store guess: %s", task.Status)
	}
	applyLiveState(task, true, true) // but the session is running
	if task.Status != store.TaskInProgress || task.NeedsYou {
		t.Fatalf("running session: %+v", task)
	}
	applyLiveState(task, true, false) // and now it has stopped
	if task.Status != store.TaskOpen || !task.NeedsYou {
		t.Fatalf("idle session: %+v", task)
	}
	before := task.Status
	applyLiveState(task, false, false) // unknown: leave the guess alone
	if task.Status != before {
		t.Fatalf("unknown state changed the task")
	}
}

// An archived session's tasks leave the task lists and the Needs-you badge,
// come back when it is restored, and still show in its own panel.
func TestArchivedSessionTasksAreHidden(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	ctx := context.Background()
	for _, id := range []string{"live", "filed"} {
		_ = srv.Store.SyncTasks(ctx, id, "p", store.TaskSourcePlan, []store.SourceTask{{Key: "1", Title: "Task of " + id, State: "pending"}}, false)
	}
	hidden := true
	if _, err := srv.Store.UpdateSessionMetadata(ctx, "local", "filed", store.MetadataPatch{Hidden: &hidden}); err != nil {
		t.Fatal(err)
	}

	list := listTasks(t, handler, token, "?status=all")
	if len(list.Items) != 1 || list.Items[0].SessionID != "live" {
		t.Fatalf("archived session's task still listed: %+v", list.Items)
	}
	if list.Counts["open"] != 1 {
		t.Errorf("counts include the archived session: %+v", list.Counts)
	}
	if own := listTasks(t, handler, token, "?session=filed&status=all"); len(own.Items) != 1 {
		t.Errorf("the session's own panel should still show its task: %+v", own.Items)
	}

	hidden = false
	_, _ = srv.Store.UpdateSessionMetadata(ctx, "local", "filed", store.MetadataPatch{Hidden: &hidden})
	if again := listTasks(t, handler, token, "?status=all"); len(again.Items) != 2 {
		t.Errorf("restoring should bring the task back: %+v", again.Items)
	}
}

// The assistant's "add a task" files it on your own list, which only you see.
func TestPersonalTaskList(t *testing.T) {
	srv, _ := newTestServer(t)
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	res := do(handler, "POST", "/api/v1/tasks", token, `{"sessionId":"me","title":"Call Priya about SSO"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", res.Code, res.Body.String())
	}
	var task struct {
		ID, SessionID, Project string
	}
	_ = json.Unmarshal(res.Body.Bytes(), &task)
	if !strings.HasPrefix(task.SessionID, "me:") || task.Project != "My tasks" {
		t.Fatalf("filed as %+v", task)
	}
	list := do(handler, "GET", "/api/v1/tasks?status=open", token, "")
	if !strings.Contains(list.Body.String(), "Call Priya about SSO") || !strings.Contains(list.Body.String(), `"sessionTitle":"My tasks"`) {
		t.Fatalf("list: %s", list.Body.String())
	}
	if r := do(handler, "PATCH", "/api/v1/tasks/"+task.ID, token, `{"status":"done"}`); r.Code != http.StatusOK {
		t.Fatalf("complete: %d %s", r.Code, r.Body.String())
	}
}
