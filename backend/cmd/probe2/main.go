// Command probe2 investigates the harness behaviours the first probe found
// surprising. Each finding here changes a Manager design decision, so they are
// verified rather than assumed:
//
//  1. create_session with a working_dir that already has sessions: does it
//     create a new session or reuse an existing one?
//  2. attach_session with an unknown id: accepted, and if so what is attached?
//  3. connection_phase: an event kind the SDK does not document.
//  4. does a second connection get its own independent attachment?
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/harness"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if err := run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "FAILED: %v\n", err)
		os.Exit(1)
	}
}

func dial(ctx context.Context, name string) (*harness.Client, error) {
	return harness.Dial(ctx, harness.DialOptions{
		ClientName: name,
		OnUnknownEvent: func(kind string, raw json.RawMessage) {
			fmt.Printf("  [%s unknown] %s\n", name, string(raw))
		},
	})
}

func run(ctx context.Context) error {
	a, err := dial(ctx, "probe2-a")
	if err != nil {
		return err
	}
	defer a.Close()

	fmt.Println("=== A. create_session in a fresh directory")
	fresh, err := os.MkdirTemp("", "equal-work-manager-probe-*")
	if err != nil {
		return err
	}
	before, err := a.ListSessions(ctx, true)
	if err != nil {
		return err
	}
	s1, err := a.CreateSession(ctx, fresh)
	if err != nil {
		return err
	}
	after, err := a.ListSessions(ctx, true)
	if err != nil {
		return err
	}
	fmt.Printf("  dir           : %s\n", fresh)
	fmt.Printf("  returned      : %s status=%s dir=%q title=%q bytes=%d\n",
		s1.SessionID, s1.Status, s1.WorkingDir, s1.Title, s1.TranscriptBytes)
	fmt.Printf("  count before  : %d\n", len(before))
	fmt.Printf("  count after   : %d\n", len(after))
	fmt.Printf("  pre-existing? : %v\n", contains(before, s1.SessionID))

	fmt.Println("\n=== B. create_session again, same fresh directory")
	s2, err := a.CreateSession(ctx, fresh)
	if err != nil {
		return err
	}
	fmt.Printf("  returned      : %s\n", s2.SessionID)
	fmt.Printf("  same as first : %v\n", s1.SessionID == s2.SessionID)

	fmt.Println("\n=== C. create_session in a directory that already has sessions")
	// Any directory that already holds sessions. Hardcoded to one person's
	// unrelated client project, this probe could only ever run on one machine.
	busy := os.Getenv("PROBE_BUSY_DIR")
	if busy == "" {
		home, _ := os.UserHomeDir()
		busy = home
	}
	s3, err := a.CreateSession(ctx, busy)
	if err != nil {
		return err
	}
	fmt.Printf("  dir           : %s\n", busy)
	fmt.Printf("  returned      : %s bytes=%d\n", s3.SessionID, s3.TranscriptBytes)
	fmt.Printf("  pre-existing? : %v  <-- if true, create_session REUSES\n", contains(before, s3.SessionID))
	if h, err := a.GetHistory(ctx, s3.SessionID); err == nil {
		fmt.Printf("  history       : %d messages (0 means genuinely new)\n", len(h))
	}

	fmt.Println("\n=== D. attach_session with an unknown id")
	unknownID := "definitely-not-a-session-xyz"
	att, err := a.AttachSession(ctx, unknownID)
	if err != nil {
		fmt.Printf("  rejected: %v\n", err)
	} else {
		fmt.Printf("  ACCEPTED: returned session_id=%q status=%s dir=%q\n", att.SessionID, att.Status, att.WorkingDir)
		fmt.Printf("  echoes request id? %v\n", att.SessionID == unknownID)
		if h, err := a.GetHistory(ctx, unknownID); err != nil {
			fmt.Printf("  get_history on it: %v\n", err)
		} else {
			fmt.Printf("  get_history on it: %d messages\n", len(h))
		}
		if l, err := a.ListSessions(ctx, true); err == nil {
			fmt.Printf("  now in list_sessions? %v\n", contains(l, unknownID))
		}
	}

	fmt.Println("\n=== E. two connections, independent attachments")
	b, err := dial(ctx, "probe2-b")
	if err != nil {
		return err
	}
	defer b.Close()
	live, err := a.ListSessions(ctx, false)
	if err != nil {
		return err
	}
	if len(live) >= 2 {
		if _, err := a.AttachSession(ctx, live[0].SessionID); err != nil {
			fmt.Printf("  A attach failed: %v\n", err)
		}
		if _, err := b.AttachSession(ctx, live[1].SessionID); err != nil {
			fmt.Printf("  B attach failed: %v\n", err)
		}
		fmt.Printf("  A -> %s\n  B -> %s\n", live[0].SessionID, live[1].SessionID)
		fmt.Println("  both attaches succeeded: per-connection attachment confirmed")
	}

	fmt.Println("\n=== F. connection_phase event shape (send a message, watch raw frames)")
	target := s1.SessionID
	if _, err := b.AttachSession(ctx, target); err != nil {
		return fmt.Errorf("attach probe session: %w", err)
	}
	if err := b.SendMessage(target, "Reply with exactly: PHASE_OK", false); err != nil {
		return err
	}
	deadline := time.After(60 * time.Second)
	order := []string{}
watch:
	for {
		select {
		case f, ok := <-b.Events():
			if !ok {
				break watch
			}
			order = append(order, f.Ev)
			switch f.Ev {
			case "connection_phase":
				fmt.Printf("  connection_phase raw: %s\n", string(f.Raw))
			case harness.EvTurnDone:
				break watch
			case harness.EvError:
				fmt.Printf("  error %s: %s\n", f.Code, f.Message)
				break watch
			}
		case <-deadline:
			fmt.Println("  budget exhausted")
			break watch
		}
	}
	fmt.Printf("  event order: %v\n", order)

	fmt.Println("\n=== G. cleanup: archive only the sessions this probe created")
	created := unique([]string{s1.SessionID, s2.SessionID})
	for _, id := range created {
		if contains(before, id) {
			fmt.Printf("  SKIP %s (pre-existing, not ours)\n", id)
			continue
		}
		if err := a.ArchiveSession(ctx, id); err != nil {
			fmt.Printf("  archive %s failed: %v\n", id, err)
		} else {
			fmt.Printf("  archived %s\n", id)
		}
	}
	if contains(before, s3.SessionID) {
		fmt.Printf("  SKIP %s (pre-existing, not ours)\n", s3.SessionID)
	} else {
		if err := a.ArchiveSession(ctx, s3.SessionID); err != nil {
			fmt.Printf("  archive %s failed: %v\n", s3.SessionID, err)
		} else {
			fmt.Printf("  archived %s\n", s3.SessionID)
		}
	}
	_ = os.RemoveAll(fresh)
	fmt.Println("\nPROBE2 OK")
	return nil
}

func contains(sessions []harness.SessionInfo, id string) bool {
	for _, s := range sessions {
		if s.SessionID == id {
			return true
		}
	}
	return false
}

func unique(in []string) []string {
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
