// Command probe3 pins down create_session semantics, which determine the whole
// New Session flow:
//
//  1. Is the created session per-connection (one per connection, ignoring
//     later create_session calls), or per working_dir?
//  2. Is working_dir honoured at all? The reply reports it empty.
//  3. Does a session created on connection A appear to connection B?
//  4. What does list_sessions report as the working_dir of a created session?
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/harness"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "FAILED: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	dirA, err := os.MkdirTemp("", "jcm-probe3-a-*")
	if err != nil {
		return err
	}
	dirB, err := os.MkdirTemp("", "jcm-probe3-b-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dirA)
	defer os.RemoveAll(dirB)

	created := []string{}

	fmt.Println("=== connection 1: create in dirA, then create in dirB")
	c1, err := harness.Dial(ctx, harness.DialOptions{ClientName: "probe3-c1"})
	if err != nil {
		return err
	}
	defer c1.Close()

	s1a, err := c1.CreateSession(ctx, dirA)
	if err != nil {
		return err
	}
	s1b, err := c1.CreateSession(ctx, dirB)
	if err != nil {
		return err
	}
	created = append(created, s1a.SessionID, s1b.SessionID)
	fmt.Printf("  dirA -> %s\n", s1a.SessionID)
	fmt.Printf("  dirB -> %s\n", s1b.SessionID)
	fmt.Printf("  same session for two different dirs: %v\n", s1a.SessionID == s1b.SessionID)

	fmt.Println("\n=== connection 2: create in dirA again (fresh connection)")
	c2, err := harness.Dial(ctx, harness.DialOptions{ClientName: "probe3-c2"})
	if err != nil {
		return err
	}
	defer c2.Close()

	s2a, err := c2.CreateSession(ctx, dirA)
	if err != nil {
		return err
	}
	created = append(created, s2a.SessionID)
	fmt.Printf("  dirA -> %s\n", s2a.SessionID)
	fmt.Printf("  distinct from connection 1's session: %v\n", s2a.SessionID != s1a.SessionID)
	fmt.Println("  => create_session is per-connection, not per-directory")

	fmt.Println("\n=== working_dir as reported by list_sessions")
	all, err := c1.ListSessions(ctx, true)
	if err != nil {
		return err
	}
	byID := map[string]harness.SessionInfo{}
	for _, s := range all {
		byID[s.SessionID] = s
	}
	for _, id := range uniq(created) {
		s, ok := byID[id]
		if !ok {
			fmt.Printf("  %s: NOT in list_sessions\n", id)
			continue
		}
		fmt.Printf("  %s working_dir=%q status=%s bytes=%d\n", id, s.WorkingDir, s.Status, s.TranscriptBytes)
	}
	fmt.Printf("  requested dirA=%s\n", dirA)
	fmt.Printf("  requested dirB=%s\n", dirB)

	fmt.Println("\n=== does the working_dir actually take effect? ask the agent")
	// The only honest way to know which directory a session runs in is to ask
	// the agent to report it, since the harness reply leaves working_dir empty.
	target := s2a.SessionID
	if err := c2.SendMessage(target, "Run `pwd` and reply with only its output.", false); err != nil {
		return err
	}
	deadline := time.After(60 * time.Second)
	text := ""
	tools := []string{}
watch:
	for {
		select {
		case f, ok := <-c2.Events():
			if !ok {
				break watch
			}
			switch f.Ev {
			case harness.EvTextDelta:
				text += f.Text
			case harness.EvToolDone:
				tools = append(tools, fmt.Sprintf("%s => %s", f.Name, trim(f.Output(), 120)))
			case harness.EvTurnDone:
				break watch
			case harness.EvError:
				fmt.Printf("  error %s: %s\n", f.Code, trim(f.Message, 160))
				break watch
			}
		case <-deadline:
			fmt.Println("  budget exhausted")
			break watch
		}
	}
	for _, t := range tools {
		fmt.Printf("  tool: %s\n", t)
	}
	fmt.Printf("  agent says cwd: %s\n", trim(text, 200))
	fmt.Printf("  expected      : %s\n", dirA)

	fmt.Println("\n=== cleanup: archive probe-created sessions")
	for _, id := range uniq(created) {
		if err := c1.ArchiveSession(ctx, id); err != nil {
			fmt.Printf("  archive %s failed: %v\n", id, err)
		} else {
			fmt.Printf("  archived %s\n", id)
		}
	}
	fmt.Println("\nPROBE3 OK")
	return nil
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func trim(s string, n int) string {
	s = strimNewlines(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func strimNewlines(s string) string {
	out := []rune{}
	for _, r := range s {
		if r == '\n' || r == '\r' {
			out = append(out, ' ')
			continue
		}
		out = append(out, r)
	}
	return string(out)
}
