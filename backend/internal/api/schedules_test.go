package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func TestSchedulesRunWhenDueAndSkipLongMissedRuns(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.LocalTrust = true
	handler := srv.Routes(nil)
	dir, _ := os.MkdirTemp("", "sched-")
	defer os.RemoveAll(dir)
	var ran []string
	old := scheduleRunner
	scheduleRunner = func(_ *Server, _ context.Context, sc *store.Schedule, _ time.Time) (string, error) {
		ran = append(ran, sc.Name)
		if sc.Name == "Broken" {
			return "", errors.New("HTTP 400: That folder is not available.")
		}
		return "session_run_1", nil
	}
	defer func() { scheduleRunner = old }()
	res := do(handler, "POST", "/api/v1/schedules", "", `{"name":"Morning alerts","prompt":"Summarise overnight alerts","workingDir":"`+dir+`","days":[0,1,2,3,4,5,6],"atTime":"09:00","enabled":true}`)
	if res.Code != http.StatusOK {
		t.Fatalf("create: %d %s", res.Code, res.Body.String())
	}
	var sc store.Schedule
	_ = json.Unmarshal(res.Body.Bytes(), &sc)
	if sc.NextRunAt == nil || sc.NextRunAt.In(scheduleLocation).Format("15:04") != "09:00" {
		t.Fatalf("next run: %+v", sc.NextRunAt)
	}
	// Not due yet: nothing runs.
	srv.RunDueSchedules(context.Background(), sc.NextRunAt.Add(-time.Minute))
	if len(ran) != 0 {
		t.Fatalf("ran early: %v", ran)
	}
	// Due (woke 10 minutes late): runs once, next moves to tomorrow.
	srv.RunDueSchedules(context.Background(), sc.NextRunAt.Add(10*time.Minute))
	srv.RunDueSchedules(context.Background(), sc.NextRunAt.Add(11*time.Minute))
	if len(ran) != 1 {
		t.Fatalf("runs: %v", ran)
	}
	got, _ := srv.Store.ScheduleByID(context.Background(), sc.ID)
	if got.Runs != 1 || got.LastSession != "session_run_1" || got.LastError != "" || !got.NextRunAt.After(*sc.NextRunAt) {
		t.Fatalf("after run: %+v", got)
	}
	// Missed by hours (the Mac was off): skipped, and it says so.
	late := got.NextRunAt.Add(3 * time.Hour)
	srv.RunDueSchedules(context.Background(), late)
	got, _ = srv.Store.ScheduleByID(context.Background(), sc.ID)
	if len(ran) != 1 || !strings.Contains(got.LastError, "Skipped") || !got.NextRunAt.After(late) {
		t.Fatalf("missed run: ran=%v %+v", ran, got)
	}
	// Run now; a failure is recorded and reported.
	bad := do(handler, "POST", "/api/v1/schedules", "", `{"name":"Broken","prompt":"x","workingDir":"`+dir+`","everyMinutes":60,"enabled":true}`)
	var b store.Schedule
	_ = json.Unmarshal(bad.Body.Bytes(), &b)
	if r := do(handler, "POST", "/api/v1/schedules/"+b.ID+"/run", "", ``); r.Code != http.StatusBadGateway || !strings.Contains(r.Body.String(), "not available") {
		t.Fatalf("run now: %d %s", r.Code, r.Body.String())
	}
	// Validation.
	if r := do(handler, "POST", "/api/v1/schedules", "", `{"name":"x","prompt":"y","workingDir":"/tmp","everyMinutes":5}`); r.Code != http.StatusBadRequest {
		t.Errorf("5-minute interval accepted: %d", r.Code)
	}
	if r := do(handler, "DELETE", "/api/v1/schedules/"+b.ID, "", ``); r.Code != http.StatusOK {
		t.Errorf("delete: %d", r.Code)
	}
	var list struct{ Items []store.Schedule }
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/schedules", "", "").Body.Bytes(), &list)
	if len(list.Items) != 1 {
		t.Errorf("list: %+v", list.Items)
	}
}

func TestSchedulesAreDesktopOnly(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	if r := do(handler, "GET", "/api/v1/schedules", token, ""); r.Code != http.StatusNotFound {
		t.Errorf("shared server: %d", r.Code)
	}
}
