// Command unarchive restores archived sessions by id. It exists because
// archive_session is the only Manager-visible operation that changes what the
// user sees by default, and a mistake needs a one-command undo.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/harness"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	c, err := harness.Dial(ctx, harness.DialOptions{ClientName: "equal-work-manager-unarchive/0.1.0"})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer c.Close()

	for _, id := range os.Args[1:] {
		if err := c.RestoreSession(ctx, id); err != nil {
			fmt.Printf("restore %s FAILED: %v\n", id, err)
		} else {
			fmt.Printf("restored %s\n", id)
		}
	}

	all, err := c.ListSessions(ctx, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	archived := 0
	for _, s := range all {
		if s.Archived {
			archived++
			fmt.Printf("still archived: %s\n", s.SessionID)
		}
	}
	fmt.Printf("archived: %d of %d sessions\n", archived, len(all))
}
