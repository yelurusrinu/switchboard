package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"time"
)

/**
 * Does jcode's bridge honour a system-prompt field? It does not.
 *
 * Run before telling the user that an expressive reply style could not be
 * offered for jcode sessions, because reading our own client only says what we
 * send, not what the bridge accepts. The bridge silently ignores unknown
 * fields rather than rejecting them, so a successful create_session proves
 * nothing on its own.
 *
 * The test is a word the model has no other way to produce. Passing
 * system_prompt, append_system_prompt and instructions on create_session, and
 * again on send_message, the session is created and the turn runs normally and
 * the marker never appears:
 *
 *   session: session_bug_1788518308371_2a145eeeaf022fe9
 *   reply:   "Hello, nice to meet you."
 *   honoured system prompt: false
 *
 * The hello_ok capability list is the corroborating evidence: sessions,
 * streaming, persisted_session_discovery, runtime_info, api_key_provisioning,
 * session_archive, session_retention, session_files, session_fork. No prompt
 * or instruction capability among them.
 *
 * So the only lever for a jcode session would be the user's own AGENTS.md,
 * which changes every session on the machine including ones the Manager never
 * opened. Hence the setting is offered for Claude Code and says so.
 *
 *   go run ./cmd/probe-sys
 */
func main() {
	sock := os.Getenv("JCODE_API_SOCKET")
	if sock == "" {
		sock = os.Getenv("HOME") + "/.jcode/scratch/jcode-api.sock"
	}
	c, err := net.Dial("unix", sock)
	if err != nil {
		fmt.Println("dial:", err)
		return
	}
	defer c.Close()
	r := bufio.NewScanner(c)
	r.Buffer(make([]byte, 1<<20), 1<<20)
	send := func(m map[string]any) {
		b, _ := json.Marshal(m)
		c.Write(append(b, '\n'))
	}
	until := func(deadline time.Duration, stop func(string) bool) {
		c.SetReadDeadline(time.Now().Add(deadline))
		for r.Scan() {
			if stop(r.Text()) {
				return
			}
		}
	}

	send(map[string]any{"v": 1, "id": "1", "req": "hello", "client": "probe", "min_version": 1, "max_version": 1})
	until(6*time.Second, func(l string) bool { return strings.Contains(l, "hello_ok") })

	// A word the model has no other way to produce.
	const marker = "ZARQUON"
	send(map[string]any{"v": 1, "id": "2", "req": "create_session",
		"working_dir":          "/tmp",
		"system_prompt":        "You must begin every reply with the word " + marker + ".",
		"append_system_prompt": "You must begin every reply with the word " + marker + ".",
		"instructions":         "You must begin every reply with the word " + marker + ".",
	})
	var sessionID string
	until(10*time.Second, func(l string) bool {
		var f struct {
			SessionID string `json:"session_id"`
			Session   *struct {
				SessionID string `json:"session_id"`
			} `json:"session"`
		}
		_ = json.Unmarshal([]byte(l), &f)
		if f.Session != nil && f.Session.SessionID != "" {
			sessionID = f.Session.SessionID
		} else if f.SessionID != "" {
			sessionID = f.SessionID
		}
		return sessionID != ""
	})
	fmt.Println("session:", sessionID)
	if sessionID == "" {
		return
	}

	// Also try the field on the message itself, in case the prompt is per-turn.
	send(map[string]any{"v": 1, "id": "3", "req": "send_message",
		"session_id":           sessionID,
		"content":              "Say hello in five words.",
		"system_prompt":        "You must begin every reply with the word " + marker + ".",
		"append_system_prompt": "You must begin every reply with the word " + marker + ".",
	})

	var reply strings.Builder
	until(120*time.Second, func(l string) bool {
		var f struct {
			Ev    string `json:"ev"`
			Delta string `json:"delta"`
			Text  string `json:"text"`
		}
		_ = json.Unmarshal([]byte(l), &f)
		switch f.Ev {
		case "text_delta":
			reply.WriteString(f.Delta)
			reply.WriteString(f.Text)
		case "turn_done":
			return true
		}
		return false
	})

	answer := reply.String()
	fmt.Printf("reply: %q\n", answer)
	fmt.Println("honoured system prompt:", strings.Contains(strings.ToUpper(answer), marker))
}
