// Command count answers a direct question: how many sessions does jcode itself
// report, and how do they break down?
//
// The user has ~15 sessions they consider active, but the Manager's sidebar showed
// 573. This asks the harness directly rather than reasoning about the UI, so the
// answer comes from jcode and not from our own aggregation.
package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/harness"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	conn, err := harness.Dial(ctx, harness.DialOptions{SocketPath: os.Getenv("JCODE_SOCKET")})
	if err != nil {
		fmt.Println("dial:", err)
		return
	}
	defer conn.Close()

	for _, includeArchived := range []bool{false, true} {
		list, err := conn.ListSessions(ctx, includeArchived)
		if err != nil {
			fmt.Println("list:", err)
			return
		}
		fmt.Printf("\n=== include_archived=%v: jcode reports %d sessions\n", includeArchived, len(list))

		byStatus := map[string]int{}
		archived := 0
		for _, s := range list {
			status := s.Status
			if status == "" {
				status = "(empty)"
			}
			byStatus[status]++
			if s.Archived {
				archived++
			}
		}
		fmt.Printf("    archived flag set on %d\n", archived)

		keys := make([]string, 0, len(byStatus))
		for k := range byStatus {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Printf("    status %-22s %d\n", k, byStatus[k])
		}
	}

	// SessionInfo carries no created/last-activity timestamp, so "active" cannot be
	// derived from age here. The raw wire check lives in probe-raw.py.
}
