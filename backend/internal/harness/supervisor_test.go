package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The supervisor decides whether the Manager starts and stops jcode's bridge, so
// a mistake here either leaks processes or kills the user's own jcode. It had no
// tests, and writing them found a real shutdown race.

func quiet() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

// fakeBridge builds a script that behaves like `jcode api-bridge`: it accepts the
// --api-socket flag, listens there, and answers the handshake. Using the real
// binary would attach to the user's live jcode.
func fakeBridge(t *testing.T, ignoreInterrupt bool) string {
	t.Helper()

	dir := t.TempDir()
	helper := filepath.Join(dir, "fake-jcode")

	trap := ""
	if ignoreInterrupt {
		// A bridge that refuses to stop gracefully, to prove the kill escalation.
		trap = "trap '' INT TERM\nexport FAKE_BRIDGE_IGNORE_TERM=1"
	}

	// Built with fmt so no shell backtick or Go raw-string quoting can collide.
	script := fmt.Sprintf(`#!/bin/sh
%s
# Mimics: jcode api-bridge --api-socket <path>, and jcode version.
if [ "$1" = "version" ]; then
  echo "version\tv0.0.0-test"
  exit 0
fi
socket=""
while [ $# -gt 0 ]; do
  case "$1" in
    --api-socket) socket="$2"; shift 2 ;;
    *) shift ;;
  esac
done
[ -n "$socket" ] || exit 1
%s "$socket" &
child=$!
# Stay alive and wait, rather than exec: exec would replace this shell and discard
# its trap, so a fixture meant to ignore signals would die on the first one.
while kill -0 $child 2>/dev/null; do
  sleep 0.1
done
`, trap, fakeServerBinary(t))

	if err := os.WriteFile(helper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return helper
}

// fakeServerBinary compiles a tiny Unix-socket server that completes the harness
// handshake, so Supervisor.Ensure sees a genuinely reachable bridge.
func fakeServerBinary(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	bin := filepath.Join(dir, "fakebridge")

	code := `package main

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	path := os.Args[1]
	// The ignoring fixture's child ignores TERM as well: the supervisor signals
	// the bridge's whole process group, so a child that died on TERM would let
	// the shell exit and no escalation would ever be exercised.
	if os.Getenv("FAKE_BRIDGE_IGNORE_TERM") == "1" {
		signal.Ignore(syscall.SIGTERM, syscall.SIGINT)
	}
	_ = os.Remove(path)
	listener, err := net.Listen("unix", path)
	if err != nil {
		os.Exit(1)
	}
	for {
		conn, err := listener.Accept()
		if err != nil {
			// A real bridge keeps serving after a transient accept error; exiting
			// here made the fixture look like the supervisor had killed it.
			continue
		}
		go func(c net.Conn) {
			defer c.Close()
			scanner := bufio.NewScanner(c)
			for scanner.Scan() {
				var req map[string]any
				if json.Unmarshal(scanner.Bytes(), &req) != nil {
					continue
				}
				reply := map[string]any{"v": 1, "ev": "error", "code": "unknown_request"}
				if req["req"] == "hello" {
					reply = map[string]any{"v": 1, "ev": "hello_ok", "version": 1, "server": "fake/1.0"}
				}
				if id, ok := req["id"]; ok {
					reply["reply_to"] = id
				}
				payload, _ := json.Marshal(reply)
				if _, err := c.Write(append(payload, '\n')); err != nil {
					return
				}
			}
		}(conn)
	}
}
`
	if err := os.WriteFile(src, []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-o", bin, src)
	build.Env = append(os.Environ(), "GOFLAGS=")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fake bridge: %v\n%s", err, out)
	}
	return bin
}

func TestEnsureStartsABridgeWhenNoneIsListening(t *testing.T) {
	// A short socket dir: Unix paths have a hard length limit.
	dir, err := os.MkdirTemp("", "sup")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s.sock")

	sup := NewSupervisor(SupervisorOptions{
		SocketPath: socket,
		Binary:     fakeBridge(t, false),
		Logger:     quiet(),
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := sup.Ensure(ctx); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	// This is the user's explicit requirement: launch the bridge if it is absent.
	if !sup.Owned() {
		t.Error("the supervisor should own a bridge it started")
	}
	if _, err := os.Stat(socket); err != nil {
		t.Errorf("socket was not created: %v", err)
	}

	sup.Shutdown()
	if sup.Owned() {
		t.Error("ownership should be released after shutdown")
	}
}

func TestShutdownActuallyStopsTheBridgeItStarted(t *testing.T) {
	dir, err := os.MkdirTemp("", "sup")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s.sock")

	sup := NewSupervisor(SupervisorOptions{
		SocketPath: socket,
		Binary:     fakeBridge(t, false),
		Logger:     quiet(),
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := sup.Ensure(ctx); err != nil {
		t.Fatalf("Ensure: %v", err)
	}

	sup.mu.Lock()
	pid := sup.cmd.Process.Pid
	sup.mu.Unlock()

	sup.Shutdown()

	// Shutdown must not return until the process is gone. The original version
	// raced its own reaper goroutine, returned immediately, and leaked the
	// bridge on every Manager restart.
	if processAlive(pid) {
		t.Errorf("bridge pid %d still alive after Shutdown returned", pid)
	}
}

func TestShutdownKillsABridgeThatIgnoresInterrupt(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the escalation timeout")
	}

	dir, err := os.MkdirTemp("", "sup")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s.sock")

	sup := NewSupervisor(SupervisorOptions{
		SocketPath: socket,
		Binary:     fakeBridge(t, true), // traps INT and TERM
		Logger:     quiet(),
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := sup.Ensure(ctx); err != nil {
		t.Fatalf("Ensure: %v", err)
	}

	sup.mu.Lock()
	pid := sup.cmd.Process.Pid
	sup.mu.Unlock()

	start := time.Now()
	sup.Shutdown()

	// The escalation must actually fire; the old code skipped it entirely.
	if processAlive(pid) {
		t.Errorf("bridge pid %d survived a shutdown that should have killed it", pid)
	}
	if elapsed := time.Since(start); elapsed < 1500*time.Millisecond {
		t.Errorf("shutdown took %s: it cannot have waited for the graceful period", elapsed)
	}
}

func TestEnsureLeavesAPreexistingBridgeAlone(t *testing.T) {
	dir, err := os.MkdirTemp("", "sup")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s.sock")

	// Start a bridge this supervisor does not own.
	server := exec.Command(fakeServerBinary(t), socket)
	var serverOut strings.Builder
	server.Stdout = &serverOut
	server.Stderr = &serverOut
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if out := serverOut.String(); out != "" {
			t.Logf("fake bridge output: %s", out)
		}
	})
	t.Cleanup(func() { _ = server.Process.Kill() })

	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(socket); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("pre-existing bridge never created its socket")
		}
		time.Sleep(50 * time.Millisecond)
	}

	sup := NewSupervisor(SupervisorOptions{
		SocketPath: socket,
		Binary:     fakeBridge(t, false),
		Logger:     quiet(),
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := sup.Ensure(ctx); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if sup.Owned() {
		t.Error("must not claim ownership of a bridge it did not start")
	}
	if !processAlive(server.Process.Pid) {
		t.Fatal("the pre-existing bridge died during Ensure")
	}
	if !socketPresent(socket) {
		t.Error("Ensure removed a socket that a live bridge owns")
	}

	sup.Shutdown()

	// Closing the Manager must never stop the user's jcode. Reap nothing here:
	// the child is ours in test only, and Wait would consume its exit status.
	if state := serverState(t, server); state != "" {
		t.Errorf("the pre-existing bridge is gone after Shutdown: %s", state)
	}
}

func TestEnsureReportsMissingJcode(t *testing.T) {
	sup := NewSupervisor(SupervisorOptions{
		SocketPath: filepath.Join(t.TempDir(), "s.sock"),
		Binary:     "definitely-not-a-real-binary-xyz",
		Logger:     quiet(),
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	err := sup.Ensure(ctx)
	if err == nil {
		t.Fatal("expected an error when jcode is absent")
	}
	// Onboarding needs to distinguish "not installed" from every other failure.
	if !isNotInstalled(err) {
		t.Errorf("error = %v, want ErrJcodeNotInstalled", err)
	}
}

func TestEnsureIsIdempotent(t *testing.T) {
	dir, err := os.MkdirTemp("", "sup")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s.sock")

	sup := NewSupervisor(SupervisorOptions{
		SocketPath: socket,
		Binary:     fakeBridge(t, false),
		Logger:     quiet(),
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := sup.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	sup.mu.Lock()
	first := sup.cmd.Process.Pid
	sup.mu.Unlock()

	// Calling again must not start a second bridge.
	if err := sup.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	sup.mu.Lock()
	second := sup.cmd.Process.Pid
	sup.mu.Unlock()

	if first != second {
		t.Errorf("Ensure started a second bridge: %d then %d", first, second)
	}
	sup.Shutdown()
}

func TestShutdownIsSafeWhenNothingWasStarted(t *testing.T) {
	sup := NewSupervisor(SupervisorOptions{
		SocketPath: filepath.Join(t.TempDir(), "s.sock"),
		Logger:     quiet(),
	})
	// Must not panic or block when Ensure was never called.
	sup.Shutdown()
	sup.Shutdown()
}

// serverState returns "" while the process is running, or a description of how it
// ended. Used instead of a bare signal check so a crash is distinguishable from a
// deliberate stop.
func serverState(t *testing.T, cmd *exec.Cmd) string {
	t.Helper()
	if cmd.ProcessState != nil {
		return "already reaped: " + cmd.ProcessState.String()
	}
	if !processAlive(cmd.Process.Pid) {
		return "process not alive"
	}
	return ""
}

func socketPresent(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isNotInstalled(err error) bool {
	for err != nil {
		if err == ErrJcodeNotInstalled {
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

// The version is a table now, not a string.
//
// `jcode version --quiet` prints eleven tab-separated rows, and storing all of
// them as "the version" put a multi-line blob into /api/v1/jcode/status and the
// diagnostics panel.
func TestParseVersionReadsTheVersionRow(t *testing.T) {
	out := "version\tv0.81.4 (896f866eb)\n" +
		"semver\t0.81.4\n" +
		"git_hash\t896f866eb\n" +
		"release_build\ttrue\n"
	if got := parseVersion(out); got != "v0.81.4 (896f866eb)" {
		t.Errorf("parseVersion = %q, want the version row alone", got)
	}
}

// A jcode that answers with a bare string, older or newer, already gives the
// value we want, so it must not be discarded for failing to look like a table.
func TestParseVersionKeepsABareString(t *testing.T) {
	if got := parseVersion("  v0.42.0\n"); got != "v0.42.0" {
		t.Errorf("parseVersion = %q, want v0.42.0", got)
	}
}

/**
 * P2: a bridge a previous run started and never stopped (the Manager was
 * killed) is replaced on the next launch, and a bridge nobody recorded is
 * left alone.
 */
func TestOrphanedBridgeFromAKilledRunIsReplaced(t *testing.T) {
	dir, err := os.MkdirTemp("", "orph")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s.sock")
	bin := fakeBridge(t, false)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Run 1 starts a bridge, then "dies": no Shutdown, so the bridge survives.
	first := NewSupervisor(SupervisorOptions{SocketPath: socket, Binary: bin, Logger: quiet()})
	if err := first.Ensure(ctx); err != nil {
		t.Fatalf("first Ensure: %v", err)
	}
	first.mu.Lock()
	orphan := first.cmd.Process.Pid
	first.mu.Unlock()
	if _, err := os.Stat(socket + ".manager.pid"); err != nil {
		t.Fatalf("no pid record written: %v", err)
	}

	// Run 2: it must stop the orphan and own a fresh bridge.
	second := NewSupervisor(SupervisorOptions{SocketPath: socket, Binary: bin, Logger: quiet()})
	if err := second.Ensure(ctx); err != nil {
		t.Fatalf("second Ensure: %v", err)
	}
	t.Cleanup(second.Shutdown)
	if !second.Owned() {
		t.Fatal("the new run should own its bridge, not adopt the orphan")
	}
	deadline := time.Now().Add(5 * time.Second)
	for processAlive(orphan) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	// Reaped by run 1's goroutine, so a zombie would still answer kill -0;
	// ps is the honest check.
	if processCommand(orphan) != "" && processAlive(orphan) {
		t.Fatalf("orphan %d still running: %s", orphan, processCommand(orphan))
	}

	// A clean shutdown removes the record, so the next launch reclaims nothing.
	second.Shutdown()
	if _, err := os.Stat(socket + ".manager.pid"); !os.IsNotExist(err) {
		t.Fatalf("pid record should be gone after a clean shutdown: %v", err)
	}
}

func TestReclaimIgnoresARecordForSomeoneElsesProcess(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "s.sock")
	sup := NewSupervisor(SupervisorOptions{SocketPath: socket, Logger: quiet()})

	// A live process that is not a bridge (this test binary), recorded with
	// the right pid but the wrong start time: pid reuse must not kill it.
	rec := bridgeRecord{PID: os.Getppid(), Started: "Mon Jan 1 00:00:00 2001", Socket: socket}
	data, _ := json.Marshal(rec)
	_ = os.WriteFile(socket+".manager.pid", data, 0o600)
	if sup.reclaimOrphan() {
		t.Fatal("reclaimed a process that is not our bridge")
	}
	if !processAlive(os.Getppid()) {
		t.Fatal("the unrelated process was stopped")
	}
	if _, err := os.Stat(socket + ".manager.pid"); !os.IsNotExist(err) {
		t.Fatal("a stale record should be cleared")
	}
}
