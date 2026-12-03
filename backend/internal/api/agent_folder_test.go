package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Where an agent starts when Dispatch picks the folder. The one rule that must never break: not "/", not a system
 * folder, not the whole home folder, not a place that holds secrets, however the request or the setting is made.
 */

func agentHome(t *testing.T) string {
	t.Helper()
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("DISPATCH_HOME", filepath.Join(home, "dispatch"))
	return filepath.Join(home, "dispatch")
}

func TestAgentFolderNeverRoot(t *testing.T) {
	srv, _, _ := localServer(t)
	home := agentHome(t)
	user := localUser()
	for _, bad := range []string{"/", "/etc", "/usr", "/System", "/Library", "/private", "/var", "/Applications"} {
		got, err := srv.agentFolder(context.Background(), user, bad, "Fix the thing")
		if err != nil {
			t.Fatalf("%q: %v", bad, err)
		}
		if got == bad || got == "/" {
			t.Fatalf("an agent was sent to %q", bad)
		}
		if !strings.HasPrefix(got, home) {
			t.Fatalf("%q: got %q, want a folder under the Dispatch home %q", bad, got, home)
		}
	}
	// Whole home folder and secret places are refused too.
	userHome, _ := os.UserHomeDir()
	for _, bad := range []string{userHome, filepath.Join(userHome, ".ssh"), filepath.Join(userHome, ".aws")} {
		got, _ := srv.agentFolder(context.Background(), user, bad, "x")
		if got == bad {
			t.Fatalf("an agent was sent to %q", bad)
		}
	}
}

func TestAgentFolderEmptyUsesDispatchHomeNotRoot(t *testing.T) {
	srv, _, _ := localServer(t)
	home := agentHome(t)
	got, err := srv.agentFolder(context.Background(), localUser(), "", "Reply to Usha")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "workspaces", "default-agent"); got != want {
		t.Fatalf("got %q, want the one default-agent folder %s", got, want)
	}
	// A second default agent runs in the same folder.
	if again, _ := srv.agentFolder(context.Background(), localUser(), "", "Something else"); again != got {
		t.Fatalf("a second default agent got %q, want the same folder %q", again, got)
	}
	if st, err := os.Stat(got); err != nil || !st.IsDir() {
		t.Fatalf("the folder was not created: %v", err)
	}
}

func TestAgentFolderHonoursAFitRequestAndTheSetting(t *testing.T) {
	srv, _, _ := localServer(t)
	agentHome(t)
	project, _ := filepath.EvalSymlinks(t.TempDir())
	got, _ := srv.agentFolder(context.Background(), localUser(), project, "x")
	if got != project {
		t.Fatalf("a fit folder the person named was not used: %q", got)
	}
	// The default location is used when nothing is named.
	if err := srv.Store.SetPreference(context.Background(), defaultAgentDirKey, `"`+project+`"`); err != nil {
		t.Fatal(err)
	}
	got, _ = srv.agentFolder(context.Background(), localUser(), "", "x")
	if got != project {
		t.Fatalf("the default location was ignored: %q", got)
	}
	// A default that is later unfit (set straight in the database) is not followed to "/".
	if err := srv.Store.SetPreference(context.Background(), defaultAgentDirKey, `"/"`); err != nil {
		t.Fatal(err)
	}
	got, _ = srv.agentFolder(context.Background(), localUser(), "", "x")
	if got == "/" || got == "" {
		t.Fatalf("a default of / was followed: %q", got)
	}
}

func TestAgentFolderConfinedAccountsKeepTheirWorkspace(t *testing.T) {
	srv, _, parent := localServer(t)
	agentHome(t)
	phone := localUser()
	phone.ViaPhone = true
	got, err := srv.agentFolder(context.Background(), phone, "", "x")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, parent) {
		t.Fatalf("a phone was given %q, outside its workspace %q", got, parent)
	}
	var account store.User = *localUser()
	account.ID = "someone-else"
	got, err = srv.agentFolder(context.Background(), &account, "", "x")
	if err != nil || !strings.HasPrefix(got, parent) {
		t.Fatalf("an account got %q (%v), want a folder under %q", got, err, parent)
	}
}

func locationCall(h http.Handler, method, body string) (int, map[string]any) {
	rec := do(h, method, "/api/v1/agents/location", "", body)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestAgentLocationAPI(t *testing.T) {
	_, h, _ := localServer(t)
	home := agentHome(t)

	code, out := locationCall(h, "GET", "")
	if code != 200 || out["editable"] != true || out["chosen"] != "" {
		t.Fatalf("initial: %d %v", code, out)
	}
	if out["home"] != home {
		t.Fatalf("home = %v, want %s", out["home"], home)
	}

	// Refused: the root, a missing folder.
	if code, _ = locationCall(h, "PUT", `{"dir":"/"}`); code != 400 {
		t.Fatalf("/ accepted as a default location: %d", code)
	}
	if code, _ = locationCall(h, "PUT", `{"dir":"/nonexistent/zzz"}`); code != 400 {
		t.Fatalf("a missing folder accepted: %d", code)
	}
	// Accepted, then cleared.
	project, _ := filepath.EvalSymlinks(t.TempDir())
	code, out = locationCall(h, "PUT", `{"dir":"`+project+`"}`)
	if code != 200 || out["chosen"] != project {
		t.Fatalf("set: %d %v", code, out)
	}
	code, out = locationCall(h, "GET", "")
	if out["chosen"] != project {
		t.Fatalf("not remembered: %v", out)
	}
	code, out = locationCall(h, "PUT", `{"dir":""}`)
	if code != 200 || out["chosen"] != "" {
		t.Fatalf("clear: %d %v", code, out)
	}
}

func TestAgentLocationCannotBeChangedFromAPhone(t *testing.T) {
	srv, _, _ := localServer(t)
	agentHome(t)
	phone := localUser()
	phone.ViaPhone = true
	req := httptest.NewRequest("PUT", "/api/v1/agents/location", strings.NewReader(`{"dir":"`+t.TempDir()+`"}`))
	req = req.WithContext(context.WithValue(req.Context(), ctxUser, phone))
	rec := httptest.NewRecorder()
	srv.handleAgentLocationSet(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("a phone changed where agents run: %d", rec.Code)
	}
}
