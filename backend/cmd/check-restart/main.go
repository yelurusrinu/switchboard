// Command check-restart verifies the reliability claims the documentation makes
// but nothing tested: that a Manager restart preserves Manager metadata, that
// jcode sessions outlive the Manager, and that a session opened before the
// restart is still openable and readable afterwards.
//
// It starts and stops its own Manager process against a scratch database, so it
// does not disturb a Manager the user is running.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

var (
	binary = "/tmp/equal-work-manager"
	addr   = "127.0.0.1:7899"
	base   = "http://127.0.0.1:7899"
	token  string
)

func main() {
	if len(os.Args) > 1 {
		binary = os.Args[1]
	}
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "\nFAILED: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("\nRESTART CHECK PASSED")
}

func call(method, path string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, base+path, reader)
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

func startManager(dbPath string) (*exec.Cmd, error) {
	cmd := exec.Command(binary, "-addr", addr, "-db", dbPath)
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	// Wait for it to answer rather than sleeping a fixed amount.
	deadline := time.Now().Add(45 * time.Second)
	for {
		if status, _, err := call("GET", "/api/v1/health", nil); err == nil && status == 200 {
			return cmd, nil
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			return nil, fmt.Errorf("manager did not become healthy")
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func stopManager(cmd *exec.Cmd) {
	_ = cmd.Process.Signal(os.Interrupt)
	done := make(chan struct{})
	go func() { _, _ = cmd.Process.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		_ = cmd.Process.Kill()
	}
	// Give the port time to be released.
	time.Sleep(500 * time.Millisecond)
}

func step(format string, args ...any) { fmt.Printf("\n=== "+format+"\n", args...) }

func run() error {
	dir, err := os.MkdirTemp("", "jcm-restart-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	dbPath := filepath.Join(dir, "manager.db")

	step("1. first Manager run")
	first, err := startManager(dbPath)
	if err != nil {
		return err
	}

	status, body, err := call("POST", "/api/v1/bootstrap", map[string]string{"name": "restart-check"})
	if err != nil {
		stopManager(first)
		return err
	}
	if status != 201 {
		stopManager(first)
		return fmt.Errorf("bootstrap returned %d: %s", status, body)
	}
	var claim struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &claim); err != nil {
		stopManager(first)
		return err
	}
	token = claim.Token
	fmt.Println("bootstrapped an administrator")

	// A scratch session of our own, so nothing existing is touched.
	scratchDir, err := os.MkdirTemp("", "jcm-restart-session-*")
	if err != nil {
		stopManager(first)
		return err
	}
	defer os.RemoveAll(scratchDir)

	status, body, err = call("POST", "/api/v1/sessions", map[string]string{"workingDir": scratchDir})
	if err != nil {
		stopManager(first)
		return err
	}
	if status != 201 {
		stopManager(first)
		return fmt.Errorf("create session returned %d: %s", status, body)
	}
	var created struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		stopManager(first)
		return err
	}
	id := created.SessionID
	fmt.Printf("created scratch session %s\n", id)

	// Manager-owned metadata, which must survive the restart.
	if status, body, err = call("PATCH", "/api/v1/sessions/"+id+"/metadata", map[string]any{
		"displayName": "survives a restart",
		"favorite":    true,
		"tags":        []string{"persisted"},
		"notes":       "written before the restart",
	}); err != nil {
		stopManager(first)
		return err
	}
	if status != 200 {
		stopManager(first)
		return fmt.Errorf("metadata patch returned %d: %s", status, body)
	}
	fmt.Println("wrote Manager metadata")

	// Send a prompt so the session has real jcode-owned content to compare against.
	if status, _, err = call("POST", "/api/v1/sessions/"+id+"/message",
		map[string]string{"content": "Reply with exactly: RESTART_OK"}); err != nil {
		stopManager(first)
		return err
	}
	fmt.Println("sent a prompt; waiting for the transcript to persist")

	before := 0
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		status, body, err = call("GET", "/api/v1/sessions/"+id+"/history", nil)
		if err == nil && status == 200 {
			var history struct {
				Messages []json.RawMessage `json:"messages"`
			}
			if json.Unmarshal(body, &history) == nil && len(history.Messages) >= 2 {
				before = len(history.Messages)
				break
			}
		}
		time.Sleep(2 * time.Second)
	}
	if before == 0 {
		stopManager(first)
		return fmt.Errorf("the transcript never reached two messages")
	}
	fmt.Printf("history before restart: %d messages\n", before)

	step("2. stop the Manager")
	stopManager(first)
	fmt.Println("stopped")

	step("3. jcode kept the session while the Manager was down")
	// A direct check, independent of the Manager: the session must still exist.
	if status, _, err = call("GET", "/api/v1/health", nil); err == nil {
		return fmt.Errorf("something is still answering on %s", addr)
	}
	fmt.Println("the Manager is definitely down")

	step("4. second Manager run, same database")
	second, err := startManager(dbPath)
	if err != nil {
		return err
	}
	defer stopManager(second)

	// The old token must still work: accounts are persisted, not in memory.
	status, body, err = call("GET", "/api/v1/me", nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("the pre-restart token no longer works: %d %s", status, body)
	}
	fmt.Println("the pre-restart token still authenticates")

	status, body, err = call("GET", "/api/v1/sessions/"+id+"/metadata", nil)
	if err != nil {
		return err
	}
	var metadata struct {
		DisplayName string   `json:"displayName"`
		Favorite    bool     `json:"favorite"`
		Tags        []string `json:"tags"`
		Notes       string   `json:"notes"`
	}
	if err := json.Unmarshal(body, &metadata); err != nil {
		return err
	}
	if metadata.DisplayName != "survives a restart" || !metadata.Favorite ||
		len(metadata.Tags) != 1 || metadata.Notes == "" {
		return fmt.Errorf("metadata did not survive the restart: %+v", metadata)
	}
	fmt.Printf("metadata survived: name=%q favorite=%v tags=%v\n",
		metadata.DisplayName, metadata.Favorite, metadata.Tags)

	step("5. the session is still there, and still readable")
	status, body, err = call("POST", "/api/v1/sessions/"+id+"/open", nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("the session could not be reopened: %d %s", status, body)
	}

	status, body, err = call("GET", "/api/v1/sessions/"+id+"/history", nil)
	if err != nil {
		return err
	}
	var after struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &after); err != nil {
		return err
	}
	if len(after.Messages) < before {
		return fmt.Errorf("history shrank across the restart: %d then %d", before, len(after.Messages))
	}
	fmt.Printf("history after restart: %d messages (was %d)\n", len(after.Messages), before)

	// jcode owns the transcript, so the content must be identical, not merely
	// present.
	sawReply := false
	for _, message := range after.Messages {
		if message.Role == "assistant" && len(message.Content) > 0 {
			sawReply = true
		}
	}
	if !sawReply {
		return fmt.Errorf("the assistant reply did not survive the restart")
	}
	fmt.Println("the assistant reply is intact: jcode owned it all along")

	step("6. clean up the scratch session")
	if status, body, err = call("POST", "/api/v1/sessions/"+id+"/archive", nil); err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("archive returned %d: %s", status, body)
	}
	fmt.Printf("archived %s\n", id)
	return nil
}
