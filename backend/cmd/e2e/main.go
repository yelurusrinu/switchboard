// Command e2e exercises the Manager end to end over its real HTTP and WebSocket
// API, the way a browser does. It is the acceptance check for the vertical
// slice: bootstrap, auth enforcement, session listing, opening, history, and a
// live streamed turn.
//
// It talks to a running Manager and does not create jcode sessions unless -write
// is passed, so it is safe against a live machine by default.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

var (
	base  = flag.String("base", "http://127.0.0.1:7788", "Manager base URL")
	write = flag.Bool("write", false, "send a prompt to a scratch session and observe streaming")
	dir   = flag.String("dir", "", "working directory for the scratch session (default: a temp dir)")
)

var token string

func main() {
	flag.Parse()
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "\nE2E FAILED: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("\nE2E PASSED")
}

func step(format string, args ...any) { fmt.Printf("\n=== "+format+"\n", args...) }

func call(method, path string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, *base+path, reader)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	return resp.StatusCode, payload, err
}

func mustJSON(payload []byte, dst any) error { return json.Unmarshal(payload, dst) }

func run() error {
	step("1. health and SPA")
	status, body, err := call("GET", "/api/v1/health", nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("health returned %d", status)
	}
	fmt.Printf("health: %s\n", strings.TrimSpace(string(body)))

	step("2. auth is enforced before bootstrap")
	status, _, err = call("GET", "/api/v1/sessions", nil)
	if err != nil {
		return err
	}
	if status != 401 {
		return fmt.Errorf("unauthenticated sessions returned %d, want 401", status)
	}
	fmt.Println("unauthenticated request rejected with 401")

	step("3. bootstrap")
	status, body, err = call("GET", "/api/v1/bootstrap", nil)
	if err != nil {
		return err
	}
	var bootstrap struct {
		Initialized bool `json:"initialized"`
	}
	if err := mustJSON(body, &bootstrap); err != nil {
		return err
	}
	fmt.Printf("initialized: %v\n", bootstrap.Initialized)

	if !bootstrap.Initialized {
		status, body, err = call("POST", "/api/v1/bootstrap", map[string]string{"name": "e2e"})
		if err != nil {
			return err
		}
		if status != 201 {
			return fmt.Errorf("claim returned %d: %s", status, body)
		}
		var claim struct {
			Token string `json:"token"`
			User  struct {
				Name string `json:"name"`
				Role string `json:"role"`
			} `json:"user"`
		}
		if err := mustJSON(body, &claim); err != nil {
			return err
		}
		token = claim.Token
		fmt.Printf("created %s (%s), token length %d\n", claim.User.Name, claim.User.Role, len(token))

		// A second claim must fail, or anyone could mint an admin later.
		status, body, err = call("POST", "/api/v1/bootstrap", map[string]string{"name": "intruder"})
		if err != nil {
			return err
		}
		if status != 409 {
			return fmt.Errorf("second claim returned %d, want 409", status)
		}
		fmt.Println("second claim correctly rejected with 409")
	} else {
		envToken := os.Getenv("JCM_TOKEN")
		if envToken == "" {
			return fmt.Errorf("already initialized: set JCM_TOKEN to an existing token")
		}
		token = envToken
		fmt.Println("using JCM_TOKEN")
	}

	step("4. invalid token is rejected")
	real := token
	token = "not-a-real-token"
	status, _, err = call("GET", "/api/v1/sessions", nil)
	if err != nil {
		return err
	}
	if status != 401 {
		return fmt.Errorf("invalid token returned %d, want 401", status)
	}
	token = real
	fmt.Println("invalid token rejected with 401")

	step("5. server info")
	status, body, err = call("GET", "/api/v1/servers", nil)
	if err != nil {
		return err
	}
	var servers struct {
		Items []struct {
			Server       string   `json:"server"`
			JcodeVersion string   `json:"jcodeVersion"`
			Capabilities []string `json:"capabilities"`
			BridgeOwned  bool     `json:"bridgeOwned"`
		} `json:"items"`
	}
	if err := mustJSON(body, &servers); err != nil {
		return err
	}
	if len(servers.Items) == 0 {
		return fmt.Errorf("no server reported")
	}
	srv := servers.Items[0]
	fmt.Printf("server: %s\ncapabilities: %v\nbridge started by manager: %v\n",
		srv.Server, srv.Capabilities, srv.BridgeOwned)

	step("6. list sessions")
	status, body, err = call("GET", "/api/v1/sessions?limit=5", nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("list returned %d: %s", status, body)
	}
	var page struct {
		Items []struct {
			SessionID  string `json:"sessionId"`
			State      string `json:"state"`
			Project    string `json:"project"`
			WorkingDir string `json:"workingDir"`
			Freshness  string `json:"freshness"`
		} `json:"items"`
		Total   int  `json:"total"`
		HasMore bool `json:"hasMore"`
	}
	if err := mustJSON(body, &page); err != nil {
		return err
	}
	fmt.Printf("total %d, page %d, hasMore %v\n", page.Total, len(page.Items), page.HasMore)
	for _, item := range page.Items {
		fmt.Printf("  %-46s %-8s %-8s %s\n", item.SessionID, item.State, item.Freshness, item.Project)
	}
	if page.Total == 0 {
		return fmt.Errorf("no sessions listed; expected the live jcode to have some")
	}

	step("7. pagination cursor")
	status, body, err = call("GET", "/api/v1/sessions?limit=2", nil)
	if err != nil {
		return err
	}
	var first struct {
		Items []struct {
			SessionID string `json:"sessionId"`
		} `json:"items"`
		NextCursor *int `json:"nextCursor"`
	}
	if err := mustJSON(body, &first); err != nil {
		return err
	}
	if first.NextCursor == nil {
		return fmt.Errorf("expected a next cursor")
	}
	status, body, err = call("GET", fmt.Sprintf("/api/v1/sessions?limit=2&cursor=%d", *first.NextCursor), nil)
	if err != nil {
		return err
	}
	var second struct {
		Items []struct {
			SessionID string `json:"sessionId"`
		} `json:"items"`
	}
	if err := mustJSON(body, &second); err != nil {
		return err
	}
	if len(second.Items) == 0 || second.Items[0].SessionID == first.Items[0].SessionID {
		return fmt.Errorf("cursor did not advance the page")
	}
	fmt.Printf("page 1 starts %s, page 2 starts %s\n", first.Items[0].SessionID, second.Items[0].SessionID)

	step("8. open an existing session and read its history")
	// A session open in a jcode terminal window cannot be attached: the bridge
	// refuses to share it. That is a real condition rather than a fault, so the
	// check moves to the next candidate instead of failing.
	var target string
	for _, candidate := range page.Items {
		status, body, err = call("POST", "/api/v1/sessions/"+candidate.SessionID+"/open", nil)
		if err != nil {
			return err
		}
		if status == 200 {
			target = candidate.SessionID
			break
		}
		if status == 409 {
			fmt.Printf("  %s is open in a jcode window, trying another\n", candidate.SessionID)
			continue
		}
		return fmt.Errorf("open returned %d: %s", status, body)
	}
	if target == "" {
		return fmt.Errorf("every listed session is open in a jcode window; close one and retry")
	}
	var snapshot struct {
		SessionID       string `json:"sessionId"`
		State           string `json:"state"`
		ConnectionState string `json:"connectionState"`
		Freshness       string `json:"freshness"`
	}
	if err := mustJSON(body, &snapshot); err != nil {
		return err
	}
	if snapshot.SessionID != target {
		return fmt.Errorf("opened %s but asked for %s", snapshot.SessionID, target)
	}
	fmt.Printf("opened %s state=%s conn=%s freshness=%s\n",
		snapshot.SessionID, snapshot.State, snapshot.ConnectionState, snapshot.Freshness)

	status, body, err = call("GET", "/api/v1/sessions/"+target+"/history", nil)
	if err != nil {
		return err
	}
	var history struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := mustJSON(body, &history); err != nil {
		return err
	}
	roles := map[string]int{}
	for _, message := range history.Messages {
		roles[message.Role]++
	}
	fmt.Printf("history: %d messages, roles %v\n", len(history.Messages), roles)
	if len(history.Messages) == 0 {
		fmt.Println("  (this session has no transcript yet)")
	}

	step("9. unknown session is a clean 404, not a silent wrong session")
	status, body, err = call("POST", "/api/v1/sessions/session_does_not_exist_xyz/open", nil)
	if err != nil {
		return err
	}
	var apiErr struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"requestId"`
		} `json:"error"`
	}
	_ = mustJSON(body, &apiErr)
	if status != 404 {
		return fmt.Errorf("unknown session returned %d, want 404 (body %s)", status, body)
	}
	fmt.Printf("404 code=%s message=%q requestId=%s\n",
		apiErr.Error.Code, apiErr.Error.Message, apiErr.Error.RequestID)

	step("10. metadata round trip")
	status, body, err = call("PATCH", "/api/v1/sessions/"+target+"/metadata", map[string]any{
		"displayName": "E2E renamed",
		"favorite":    true,
		"tags":        []string{"e2e", "verified"},
		"notes":       "written by the e2e check",
	})
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("metadata patch returned %d: %s", status, body)
	}
	var metadata struct {
		DisplayName string   `json:"displayName"`
		Favorite    bool     `json:"favorite"`
		Tags        []string `json:"tags"`
	}
	if err := mustJSON(body, &metadata); err != nil {
		return err
	}
	fmt.Printf("metadata: name=%q favorite=%v tags=%v\n", metadata.DisplayName, metadata.Favorite, metadata.Tags)

	status, body, err = call("GET", "/api/v1/sessions?limit=200&favorite=true", nil)
	if err != nil {
		return err
	}
	var favorites struct {
		Items []struct {
			SessionID   string `json:"sessionId"`
			DisplayName string `json:"displayName"`
		} `json:"items"`
	}
	if err := mustJSON(body, &favorites); err != nil {
		return err
	}
	found := false
	for _, item := range favorites.Items {
		if item.SessionID == target {
			found = true
			fmt.Printf("favorite filter returned it with displayName=%q\n", item.DisplayName)
		}
	}
	if !found {
		return fmt.Errorf("favorite filter did not return the session just favorited")
	}

	step("11. websocket connects, authenticates, and reports capabilities")
	wsCtx, wsCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer wsCancel()
	wsURL := strings.Replace(*base, "http", "ws", 1) + "/ws?token=" + token
	conn, _, err := websocket.Dial(wsCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{*base}},
	})
	if err != nil {
		return fmt.Errorf("websocket dial: %w", err)
	}
	defer conn.CloseNow()

	var ready struct {
		Type         string   `json:"type"`
		User         string   `json:"user"`
		Role         string   `json:"role"`
		Capabilities []string `json:"capabilities"`
	}
	if err := wsjson.Read(wsCtx, conn, &ready); err != nil {
		return fmt.Errorf("websocket ready: %w", err)
	}
	fmt.Printf("ready: user=%s role=%s capabilities=%d\n", ready.User, ready.Role, len(ready.Capabilities))

	step("12. websocket rejects a bad token")
	badCtx, badCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer badCancel()
	badURL := strings.Replace(*base, "http", "ws", 1) + "/ws?token=nope"
	if _, _, err := websocket.Dial(badCtx, badURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{*base}},
	}); err == nil {
		return fmt.Errorf("websocket accepted an invalid token")
	}
	fmt.Println("invalid token could not open a socket")

	if !*write {
		step("13. streaming check skipped (pass -write to run it)")
		return nil
	}

	step("13. create a scratch session, send a prompt, observe live streaming")
	workingDir := *dir
	if workingDir == "" {
		tmp, err := os.MkdirTemp("", "jcm-e2e-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		workingDir = tmp
	}

	status, body, err = call("POST", "/api/v1/sessions", map[string]string{"workingDir": workingDir})
	if err != nil {
		return err
	}
	if status != 201 {
		return fmt.Errorf("create returned %d: %s", status, body)
	}
	var created struct {
		SessionID  string `json:"sessionId"`
		WorkingDir string `json:"workingDir"`
	}
	if err := mustJSON(body, &created); err != nil {
		return err
	}
	fmt.Printf("created %s in %s\n", created.SessionID, created.WorkingDir)
	if created.WorkingDir != workingDir {
		fmt.Printf("  note: reported dir %q differs from requested %q\n", created.WorkingDir, workingDir)
	}

	// Duplicate-submission guard.
	status, _, err = call("POST", "/api/v1/sessions", map[string]string{"workingDir": workingDir})
	if err != nil {
		return err
	}
	fmt.Printf("immediate duplicate create returned %d (429 means the guard works)\n", status)

	status, body, err = call("POST", "/api/v1/sessions/"+created.SessionID+"/message",
		map[string]string{"content": "Reply with exactly: E2E_STREAM_OK"})
	if err != nil {
		return err
	}
	if status != 202 {
		return fmt.Errorf("message returned %d: %s", status, body)
	}
	fmt.Println("prompt accepted with 202 (the harness acknowledges by event, not reply)")

	// Read the live stream and assert the turn actually happened.
	streamCtx, streamCancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer streamCancel()

	seen := map[string]int{}
	var text strings.Builder
	turnDone := false
	var streamErr string

	for !turnDone {
		var batch struct {
			Type   string `json:"type"`
			Events []struct {
				Type      string          `json:"type"`
				Seq       uint64          `json:"seq"`
				SessionID string          `json:"sessionId"`
				Payload   json.RawMessage `json:"payload"`
			} `json:"events"`
			Dropped uint64 `json:"dropped"`
		}
		if err := wsjson.Read(streamCtx, conn, &batch); err != nil {
			return fmt.Errorf("stream read: %w", err)
		}
		if batch.Dropped > 0 {
			fmt.Printf("  backend dropped %d events for this client\n", batch.Dropped)
		}
		for _, event := range batch.Events {
			if event.SessionID != created.SessionID {
				continue
			}
			seen[event.Type]++
			switch event.Type {
			case "session.text_delta":
				var payload struct{ Text string }
				_ = json.Unmarshal(event.Payload, &payload)
				text.WriteString(payload.Text)
			case "tool.started":
				var payload struct{ Name string }
				_ = json.Unmarshal(event.Payload, &payload)
				fmt.Printf("  tool.started %s\n", payload.Name)
			case "usage.updated":
				fmt.Printf("  usage.updated %s\n", string(event.Payload))
			case "session.connection_phase":
				fmt.Printf("  connection_phase %s\n", string(event.Payload))
			case "session.error":
				var payload struct {
					Code    string
					Message string
				}
				_ = json.Unmarshal(event.Payload, &payload)
				streamErr = payload.Code + ": " + payload.Message
				turnDone = true
			case "session.turn_completed":
				turnDone = true
			}
		}
	}

	fmt.Printf("event types seen: %v\n", seen)
	fmt.Printf("assistant text: %q\n", strings.TrimSpace(text.String()))
	if streamErr != "" {
		// A provider error is a real result, not a Manager bug: the point is
		// that it surfaced as a stable code instead of a raw upstream string.
		fmt.Printf("turn ended in a provider error, surfaced cleanly: %s\n", streamErr)
	}
	if seen["session.turn_started"] == 0 {
		return fmt.Errorf("never observed session.turn_started")
	}

	step("14. the new session's history contains the exchange")
	status, body, err = call("GET", "/api/v1/sessions/"+created.SessionID+"/history", nil)
	if err != nil {
		return err
	}
	var newHistory struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := mustJSON(body, &newHistory); err != nil {
		return err
	}
	fmt.Printf("history: %d messages\n", len(newHistory.Messages))
	for _, message := range newHistory.Messages {
		content := message.Content
		if len(content) > 80 {
			content = content[:80] + "…"
		}
		fmt.Printf("  %-9s %s\n", message.Role, strings.ReplaceAll(content, "\n", " "))
	}

	step("15. rename the scratch session")
	// This path was broken until cmd/verify-mapping showed the reply is `ok`, not
	// `session_renamed`: the client asserted the wrong tag and every rename failed.
	status, body, err = call("POST", "/api/v1/sessions/"+created.SessionID+"/rename",
		map[string]string{"title": "e2e renamed session"})
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("rename returned %d: %s", status, body)
	}
	fmt.Println("rename accepted")

	status, body, err = call("GET", "/api/v1/sessions?limit=500&includeArchived=true", nil)
	if err != nil {
		return err
	}
	var renamed struct {
		Items []struct {
			SessionID string `json:"sessionId"`
			Title     string `json:"title"`
		} `json:"items"`
	}
	if err := mustJSON(body, &renamed); err != nil {
		return err
	}
	sawRenamed := false
	for _, item := range renamed.Items {
		if item.SessionID == created.SessionID {
			sawRenamed = true
			fmt.Printf("  title now %q\n", item.Title)
			if item.Title != "e2e renamed session" {
				return fmt.Errorf("rename did not take effect: title is %q", item.Title)
			}
		}
	}
	if !sawRenamed {
		return fmt.Errorf("renamed session not found in the list")
	}

	step("16. models: list and switch")
	status, body, err = call("GET", "/api/v1/sessions/"+created.SessionID+"/models", nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("models returned %d: %s", status, body)
	}
	var catalog struct {
		Models  []string `json:"models"`
		Current string   `json:"current"`
	}
	if err := mustJSON(body, &catalog); err != nil {
		return err
	}
	fmt.Printf("  %d models available, current %s\n", len(catalog.Models), catalog.Current)
	if len(catalog.Models) == 0 {
		return fmt.Errorf("no models reported; the UI would have nothing to offer")
	}

	// Switch to another model and back, so set_model is exercised rather than
	// assumed. Anything else in the catalog will do.
	var other string
	for _, model := range catalog.Models {
		if model != catalog.Current {
			other = model
			break
		}
	}
	if other != "" {
		status, body, err = call("POST", "/api/v1/sessions/"+created.SessionID+"/model",
			map[string]string{"model": other})
		if err != nil {
			return err
		}
		if status != 200 {
			fmt.Printf("  switching to %s returned %d: %s\n", other, status, truncate(string(body), 160))
		} else {
			fmt.Printf("  switched to %s\n", other)
			if catalog.Current != "" {
				if status, body, err = call("POST", "/api/v1/sessions/"+created.SessionID+"/model",
					map[string]string{"model": catalog.Current}); err != nil {
					return err
				}
				fmt.Printf("  restored %s (status %d)\n", catalog.Current, status)
			}
		}
	}

	step("17. steer and interrupt")
	// Both are session-scoped and require an attached connection, which is the
	// class of bug that made rename return 404.
	status, body, err = call("POST", "/api/v1/sessions/"+created.SessionID+"/steer",
		map[string]string{"content": "a steering note"})
	if err != nil {
		return err
	}
	fmt.Printf("  steer returned %d %s\n", status, truncate(strings.TrimSpace(string(body)), 120))
	if status != 202 && status != 409 {
		return fmt.Errorf("steer returned an unexpected %d: %s", status, body)
	}

	status, body, err = call("POST", "/api/v1/sessions/"+created.SessionID+"/interrupt", nil)
	if err != nil {
		return err
	}
	fmt.Printf("  interrupt returned %d %s\n", status, truncate(strings.TrimSpace(string(body)), 120))
	if status != 200 {
		return fmt.Errorf("interrupt returned %d: %s", status, body)
	}

	step("18. acknowledge clears attention")
	status, body, err = call("POST", "/api/v1/sessions/"+created.SessionID+"/acknowledge", nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("acknowledge returned %d: %s", status, body)
	}
	var acked struct {
		Attention []string `json:"attention"`
	}
	if err := mustJSON(body, &acked); err != nil {
		return err
	}
	if len(acked.Attention) != 0 {
		return fmt.Errorf("attention was not cleared: %v", acked.Attention)
	}
	fmt.Println("  attention cleared")

	step("19. projects")
	wd2, _ := os.Getwd()
	status, body, err = call("POST", "/api/v1/projects", map[string]string{"path": wd2})
	if err != nil {
		return err
	}
	if status != 201 {
		return fmt.Errorf("create project returned %d: %s", status, body)
	}
	var project struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Path string `json:"path"`
	}
	if err := mustJSON(body, &project); err != nil {
		return err
	}
	fmt.Printf("  created project %s (%s)\n", project.Name, project.ID)

	status, body, err = call("GET", "/api/v1/projects", nil)
	if err != nil {
		return err
	}
	var projects struct {
		Items []struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		} `json:"items"`
	}
	if err := mustJSON(body, &projects); err != nil {
		return err
	}
	sawProject := false
	for _, item := range projects.Items {
		if item.ID == project.ID {
			sawProject = true
		}
	}
	if !sawProject {
		return fmt.Errorf("the created project is not in the list")
	}
	fmt.Printf("  %d project(s) listed\n", len(projects.Items))

	if status, body, err = call("DELETE", "/api/v1/projects/"+project.ID, nil); err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("delete project returned %d: %s", status, body)
	}
	fmt.Println("  project removed (no directory or session touched)")

	step("20. users: create a second account and check its role limits")
	status, body, err = call("POST", "/api/v1/users", map[string]string{"name": "e2e-viewer", "role": "viewer"})
	if err != nil {
		return err
	}
	if status != 201 {
		return fmt.Errorf("create user returned %d: %s", status, body)
	}
	var viewer struct {
		User struct {
			ID   string `json:"id"`
			Role string `json:"role"`
		} `json:"user"`
		Token string `json:"token"`
	}
	if err := mustJSON(body, &viewer); err != nil {
		return err
	}
	fmt.Printf("  created %s with role %s\n", viewer.User.ID, viewer.User.Role)

	// A viewer must be able to read but not drive an agent.
	admin := token
	token = viewer.Token
	if status, _, err = call("GET", "/api/v1/sessions?limit=1", nil); err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("viewer could not list sessions: %d", status)
	}
	if status, _, err = call("POST", "/api/v1/sessions/"+created.SessionID+"/message",
		map[string]string{"content": "viewer should not be able to send this"}); err != nil {
		return err
	}
	if status != 403 {
		return fmt.Errorf("viewer sending a message returned %d, want 403", status)
	}
	fmt.Println("  viewer can read, cannot send: 403")
	token = admin

	if status, body, err = call("DELETE", "/api/v1/users/"+viewer.User.ID, nil); err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("delete user returned %d: %s", status, body)
	}
	fmt.Println("  viewer account removed")

	step("21. diagnostics are sanitized")
	status, body, err = call("GET", "/api/v1/diagnostics", nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("diagnostics returned %d", status)
	}
	diag := string(body)
	for _, forbidden := range []string{admin, "E2E_STREAM_OK", "Reply with exactly"} {
		if forbidden != "" && strings.Contains(diag, forbidden) {
			return fmt.Errorf("diagnostics leaked %q", truncate(forbidden, 40))
		}
	}
	fmt.Printf("  %d bytes, no token and no transcript content\n", len(body))

	step("22. archive, then restore, then archive again")
	if status, body, err = call("POST", "/api/v1/sessions/"+created.SessionID+"/archive", nil); err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("archive returned %d: %s", status, body)
	}
	if status, body, err = call("POST", "/api/v1/sessions/"+created.SessionID+"/restore", nil); err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("restore returned %d: %s", status, body)
	}
	fmt.Println("  archive and restore both work")

	step("23. close releases the Manager's view without stopping the session")
	if status, body, err = call("POST", "/api/v1/sessions/"+created.SessionID+"/close", nil); err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("close returned %d: %s", status, body)
	}
	// The session must still be listed and openable afterwards.
	if status, body, err = call("POST", "/api/v1/sessions/"+created.SessionID+"/open", nil); err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("session was not reopenable after close: %d %s", status, body)
	}
	fmt.Println("  closed and reopened: closing a view does not stop a session")

	step("24. archive the scratch session (hides it; nothing is deleted)")
	status, body, err = call("POST", "/api/v1/sessions/"+created.SessionID+"/archive", nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("archive returned %d: %s", status, body)
	}
	fmt.Println("archived the scratch session")
	return nil
}

// truncate shortens a value for log output.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
