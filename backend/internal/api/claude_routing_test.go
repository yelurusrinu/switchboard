package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/claudecode"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * The shared session routes must recognise a Claude Code id.
 *
 * A Claude Code session is reached through the same /sessions/{id} paths as a
 * jcode one, because the session page is the same page. Each of those handlers
 * therefore has to notice the runtime and delegate.
 *
 * This regression is specifically about *when* it delegates. handleSendMessage
 * decoded the JSON body first and delegated afterwards, but a request body is a
 * stream that can only be read once, so the delegate re-decoded a drained
 * reader, failed with "EOF", and the browser showed "The request body is not
 * valid." for every message typed into a Claude Code session. The session
 * opened and displayed its history, then refused to talk.
 */
func TestSharedRoutesDelegateClaudeSessions(t *testing.T) {
	server, handler := newTestServer(t)
	user, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}

	// A session this Manager knows about, without running the real CLI: the
	// routing decision is about the id, not about the subprocess.
	const id = "10288738-2a2f-4ecd-aed3-8f9b6b82b67a"
	server.claude().Adopt(id, t.TempDir(), time.Now(), false)
	/**
	 * Owned by the caller, because sessions are private now.
	 *
	 * Adopting a session makes the runtime aware of it and records nothing
	 * about who it belongs to, so without this every route below answers 404
	 * — correctly. This test is about which handler the request reaches, and
	 * an unowned session never reaches one.
	 */
	if err := server.Store.SetSessionOwner(t.Context(), "local", id, user.ID, ""); err != nil {
		t.Fatal(err)
	}

	t.Run("message reaches the claude handler with its body intact", func(t *testing.T) {
		res := do(handler, "POST", "/api/v1/sessions/"+id+"/message", token, `{"content":"say hi"}`)
		// The turn itself may fail in a test environment, and that is fine: what
		// must not happen is a 400 about the body, which is the bug. Anything
		// else means the content arrived and was understood.
		if res.Code == http.StatusBadRequest {
			t.Errorf("send = 400 (%s); the body was consumed before delegating", res.Body.String())
		}
	})

	t.Run("an empty message is still rejected on its merits", func(t *testing.T) {
		res := do(handler, "POST", "/api/v1/sessions/"+id+"/message", token, `{"content":"   "}`)
		if res.Code != http.StatusBadRequest {
			t.Errorf("empty send = %d, want 400: delegating must not skip validation", res.Code)
		}
	})

	t.Run("history comes from the claude transcript, not jcode", func(t *testing.T) {
		// Without delegation this reaches s.Sessions, which is nil here, so a
		// non-500 also proves it never went down the jcode path.
		res := do(handler, "GET", "/api/v1/sessions/"+id+"/history", token, "")
		if res.Code != http.StatusOK {
			t.Errorf("history = %d, body %s", res.Code, res.Body.String())
		}
	})

	t.Run("open answers from the claude snapshot", func(t *testing.T) {
		res := do(handler, "POST", "/api/v1/sessions/"+id+"/open", token, "")
		if res.Code != http.StatusOK {
			t.Errorf("open = %d, body %s", res.Code, res.Body.String())
		}
	})

	t.Run("interrupt goes to the subprocess", func(t *testing.T) {
		// Nothing is running, so a refusal is the honest answer; a 500 from the
		// jcode path is not.
		res := do(handler, "POST", "/api/v1/sessions/"+id+"/interrupt", token, "")
		if res.Code == http.StatusInternalServerError {
			t.Errorf("interrupt = 500, body %s", res.Body.String())
		}
	})
}

/**
 * Model selection, over HTTP, for a Claude Code session.
 *
 * Picking a model in the UI did nothing at all: both /models and /model went
 * straight to jcode, which does not know the id, and Claude Code had no notion
 * of a model to begin with. This drives the same routes the picker calls.
 */
func TestClaudeModelSelectionOverHTTP(t *testing.T) {
	server, handler := newTestServer(t)
	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}

	const id = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	server.claude().Adopt(id, t.TempDir(), time.Now(), false)

	res := do(handler, "GET", "/api/v1/sessions/"+id+"/models", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("models = %d, body %s", res.Code, res.Body.String())
	}
	var listed struct {
		Models  []string `json:"models"`
		Current string   `json:"current"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &listed); err != nil {
		t.Fatalf("models body: %v", err)
	}
	// A list of names, the same shape the jcode route returns, because one
	// picker renders both.
	if len(listed.Models) == 0 {
		t.Error("the picker was offered nothing to choose from")
	}
	if listed.Current != "" {
		t.Errorf("current = %q, want empty: no model has been chosen yet", listed.Current)
	}

	res = do(handler, "POST", "/api/v1/sessions/"+id+"/model", token, `{"model":"haiku"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("set model = %d, body %s", res.Code, res.Body.String())
	}
	// The reply is the snapshot, as the jcode route's is, so the caller can
	// update its cache from one response rather than refetching.
	var snapshot struct {
		Model   string `json:"model"`
		Runtime string `json:"runtime"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &snapshot); err != nil {
		t.Fatalf("snapshot body: %v", err)
	}
	if snapshot.Model != "haiku" {
		t.Errorf("snapshot model = %q, want haiku", snapshot.Model)
	}
	if snapshot.Runtime != "claude-code" {
		t.Errorf("snapshot runtime = %q", snapshot.Runtime)
	}

	// And it sticks, which is the whole point: the CLI takes --model per turn,
	// so the choice has to survive until the next one.
	res = do(handler, "GET", "/api/v1/sessions/"+id+"/models", token, "")
	if err := json.Unmarshal(res.Body.Bytes(), &listed); err != nil {
		t.Fatalf("models body: %v", err)
	}
	if listed.Current != "haiku" {
		t.Errorf("current = %q after choosing haiku", listed.Current)
	}
}

// The sidebar shows a size for every session, and a Claude Code row read "0 B"
// however long the conversation had grown, because the merged summary never
// filled the field in.
func TestClaudeSessionsReportTheirTranscriptSize(t *testing.T) {
	server, handler := newTestServer(t)
	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}

	const id = "11111111-2222-3333-4444-555555555555"
	dir := t.TempDir()
	server.claude().Adopt(id, dir, time.Now(), false)

	// A transcript where the CLI would put one.
	path, err := claudecode.TranscriptPath(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat(`{"type":"user"}`+"\n", 100)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })

	res := do(handler, "GET", "/api/v1/sessions?onlyActive=false&sinceHours=0&limit=500", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("list = %d, body %s", res.Code, res.Body.String())
	}
	var listing struct {
		Items []struct {
			SessionID       string `json:"sessionId"`
			TranscriptBytes int64  `json:"transcriptBytes"`
		} `json:"items"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, item := range listing.Items {
		if item.SessionID != id {
			continue
		}
		found = true
		if item.TranscriptBytes != int64(len(body)) {
			t.Errorf("transcriptBytes = %d, want %d (the file on disk)",
				item.TranscriptBytes, len(body))
		}
	}
	if !found {
		t.Error("the claude session is missing from the list entirely")
	}
}

/**
 * The reply style setting.
 *
 * Asked for as "respond with emojis and colour". Colour is the transcript's
 * job and is already done there; the emoji and emphasis have to come from the
 * model, which means an instruction. Claude Code takes one through
 * --append-system-prompt, so this is where it can honestly be offered.
 */
func TestReplyStyleIsStoredAndApplied(t *testing.T) {
	server, handler := newTestServer(t)
	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { claudecode.SetHouseStyle("") })

	// Off unless asked for: an app that changes how every agent writes without
	// being told is not a neutral default.
	res := do(handler, "GET", "/api/v1/reply-style", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("get = %d, body %s", res.Code, res.Body.String())
	}
	var got struct {
		Expressive bool     `json:"expressive"`
		AppliesTo  []string `json:"appliesTo"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Expressive {
		t.Error("the expressive style should be off until it is asked for")
	}
	// Named, so the UI can say which sessions it affects rather than implying
	// it applies to every runtime.
	if len(got.AppliesTo) != 1 || got.AppliesTo[0] != "claude-code" {
		t.Errorf("appliesTo = %v, want [claude-code]", got.AppliesTo)
	}

	res = do(handler, "PUT", "/api/v1/reply-style", token, `{"expressive":true}`)
	if res.Code != http.StatusOK {
		t.Fatalf("put = %d, body %s", res.Code, res.Body.String())
	}
	// In effect immediately, not only after a restart.
	if claudecode.HouseStyle() == "" {
		t.Error("turning the style on did not reach the runtime")
	}
	if !strings.Contains(claudecode.HouseStyle(), "**bold**") {
		t.Errorf("the instruction does not ask for emphasis: %q", claudecode.HouseStyle())
	}

	// And it survives a restart, which is what LoadReplyStyle is for: a stored
	// setting that quietly stops applying is worse than one that is not stored.
	claudecode.SetHouseStyle("")
	server.LoadReplyStyle(t.Context())
	if claudecode.HouseStyle() == "" {
		t.Error("the stored setting was not reapplied at startup")
	}

	res = do(handler, "PUT", "/api/v1/reply-style", token, `{"expressive":false}`)
	if res.Code != http.StatusOK {
		t.Fatalf("put off = %d", res.Code)
	}
	if claudecode.HouseStyle() != "" {
		t.Error("turning the style off left the instruction in place")
	}
}

// A viewer is reading, not working, so wording an agent's replies is not
// theirs to change. An operator's is, though: this is a preference of whoever
// is doing the work, not an administrative act, and gating it on MANAGE_SERVER
// showed an operator a toggle in their own preferences that always failed.
func TestReplyStyleNeedsSendPermission(t *testing.T) {
	server, handler := newTestServer(t)
	_, viewerToken, err := server.Store.CreateUser(t.Context(), "viewer", store.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	res := do(handler, "PUT", "/api/v1/reply-style", viewerToken, `{"expressive":true}`)
	if res.Code != http.StatusForbidden {
		t.Errorf("viewer set = %d, want 403", res.Code)
	}

	// A developer: the everyday engineer, who may change a preference.
	// This said "operator" until that role became read-only; the account being
	// described here is the write-capable one, which is now the developer.
	_, devToken, err := server.Store.CreateUser(t.Context(), "developer", store.RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { claudecode.SetHouseStyle("") })
	res = do(handler, "PUT", "/api/v1/reply-style", devToken, `{"expressive":true}`)
	if res.Code != http.StatusOK {
		t.Errorf("developer set = %d, want 200: this is a preference, not administration", res.Code)
	}
}

/**
 * Archiving a Claude Code session.
 *
 * The shared route went straight to jcode, which does not know the id, so
 * filing one away answered 404 forever: the row could not be removed from the
 * sidebar at all. Found while clearing up throwaway sessions and watching every
 * archive call fail.
 *
 * jcode keeps `archived` on its own side. There is no bridge behind a Claude
 * Code session, so the Manager's own `hidden` metadata carries it: the same flag
 * the listing already filters on.
 */
func TestArchivingAClaudeSessionHidesIt(t *testing.T) {
	server, handler := newTestServer(t)
	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}

	const id = "99999999-8888-7777-6666-555555555555"
	server.claude().Adopt(id, t.TempDir(), time.Now(), false)

	res := do(handler, "POST", "/api/v1/sessions/"+id+"/archive", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("archive = %d, body %s", res.Code, res.Body.String())
	}

	// Gone from the default listing, which is what archiving is for.
	// Returns whether the row is present, and what it says about itself.
	find := func(query string) (present, archived bool) {
		res := do(handler, "GET", "/api/v1/sessions?"+query, token, "")
		var body struct {
			Items []struct {
				SessionID string `json:"sessionId"`
				Archived  bool   `json:"archived"`
			} `json:"items"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		for _, item := range body.Items {
			if item.SessionID == id {
				return true, item.Archived
			}
		}
		return false, false
	}

	const all = "onlyActive=false&sinceHours=0&limit=500"
	if present, _ := find(all); present {
		t.Error("an archived session should not be in the default listing")
	}
	present, archived := find(all + "&includeHidden=true")
	if !present {
		t.Error("an archived session should still be findable when asked for")
	}
	// Reported as archived, not merely present: a row that came back looking
	// active would be a lie about its state.
	if present && !archived {
		t.Error("the session is listed but does not say it is archived")
	}

	// And it comes back, because archiving is not deleting: the conversation is
	// still on disk exactly as a jcode one would be.
	res = do(handler, "POST", "/api/v1/sessions/"+id+"/restore", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("restore = %d, body %s", res.Code, res.Body.String())
	}
	present, archived = find(all)
	if !present {
		t.Error("a restored session should be back in the default listing")
	}
	if archived {
		t.Error("a restored session still reports itself as archived")
	}
}

/**
 * A fresh install must not change how any agent writes.
 *
 * Asserted against the runtime rather than the endpoint, because
 * LoadReplyStyle is what actually runs at startup, and a stored "false" has to
 * behave exactly like a row that was never written. The pre-set value proves
 * the load clears rather than merely declines to set.
 */
func TestReplyStyleIsOffOnAFreshInstall(t *testing.T) {
	server, _ := newTestServer(t)
	claudecode.SetHouseStyle("left over from elsewhere")
	t.Cleanup(func() { claudecode.SetHouseStyle("") })

	server.LoadReplyStyle(t.Context())

	if claudecode.HouseStyle() != "" {
		t.Errorf("a fresh install applied a house style: %q", claudecode.HouseStyle())
	}
}
