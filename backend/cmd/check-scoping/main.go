// Command check-scoping determines which harness requests need an attached
// connection and which work on any connection.
//
// This matters because the Manager routes some operations over a control
// connection that is deliberately never attached. rename_session turned out to be
// session-scoped, so it returned unknown_session in production. Any other request
// with the same property is the same bug waiting to happen.
package main

import (
	"context"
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

func run(ctx context.Context) error {
	// One connection creates a scratch session and stays attached to it.
	owner, err := harness.Dial(ctx, harness.DialOptions{ClientName: "jcm-scoping-owner"})
	if err != nil {
		return err
	}
	defer owner.Close()

	dir, err := os.MkdirTemp("", "jcm-scoping-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	created, err := owner.CreateSession(ctx, dir)
	if err != nil {
		return err
	}
	id := created.SessionID
	fmt.Printf("scratch session: %s\n\n", id)

	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := owner.ArchiveSession(cleanupCtx, id); err != nil {
			fmt.Printf("\nwarning: could not archive scratch session: %v\n", err)
		} else {
			fmt.Printf("\narchived scratch session %s\n", id)
		}
	}()

	// A second connection, never attached: this is exactly the Manager's control
	// connection.
	control, err := harness.Dial(ctx, harness.DialOptions{ClientName: "jcm-scoping-control"})
	if err != nil {
		return err
	}
	defer control.Close()

	requests := []struct {
		name string
		req  harness.Request
	}{
		{"list_sessions", harness.Request{"req": "list_sessions"}},
		{"peek_session", harness.Request{"req": "peek_session", "session_id": id, "limit": 1}},
		{"archive_session", harness.Request{"req": "archive_session", "session_id": id}},
		{"restore_session", harness.Request{"req": "restore_session", "session_id": id}},
		{"rename_session", harness.Request{"req": "rename_session", "session_id": id, "title": "scoping"}},
		{"set_retention_policy", harness.Request{"req": "set_retention_policy"}},
		{"get_history", harness.Request{"req": "get_history", "session_id": id}},
		{"list_models", harness.Request{"req": "list_models", "session_id": id}},
		{"get_runtime_info", harness.Request{"req": "get_runtime_info", "session_id": id}},
		{"cancel", harness.Request{"req": "cancel", "session_id": id}},
		{"ping", harness.Request{"req": "ping"}},
	}

	fmt.Printf("%-22s %-28s %s\n", "request", "on an unattached connection", "verdict")
	fmt.Println("-------------------------------------------------------------------------")

	needsAttachment := []string{}
	for _, r := range requests {
		reqCtx, reqCancel := context.WithTimeout(ctx, 15*time.Second)
		frame, err := control.Do(reqCtx, r.req)
		reqCancel()

		result := "ok"
		verdict := "works unattached"
		if err != nil {
			var he *harness.Error
			if asHarness(err, &he) {
				result = "error " + he.Code
				if he.Code == harness.ErrUnknownSession {
					verdict = "NEEDS ATTACHMENT"
					needsAttachment = append(needsAttachment, r.name)
				} else {
					verdict = "refused for another reason"
				}
			} else {
				result = err.Error()
				verdict = "transport failure"
			}
		} else if frame != nil {
			result = frame.Ev
		}
		fmt.Printf("%-22s %-28s %s\n", r.name, result, verdict)
	}

	fmt.Printf("\nrequests that require an attached connection: %v\n", needsAttachment)
	fmt.Println("The Manager must route each of these through a Watcher, not the control connection.")
	return nil
}

func asHarness(err error, target **harness.Error) bool {
	for err != nil {
		if he, ok := err.(*harness.Error); ok {
			*target = he
			return true
		}
		unwrapper, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = unwrapper.Unwrap()
	}
	return false
}
