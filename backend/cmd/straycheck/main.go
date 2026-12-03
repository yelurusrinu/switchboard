// Command straycheck measures how many sessions the Manager causes jcode to
// create that the user never asked for.
//
// jcode creates a session on the first attach_session of every new connection,
// and also whenever the requested session does not exist: attach answers with a
// brand new session rather than an error. Measured on this machine, the Manager
// used to dial per watcher and close on stop, which produced 262 unwanted
// sessions in one day out of 1,264 files total.
//
// Three paths are measured, because each has a different cause:
//   - opening sessions that attach normally,
//   - opening one a jcode window holds, which refuses and drops the connection,
//   - opening one that does not exist, which is what a stale link or a typo does.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/harness"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

func count() int {
	home, _ := os.UserHomeDir()
	files, _ := filepath.Glob(filepath.Join(home, ".jcode", "sessions", "*.json"))
	return len(files)
}

type phase struct {
	name    string
	created int
	allowed int
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	supervisor := harness.NewSupervisor(harness.SupervisorOptions{Logger: log})
	service := sessions.NewService(supervisor, events.NewBus(), log)
	if err := service.Start(ctx); err != nil {
		fmt.Println("start:", err)
		os.Exit(1)
	}
	defer service.Shutdown()

	list, err := service.List(ctx, sessions.ListOptions{OnlyActive: true, Limit: 40})
	if err != nil {
		fmt.Println("list:", err)
		os.Exit(1)
	}

	var openable []string
	var inUse string
	for _, item := range list.Items {
		if len(openable) >= 4 && inUse != "" {
			break
		}
		if item.State != sessions.StateIdle {
			continue
		}
		if _, err := service.Open(ctx, item.SessionID); err != nil {
			if inUse == "" {
				inUse = item.SessionID
			}
			continue
		}
		service.Close(item.SessionID)
		if len(openable) < 4 {
			openable = append(openable, item.SessionID)
		}
	}
	if len(openable) < 2 {
		fmt.Println("need at least two attachable sessions to measure with")
		os.Exit(1)
	}

	// Warm up until the pool has a connection for each session that will be
	// opened. The first open of each is a genuine, one-time cost: a connection
	// has to exist before it can be reused, and jcode charges a session for
	// every connection's first attach. What is being measured is the steady
	// state, which is what a user actually experiences after the first click.
	for _, id := range openable {
		if _, err := service.Open(ctx, id); err == nil {
			service.Close(id)
		}
	}
	time.Sleep(2 * time.Second)

	var phases []phase

	measure := func(name string, allowed int, body func()) {
		before := count()
		body()
		time.Sleep(2 * time.Second)
		phases = append(phases, phase{name: name, created: count() - before, allowed: allowed})
	}

	measure("12 open/close cycles on real sessions", 0, func() {
		for range 3 {
			for _, id := range openable {
				if _, err := service.Open(ctx, id); err != nil {
					continue
				}
				service.Close(id)
			}
			time.Sleep(1200 * time.Millisecond)
		}
	})

	if inUse != "" {
		measure("5 opens of a session held by a jcode window", 0, func() {
			for range 5 {
				_, _ = service.Open(ctx, inUse)
				time.Sleep(300 * time.Millisecond)
			}
		})
	}

	// A session id that does not exist. attach_session answers with a new session
	// rather than an error, so the Manager must not attach at all: it has to know
	// the session is gone first. This is what a stale bookmark or an old link does.
	measure("5 opens of a session that does not exist", 0, func() {
		for i := range 5 {
			id := fmt.Sprintf("session_straycheck_absent_%d_%d", time.Now().UnixNano(), i)
			if _, err := service.Open(ctx, id); err == nil {
				fmt.Println("  a session that does not exist opened successfully")
			}
			time.Sleep(300 * time.Millisecond)
		}
	})

	fmt.Println()
	failures := 0
	for _, p := range phases {
		status := "PASS"
		if p.created > p.allowed {
			status = "FAIL"
			failures++
		}
		fmt.Printf("%-4s %-46s created %d (allowed %d)\n", status, p.name, p.created, p.allowed)
	}
	os.Exit(failures)
}
