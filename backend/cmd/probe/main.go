// Command probe is the Phase 0 upstream reconnaissance tool required by the
// PRD. It verifies the harness API against the running jcode rather than
// trusting this repository's assumptions, and its output is the evidence behind
// docs/HARNESS_API_MAPPING.md.
//
// It is read-only by default. Pass -write to exercise create/send/cancel.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/harness"
)

func main() {
	write := flag.Bool("write", false, "exercise mutating operations (create session, send message)")
	socket := flag.String("socket", "", "harness API socket path (default: discovered)")
	timeout := flag.Duration("timeout", 90*time.Second, "overall probe timeout")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	if err := run(ctx, *socket, *write); err != nil {
		fmt.Fprintf(os.Stderr, "\nPROBE FAILED: %v\n", err)
		os.Exit(1)
	}
}

func step(format string, args ...any) {
	fmt.Printf("\n=== "+format+"\n", args...)
}

func run(ctx context.Context, socket string, write bool) error {
	step("1. socket discovery")
	if socket == "" {
		socket = harness.APISocketPath()
	}
	fmt.Printf("runtime dir : %s\n", harness.RuntimeDir())
	fmt.Printf("socket path : %s\n", socket)
	if st, err := os.Stat(socket); err != nil {
		fmt.Printf("socket stat : MISSING (%v)\n", err)
	} else {
		fmt.Printf("socket stat : present mode=%s\n", st.Mode())
	}

	step("2. handshake")
	unknown := map[string]int{}
	c, err := harness.Dial(ctx, harness.DialOptions{
		SocketPath: socket,
		ClientName: "equal-work-manager-probe/0.1.0",
		OnUnknownEvent: func(kind string, raw json.RawMessage) {
			unknown[kind]++
			fmt.Printf("  [unknown event] %s %s\n", kind, truncate(string(raw), 200))
		},
	})
	if err != nil {
		return err
	}
	defer c.Close()
	fmt.Printf("server       : %s\n", c.Server)
	fmt.Printf("version      : %d\n", c.Version)
	fmt.Printf("capabilities : %v\n", c.Capabilities)

	step("3. ping")
	if err := c.Ping(ctx); err != nil {
		return fmt.Errorf("ping: %w", err)
	}
	fmt.Println("pong ok")

	step("4. list_sessions")
	sessions, err := c.ListSessions(ctx, false)
	if err != nil {
		return fmt.Errorf("list_sessions: %w", err)
	}
	fmt.Printf("live sessions: %d\n", len(sessions))
	for i, s := range sessions {
		if i >= 10 {
			fmt.Printf("  ... %d more\n", len(sessions)-10)
			break
		}
		fmt.Printf("  %-40s status=%-12s bytes=%-9d dir=%s title=%q\n",
			s.SessionID, s.Status, s.TranscriptBytes, s.WorkingDir, s.Title)
	}
	archived, err := c.ListSessions(ctx, true)
	if err != nil {
		return fmt.Errorf("list_sessions(archived): %w", err)
	}
	fmt.Printf("incl archived: %d\n", len(archived))

	step("5. status vocabulary observed")
	statuses := map[string]int{}
	for _, s := range archived {
		statuses[s.Status]++
	}
	for k, v := range statuses {
		fmt.Printf("  %-16s %d\n", k, v)
	}

	if len(sessions) > 0 {
		target := sessions[0]

		step("6. peek_session (no attach) on %s", target.SessionID)
		peek, err := c.PeekSession(ctx, target.SessionID, 3)
		if err != nil {
			fmt.Printf("  peek failed: %v\n", err)
		} else {
			fmt.Printf("  %d messages\n", len(peek))
			for _, m := range peek {
				fmt.Printf("    %-9s %s\n", m.Role, truncate(m.Content, 100))
			}
		}

		step("7. attach_session + get_history + runtime_info")
		info, err := c.AttachSession(ctx, target.SessionID)
		if err != nil {
			fmt.Printf("  attach failed: %v\n", err)
		} else {
			fmt.Printf("  attached: status=%s title=%q dir=%s\n", info.Status, info.Title, info.WorkingDir)

			hist, err := c.GetHistory(ctx, target.SessionID)
			if err != nil {
				fmt.Printf("  history failed: %v\n", err)
			} else {
				fmt.Printf("  history: %d messages\n", len(hist))
				roles := map[string]int{}
				for _, m := range hist {
					roles[m.Role]++
				}
				fmt.Printf("  roles: %v\n", roles)
			}

			ri, err := c.GetRuntimeInfo(ctx, target.SessionID)
			if err != nil {
				fmt.Printf("  runtime_info failed: %v\n", err)
			} else {
				avail := 0
				for _, r := range ri.Routes {
					if r.Available {
						avail++
					}
				}
				fmt.Printf("  provider=%s model=%s routes=%d available=%d\n",
					ri.Provider, ri.Model, len(ri.Routes), avail)
			}

			models, current, err := c.ListModels(ctx, target.SessionID)
			if err != nil {
				fmt.Printf("  list_models failed: %v\n", err)
			} else {
				fmt.Printf("  models=%d current=%s\n", len(models), current)
			}

			step("8. second attach on same connection (is one-per-connection real?)")
			if len(sessions) > 1 {
				other := sessions[1]
				if _, err := c.AttachSession(ctx, other.SessionID); err != nil {
					fmt.Printf("  second attach rejected: %v\n", err)
				} else {
					fmt.Printf("  second attach ACCEPTED (%s) -> re-attach replaces\n", other.SessionID)
					if _, err := c.AttachSession(ctx, target.SessionID); err != nil {
						fmt.Printf("  re-attach to original failed: %v\n", err)
					}
				}
			} else {
				fmt.Println("  skipped: need 2+ sessions")
			}
		}
	}

	step("9. error mapping: unknown session and unknown request")
	if _, err := c.AttachSession(ctx, "definitely-not-a-session"); err != nil {
		var he *harness.Error
		if asHarness(err, &he) {
			fmt.Printf("  unknown session -> code=%q message=%q\n", he.Code, he.Message)
		} else {
			fmt.Printf("  unknown session -> %v\n", err)
		}
	} else {
		fmt.Println("  unknown session ACCEPTED (unexpected)")
	}
	if f, err := c.Do(ctx, harness.Request{"req": "no_such_request_xyz"}); err != nil {
		var he *harness.Error
		if asHarness(err, &he) {
			fmt.Printf("  unknown request -> code=%q message=%q\n", he.Code, he.Message)
		} else {
			fmt.Printf("  unknown request -> %v\n", err)
		}
	} else {
		fmt.Printf("  unknown request ACCEPTED -> %s (unexpected)\n", f.Ev)
	}

	if write {
		step("10. create_session + send_message + observe stream")
		wd, _ := os.Getwd()
		created, err := c.CreateSession(ctx, wd)
		if err != nil {
			return fmt.Errorf("create_session: %w", err)
		}
		fmt.Printf("  created %s status=%s dir=%s\n", created.SessionID, created.Status, created.WorkingDir)

		if err := c.SendMessage(created.SessionID, "Reply with exactly: PROBE_OK", false); err != nil {
			return fmt.Errorf("send_message: %w", err)
		}
		fmt.Println("  sent; observing events (60s budget)")

		deadline := time.After(60 * time.Second)
		order := []string{}
		var text string
	loop:
		for {
			select {
			case f, ok := <-c.Events():
				if !ok {
					fmt.Println("  event stream closed")
					break loop
				}
				order = append(order, f.Ev)
				switch f.Ev {
				case harness.EvTextDelta:
					text += f.Text
				case harness.EvToolStart:
					fmt.Printf("    tool_start %s (%s)\n", f.Name, f.CallID)
				case harness.EvToolDone:
					fmt.Printf("    tool_done  %s err=%q out=%s\n", f.Name, f.Error, truncate(f.Output(), 80))
				case harness.EvTokenUsage:
					fmt.Printf("    usage in=%d out=%d cache_read=%d\n", f.Input, f.OutputTokens(), f.CacheReadInput)
				case harness.EvSessionStatus:
					fmt.Printf("    session_status %s\n", f.Status)
				case harness.EvModelInfo:
					fmt.Printf("    model_info %s/%s\n", f.Provider, f.Model)
				case harness.EvMessageAccepted:
					fmt.Println("    message_accepted")
				case harness.EvTurnDone:
					fmt.Println("    turn_done")
					break loop
				case harness.EvError:
					fmt.Printf("    error %s: %s\n", f.Code, f.Message)
				}
			case <-deadline:
				fmt.Println("  budget exhausted without turn_done")
				break loop
			}
		}
		fmt.Printf("  event order: %v\n", order)
		fmt.Printf("  assistant text: %s\n", truncate(text, 200))

		step("11. history of the new session includes the exchange")
		hist, err := c.GetHistory(ctx, created.SessionID)
		if err != nil {
			fmt.Printf("  history failed: %v\n", err)
		} else {
			fmt.Printf("  %d messages\n", len(hist))
			for _, m := range hist {
				fmt.Printf("    %-9s %s\n", m.Role, truncate(m.Content, 100))
			}
		}

		step("12. cancel (idle session) + archive cleanup")
		if err := c.Cancel(ctx, created.SessionID); err != nil {
			fmt.Printf("  cancel on idle session -> %v\n", err)
		} else {
			fmt.Println("  cancel accepted on idle session")
		}
		if err := c.ArchiveSession(ctx, created.SessionID); err != nil {
			fmt.Printf("  archive failed: %v\n", err)
		} else {
			fmt.Printf("  archived probe session %s (transcript retained)\n", created.SessionID)
		}
	} else {
		step("10-12. skipped (read-only; pass -write to exercise)")
	}

	step("summary")
	fmt.Printf("unknown event kinds seen: %v\n", unknown)
	fmt.Println("PROBE OK")
	return nil
}

func asHarness(err error, target **harness.Error) bool {
	he, ok := err.(*harness.Error)
	if ok {
		*target = he
	}
	return ok
}

func truncate(s string, n int) string {
	s = string([]rune(s))
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
