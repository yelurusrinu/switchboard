// Command inspect-history prints the shape of persisted tool messages, to
// determine what a transcript can honestly show for historical tool calls.
//
// The live tool_done event carries a name; a persisted "tool" role message may
// carry only output. The UI must not invent a name it was never given.
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/harness"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	c, err := harness.Dial(ctx, harness.DialOptions{ClientName: "equal-work-manager-inspect/0.1.0"})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer c.Close()

	sessions, err := c.ListSessions(ctx, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	// Pick a session with a substantial transcript, which is most likely to
	// contain tool messages.
	var target harness.SessionInfo
	for _, s := range sessions {
		if s.TranscriptBytes > target.TranscriptBytes {
			target = s
		}
	}
	fmt.Printf("session: %s (%d bytes)\n\n", target.SessionID, target.TranscriptBytes)

	if _, err := c.AttachSession(ctx, target.SessionID); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	history, err := c.GetHistory(ctx, target.SessionID)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	shown := 0
	for _, m := range history {
		if m.Role != "tool" {
			continue
		}
		shown++
		if shown > 6 {
			break
		}
		content := strings.ReplaceAll(m.Content, "\n", " ")
		if len(content) > 220 {
			content = content[:220] + "…"
		}
		fmt.Printf("tool message %d:\n  %s\n\n", shown, content)
	}
	if shown == 0 {
		fmt.Println("no tool-role messages in this transcript")
	}
}
