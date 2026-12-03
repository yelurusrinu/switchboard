// Command check-concurrency exercises the scale the PRD requires: many sessions
// open at once, each with its own harness connection, plus multiple browser
// clients on the event socket.
//
// This is the one requirement the documentation admitted was untested. It matters
// because the Manager opens one harness connection per watched session, so 20
// concurrent sessions means 20 sockets, 20 reader goroutines, and one event bus
// fanning out to every browser tab.
//
// It opens existing sessions read-only and never sends a prompt, so it costs no
// provider quota and changes no transcript.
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
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

var (
	base    = flag.String("base", "http://127.0.0.1:7788", "Manager base URL")
	want    = flag.Int("sessions", 25, "how many sessions to open at once")
	clients = flag.Int("clients", 4, "how many simultaneous browser clients to simulate")
	hold    = flag.Duration("hold", 20*time.Second, "how long to keep everything open")
)

var token string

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

func step(format string, args ...any) { fmt.Printf("\n=== "+format+"\n", args...) }

func main() {
	flag.Parse()
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "\nFAILED: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("\nCONCURRENCY CHECK PASSED")
}

func run() error {
	step("1. authenticate")
	status, body, err := call("GET", "/api/v1/bootstrap", nil)
	if err != nil {
		return err
	}
	var boot struct {
		Initialized bool `json:"initialized"`
	}
	if err := json.Unmarshal(body, &boot); err != nil {
		return err
	}
	if boot.Initialized {
		token = os.Getenv("JCM_TOKEN")
		if token == "" {
			return fmt.Errorf("already initialized: set JCM_TOKEN")
		}
	} else {
		if status, body, err = call("POST", "/api/v1/bootstrap", map[string]string{"name": "concurrency"}); err != nil {
			return err
		}
		if status != 201 {
			return fmt.Errorf("bootstrap returned %d: %s", status, body)
		}
		var claim struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal(body, &claim); err != nil {
			return err
		}
		token = claim.Token
	}
	fmt.Println("authenticated")

	step("2. find sessions to open")
	status, body, err = call("GET", fmt.Sprintf("/api/v1/sessions?limit=%d", *want*2), nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("list returned %d", status)
	}
	var page struct {
		Items []struct {
			SessionID string `json:"sessionId"`
		} `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return err
	}
	ids := []string{}
	for _, item := range page.Items {
		if len(ids) >= *want {
			break
		}
		ids = append(ids, item.SessionID)
	}
	fmt.Printf("%d sessions available, opening %d\n", page.Total, len(ids))
	if len(ids) < 2 {
		return fmt.Errorf("need at least 2 sessions to test concurrency")
	}

	step("3. open %d sessions simultaneously", len(ids))
	// All at once, not in sequence: this is what a dashboard does when a user
	// clicks through many agents, and it is where connection handling breaks.
	var (
		wg       sync.WaitGroup
		opened   atomic.Int64
		failed   atomic.Int64
		mismatch atomic.Int64
		mu       sync.Mutex
		errs     []string
	)
	start := time.Now()

	for _, id := range ids {
		wg.Add(1)
		go func(sessionID string) {
			defer wg.Done()
			status, body, err := call("POST", "/api/v1/sessions/"+sessionID+"/open", nil)
			if err != nil {
				failed.Add(1)
				mu.Lock()
				errs = append(errs, err.Error())
				mu.Unlock()
				return
			}
			if status != 200 {
				failed.Add(1)
				mu.Lock()
				errs = append(errs, fmt.Sprintf("%s: status %d", sessionID, status))
				mu.Unlock()
				return
			}
			// The critical correctness property under load: each open must return
			// the session that was asked for. The harness answers an unknown id
			// with whatever is already attached, so a routing mistake here would
			// silently cross wires between sessions.
			var snapshot struct {
				SessionID string `json:"sessionId"`
			}
			if json.Unmarshal(body, &snapshot) == nil && snapshot.SessionID != sessionID {
				mismatch.Add(1)
				mu.Lock()
				errs = append(errs, fmt.Sprintf("asked for %s, got %s", sessionID, snapshot.SessionID))
				mu.Unlock()
				return
			}
			opened.Add(1)
		}(id)
	}
	wg.Wait()

	fmt.Printf("opened %d, failed %d, wrong session %d, in %s\n",
		opened.Load(), failed.Load(), mismatch.Load(), time.Since(start).Round(time.Millisecond))
	for _, e := range errs[:min(len(errs), 5)] {
		fmt.Printf("  %s\n", e)
	}
	if mismatch.Load() > 0 {
		return fmt.Errorf("%d session(s) resolved to the wrong session", mismatch.Load())
	}
	if opened.Load() < int64(len(ids)) {
		return fmt.Errorf("only %d of %d sessions opened", opened.Load(), len(ids))
	}

	step("4. confirm the backend really holds %d watchers", len(ids))
	status, body, err = call("GET", "/api/v1/diagnostics", nil)
	if err != nil {
		return err
	}
	var diag struct {
		Manager struct {
			WatchedSessions int `json:"watchedSessions"`
			BusSubscribers  int `json:"busSubscribers"`
		} `json:"manager"`
	}
	if err := json.Unmarshal(body, &diag); err != nil {
		return err
	}
	fmt.Printf("watchers: %d (want >= %d)\n", diag.Manager.WatchedSessions, len(ids))
	if diag.Manager.WatchedSessions < len(ids) {
		return fmt.Errorf("backend reports %d watchers, expected at least %d",
			diag.Manager.WatchedSessions, len(ids))
	}

	step("5. attach %d browser clients to the event socket", *clients)
	ctx, cancel := context.WithTimeout(context.Background(), *hold+30*time.Second)
	defer cancel()

	wsURL := strings.Replace(*base, "http", "ws", 1) + "/ws?token=" + token
	var (
		received atomic.Int64
		dropped  atomic.Int64
		wsWG     sync.WaitGroup
	)

	for i := 0; i < *clients; i++ {
		conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{*base}},
		})
		if err != nil {
			return fmt.Errorf("client %d could not connect: %w", i, err)
		}
		conn.SetReadLimit(32 * 1024 * 1024)

		wsWG.Add(1)
		go func(c *websocket.Conn, index int) {
			defer wsWG.Done()
			defer c.CloseNow()
			for {
				var batch struct {
					Type    string            `json:"type"`
					Events  []json.RawMessage `json:"events"`
					Dropped uint64            `json:"dropped"`
				}
				if err := wsjson.Read(ctx, c, &batch); err != nil {
					return
				}
				received.Add(int64(len(batch.Events)))
				if batch.Dropped > 0 {
					dropped.Add(int64(batch.Dropped))
				}
			}
		}(conn, i)
	}
	fmt.Printf("%d clients connected\n", *clients)

	step("6. hold everything open for %s and keep querying", *hold)
	// A dashboard polls while agents stream. Both must keep working.
	deadline := time.Now().Add(*hold)
	polls, pollErrors := 0, 0
	for time.Now().Before(deadline) {
		if status, _, err := call("GET", "/api/v1/sessions?limit=50", nil); err != nil || status != 200 {
			pollErrors++
		}
		polls++
		time.Sleep(2 * time.Second)
	}
	fmt.Printf("%d list polls, %d failures\n", polls, pollErrors)
	if pollErrors > 0 {
		return fmt.Errorf("%d list requests failed while %d sessions were open", pollErrors, len(ids))
	}
	fmt.Printf("events delivered: %d, dropped: %d\n", received.Load(), dropped.Load())

	step("7. everything still healthy")
	if status, _, err = call("GET", "/api/v1/health", nil); err != nil || status != 200 {
		return fmt.Errorf("health check failed after load: %d %v", status, err)
	}
	status, body, err = call("GET", "/api/v1/diagnostics", nil)
	if err != nil {
		return err
	}
	var after struct {
		Manager struct {
			WatchedSessions int    `json:"watchedSessions"`
			ErrorCount      uint64 `json:"errorCount"`
			RequestCount    uint64 `json:"requestCount"`
			WSClients       int64  `json:"wsClients"`
		} `json:"manager"`
	}
	if err := json.Unmarshal(body, &after); err != nil {
		return err
	}
	fmt.Printf("watchers=%d wsClients=%d requests=%d errors=%d\n",
		after.Manager.WatchedSessions, after.Manager.WSClients,
		after.Manager.RequestCount, after.Manager.ErrorCount)

	step("8. close every session")
	var closeWG sync.WaitGroup
	closeFailed := atomic.Int64{}
	for _, id := range ids {
		closeWG.Add(1)
		go func(sessionID string) {
			defer closeWG.Done()
			if status, _, err := call("POST", "/api/v1/sessions/"+sessionID+"/close", nil); err != nil || status != 200 {
				closeFailed.Add(1)
			}
		}(id)
	}
	closeWG.Wait()
	if closeFailed.Load() > 0 {
		return fmt.Errorf("%d session(s) failed to close", closeFailed.Load())
	}

	// Watchers must actually be released, or every dashboard visit leaks a
	// harness connection until the process runs out of file descriptors.
	time.Sleep(2 * time.Second)
	if status, body, err = call("GET", "/api/v1/diagnostics", nil); err != nil {
		return err
	}
	var final struct {
		Manager struct {
			WatchedSessions int `json:"watchedSessions"`
		} `json:"manager"`
	}
	if err := json.Unmarshal(body, &final); err != nil {
		return err
	}
	fmt.Printf("watchers after close: %d (want 0)\n", final.Manager.WatchedSessions)
	if final.Manager.WatchedSessions != 0 {
		return fmt.Errorf("%d watcher(s) leaked after closing every session", final.Manager.WatchedSessions)
	}

	cancel()
	wsWG.Wait()
	return nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
