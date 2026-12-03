// Command check-attach-side-effect answers whether attaching to a session changes
// its reported working_dir.
//
// The concern is concrete: after a run of check-concurrency, sessions that
// previously reported a project directory began reporting /private/tmp. If merely
// attaching re-homes a session, the Manager would be corrupting jcode state just
// by displaying it, which would violate the whole premise of the product.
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

func dirOf(ctx context.Context, c *harness.Client, id string) (string, error) {
	list, err := c.ListSessions(ctx, true)
	if err != nil {
		return "", err
	}
	for _, s := range list {
		if s.SessionID == id {
			return s.WorkingDir, nil
		}
	}
	return "", fmt.Errorf("session %s not listed", id)
}

func run(ctx context.Context) error {
	observer, err := harness.Dial(ctx, harness.DialOptions{ClientName: "jcm-sideeffect-observer"})
	if err != nil {
		return err
	}
	defer observer.Close()

	// Find a session that currently reports a real project directory.
	list, err := observer.ListSessions(ctx, false)
	if err != nil {
		return err
	}
	var target harness.SessionInfo
	for _, s := range list {
		if s.WorkingDir != "" && s.WorkingDir != "/tmp" && s.WorkingDir != "/private/tmp" {
			target = s
			break
		}
	}
	if target.SessionID == "" {
		fmt.Println("no session with a project directory available; cannot test")
		return nil
	}
	fmt.Printf("target       : %s\n", target.SessionID)
	fmt.Printf("dir before   : %s\n\n", target.WorkingDir)

	// Attach exactly the way a Watcher does, and nothing else.
	attacher, err := harness.Dial(ctx, harness.DialOptions{ClientName: "jcm-sideeffect-attacher"})
	if err != nil {
		return err
	}
	if _, err := attacher.AttachSession(ctx, target.SessionID); err != nil {
		return fmt.Errorf("attach: %w", err)
	}
	fmt.Println("attached (no create_session, no working_dir sent)")

	afterAttach, err := dirOf(ctx, observer, target.SessionID)
	if err != nil {
		return err
	}
	fmt.Printf("dir after attach: %s\n", afterAttach)
	if afterAttach != target.WorkingDir {
		fmt.Printf("\nATTACH MUTATES working_dir: %q -> %q\n", target.WorkingDir, afterAttach)
		return fmt.Errorf("attaching changed the session's working directory")
	}

	// Also check get_history and get_runtime_info, which the Watcher issues on open.
	if _, err := attacher.GetHistory(ctx, target.SessionID); err != nil {
		fmt.Printf("get_history: %v\n", err)
	}
	if _, err := attacher.GetRuntimeInfo(ctx, target.SessionID); err != nil {
		fmt.Printf("get_runtime_info: %v\n", err)
	}
	afterReads, err := dirOf(ctx, observer, target.SessionID)
	if err != nil {
		return err
	}
	fmt.Printf("dir after reads : %s\n", afterReads)

	if err := attacher.DetachSession(ctx, target.SessionID); err != nil {
		fmt.Printf("detach: %v\n", err)
	}
	_ = attacher.Close()

	afterDetach, err := dirOf(ctx, observer, target.SessionID)
	if err != nil {
		return err
	}
	fmt.Printf("dir after detach: %s\n", afterDetach)

	if afterReads != target.WorkingDir || afterDetach != target.WorkingDir {
		return fmt.Errorf("a read-only open changed working_dir")
	}

	fmt.Println("\nopening a session does NOT change its working directory")

	// Now the other hypothesis: create_session on a connection re-homes whatever
	// session that connection ends up owning. Probe 3 already showed create is
	// per-connection; this confirms it can move an *existing* session's directory.
	fmt.Println("\n--- does create_session re-home the connection's session?")
	creator, err := harness.Dial(ctx, harness.DialOptions{ClientName: "jcm-sideeffect-creator"})
	if err != nil {
		return err
	}
	defer creator.Close()

	first, err := os.MkdirTemp("", "jcm-side-a-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(first)
	second, err := os.MkdirTemp("", "jcm-side-b-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(second)

	created, err := creator.CreateSession(ctx, first)
	if err != nil {
		return err
	}
	dir1, _ := dirOf(ctx, observer, created.SessionID)
	fmt.Printf("created %s in %s\n", created.SessionID, dir1)

	if _, err := creator.CreateSession(ctx, second); err != nil {
		return err
	}
	dir2, _ := dirOf(ctx, observer, created.SessionID)
	fmt.Printf("after a second create on the same connection: %s\n", dir2)

	if dir1 != dir2 {
		fmt.Println("\nCONFIRMED: create_session re-homes the connection's existing session.")
		fmt.Println("So any tool that calls create_session repeatedly on one connection")
		fmt.Println("moves that session's working directory. The Manager avoids this by")
		fmt.Println("using a dedicated connection per created session.")
	}

	if err := creator.ArchiveSession(ctx, created.SessionID); err != nil {
		fmt.Printf("cleanup archive: %v\n", err)
	}
	return nil
}
