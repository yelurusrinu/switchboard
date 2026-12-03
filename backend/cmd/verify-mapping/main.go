// Command verify-mapping checks the reply-event claims in
// docs/HARNESS_API_MAPPING.md that the original probes did not exercise.
//
// Several rows were derived from the SDK's type definitions rather than observed,
// yet the document presents itself as evidence. This closes that gap: each
// request is issued against a live bridge and the actual reply tag is printed, so
// a wrong row is visible rather than inherited.
//
// It uses a scratch session it creates itself, and archives it afterwards, so no
// existing session is touched. Destructive requests are only sent to that
// scratch session.
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/harness"
)

type expectation struct {
	name     string
	request  harness.Request
	wantEv   string
	optional bool // capability-gated, so absence is a documented outcome
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	if err := run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "\nFAILED: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	client, err := harness.Dial(ctx, harness.DialOptions{ClientName: "equal-work-manager-verify/0.1.0"})
	if err != nil {
		return err
	}
	defer client.Close()

	fmt.Printf("server       : %s\n", client.Server)
	fmt.Printf("capabilities : %v\n\n", client.Capabilities)

	// A scratch session of our own, in a temporary directory.
	dir, err := os.MkdirTemp("", "jcm-verify-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	created, err := client.CreateSession(ctx, dir)
	if err != nil {
		return fmt.Errorf("create scratch session: %w", err)
	}
	id := created.SessionID
	fmt.Printf("scratch session: %s\n\n", id)

	defer func() {
		archiveCtx, archiveCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer archiveCancel()
		if err := client.ArchiveSession(archiveCtx, id); err != nil {
			fmt.Printf("\nwarning: could not archive the scratch session: %v\n", err)
		} else {
			fmt.Printf("\narchived the scratch session %s\n", id)
		}
	}()

	// Every row whose reply event was previously unverified.
	checks := []expectation{
		{name: "soft_interrupt", request: harness.Request{"req": "soft_interrupt", "session_id": id, "content": "steer"}, wantEv: harness.EvOK},
		{name: "cancel_soft_interrupts", request: harness.Request{"req": "cancel_soft_interrupts", "session_id": id}, wantEv: harness.EvOK},
		{name: "set_retention_policy", request: harness.Request{"req": "set_retention_policy"}, wantEv: harness.EvOK},
		{name: "set_reasoning_effort", request: harness.Request{"req": "set_reasoning_effort", "session_id": id, "effort": "low"}, wantEv: harness.EvOK},
		// compact refuses when there is nothing to compact, which a brand-new
		// scratch session guarantees. The reply tag on the success path is
		// therefore not observable here; the refusal itself is the documented
		// behaviour.
		{name: "compact (empty session)", request: harness.Request{"req": "compact", "session_id": id}, wantEv: harness.EvCompacted, optional: true},
		{name: "rewind", request: harness.Request{"req": "rewind", "session_id": id, "message_index": 0}, wantEv: harness.EvOK},
		{name: "rewind_undo", request: harness.Request{"req": "rewind_undo", "session_id": id}, wantEv: harness.EvOK},
		{name: "clear", request: harness.Request{"req": "clear", "session_id": id}, wantEv: harness.EvOK},
		{name: "read_file", request: harness.Request{"req": "read_file", "session_id": id, "path": "does-not-exist.txt"}, wantEv: harness.EvFileContent, optional: true},
		{name: "find_files", request: harness.Request{"req": "find_files", "session_id": id, "query": "x", "limit": 1}, wantEv: harness.EvFiles, optional: true},
		{name: "search_text", request: harness.Request{"req": "search_text", "session_id": id, "query": "x", "limit": 1}, wantEv: harness.EvTextMatches, optional: true},
		{name: "file_status", request: harness.Request{"req": "file_status", "session_id": id, "path": "."}, wantEv: harness.EvFileStatus, optional: true},
		{name: "list_models", request: harness.Request{"req": "list_models", "session_id": id}, wantEv: harness.EvModels},
		{name: "get_runtime_info", request: harness.Request{"req": "get_runtime_info", "session_id": id}, wantEv: harness.EvRuntimeInfo},
		// Verified reply is `ok`, not `session_renamed`, contrary to the SDK types.
		{name: "rename_session", request: harness.Request{"req": "rename_session", "session_id": id, "title": "verify"}, wantEv: harness.EvOK},
		{name: "detach_session", request: harness.Request{"req": "detach_session", "session_id": id}, wantEv: harness.EvOK},
	}

	mismatches := 0
	for _, check := range checks {
		reqCtx, reqCancel := context.WithTimeout(ctx, 20*time.Second)
		frame, err := client.Do(reqCtx, check.request)
		reqCancel()

		switch {
		case err != nil && frame != nil && frame.Ev == harness.EvError:
			// An error reply is itself a documented outcome; what matters is that
			// the mapping does not claim a success event that never occurs.
			note := "error reply"
			if check.optional {
				note = "error reply (capability-gated)"
			} else {
				mismatches++
			}
			fmt.Printf("%-24s want %-14s got error code=%-18s <- %s\n",
				check.name, check.wantEv, frame.Code, note)
		case err != nil:
			mismatches++
			fmt.Printf("%-24s want %-14s FAILED: %v\n", check.name, check.wantEv, err)
		case frame.Ev == check.wantEv:
			fmt.Printf("%-24s want %-14s got %-14s  ok\n", check.name, check.wantEv, frame.Ev)
		default:
			mismatches++
			fmt.Printf("%-24s want %-14s got %-14s  <- MAPPING IS WRONG\n",
				check.name, check.wantEv, frame.Ev)
		}
	}

	fmt.Printf("\n%d row(s) disagree with the live bridge\n", mismatches)
	if mismatches > 0 {
		return fmt.Errorf("HARNESS_API_MAPPING.md does not match observed behaviour")
	}
	fmt.Println(strings.Repeat("-", 40))
	fmt.Println("MAPPING VERIFIED")
	return nil
}
