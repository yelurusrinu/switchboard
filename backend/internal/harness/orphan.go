package harness

/**
 * Orphaned bridge cleanup (ROADMAP P2).
 *
 * The Manager stops the bridge it started on a clean shutdown. When it dies
 * without one (SIGKILL, a crash, the desktop app's kill fallback), the bridge
 * is reparented to launchd/init and keeps running, holding the socket. The
 * next launch then finds a reachable socket, treats the bridge as someone
 * else's, and never stops it: bridges pile up across restarts, and one left
 * from an older jcode keeps serving after an upgrade.
 *
 * A pid file beside the socket records the bridge this Manager started: its
 * pid and the process start time. On launch, a recorded bridge that is still
 * alive, whose start time and command line match, is ours from a run that
 * did not shut down. It is replaced: stopped, and a fresh one started, so the
 * bridge always matches the installed jcode and is owned by this run.
 *
 * Anything else is left alone. The start time guards against pid reuse, and
 * the command-line check against a record that outlived its process. A
 * bridge the user started themselves has no record and is never touched.
 */

import (
	"encoding/json"
	"os"
	"strings"
	"time"
)

type bridgeRecord struct {
	PID int `json:"pid"`
	// Started is the process start time as `ps -o lstart=` prints it, which
	// is what a later launch compares against.
	Started string `json:"started"`
	Socket  string `json:"socket"`
}

func (s *Supervisor) pidFilePath() string { return s.socketPath + ".manager.pid" }

// recordBridge writes the pid file for a bridge this process just started.
func (s *Supervisor) recordBridge(pid int) {
	rec := bridgeRecord{PID: pid, Started: processStart(pid), Socket: s.socketPath}
	data, _ := json.Marshal(rec)
	if err := os.WriteFile(s.pidFilePath(), data, 0o600); err != nil {
		s.log.Warn("could not record the bridge pid", "error", err)
	}
}

func (s *Supervisor) forgetBridge() { _ = os.Remove(s.pidFilePath()) }

/**
 * reclaimOrphan stops a bridge a previous run of this Manager started and did
 * not stop. Returns true when one was found and stopped.
 */
func (s *Supervisor) reclaimOrphan() bool {
	data, err := os.ReadFile(s.pidFilePath())
	if err != nil {
		return false
	}
	var rec bridgeRecord
	if json.Unmarshal(data, &rec) != nil || rec.PID <= 1 || rec.PID == os.Getpid() {
		s.forgetBridge()
		return false
	}
	if !s.isOurOrphan(rec) {
		// The process is gone, or the pid now belongs to something else.
		s.forgetBridge()
		return false
	}
	s.log.Info("stopping an orphaned jcode api-bridge left by an earlier run", "pid", rec.PID, "started", rec.Started)
	stopPID(rec.PID)
	s.forgetBridge()
	return true
}

func (s *Supervisor) isOurOrphan(rec bridgeRecord) bool {
	if rec.Socket != "" && rec.Socket != s.socketPath {
		return false
	}
	if !processAlive(rec.PID) {
		return false
	}
	if rec.Started == "" || processStart(rec.PID) != rec.Started {
		return false
	}
	cmdline := processCommand(rec.PID)
	return strings.Contains(cmdline, "api-bridge") && strings.Contains(cmdline, s.socketPath)
}

// stopPID asks a process (and its group, when it leads one) to stop, then
// insists.
func stopPID(pid int) {
	signalGroup(pid, false)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	signalGroup(pid, true)
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && processAlive(pid) {
		time.Sleep(50 * time.Millisecond)
	}
}
