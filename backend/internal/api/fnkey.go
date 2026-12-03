package api

import (
	"context"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

/**
 * The Fn / Globe key, for dictation (hold Fn to talk).
 *
 * macOS gives that key a job of its own ("Press 🌐 key to": show Emoji &
 * Symbols by default, change input source, or start macOS dictation). Dispatch
 * only listens to the key, it cannot stop macOS acting on it, so the emoji
 * picker pops up every time you hold Fn. The fix is the same setting you would
 * change in System Settings, Keyboard: set it to "Do nothing".
 *
 * Read and written with the system's own `defaults` tool, on the desktop app
 * only, and only when the person presses the button (or asks for it).
 */

const fnDomain, fnKey = "com.apple.HIToolbox", "AppleFnUsageType"

// fnRunner runs /usr/bin/defaults; replaced in tests.
var fnRunner = func(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/defaults", args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

type fnState struct {
	// Supported: this is a Mac where the setting can be read.
	Supported bool `json:"supported"`
	// Usage: 0 do nothing, 1 change input source, 2 emoji & symbols, 3 start
	// dictation; -1 when never set (macOS then uses its default, emoji).
	Usage int `json:"usage"`
	// Conflict: holding Fn also makes macOS do something (the emoji picker).
	Conflict bool   `json:"conflict"`
	Action   string `json:"action"` // what macOS does now, in words
}

func fnDescribe(u int) (string, bool) {
	switch u {
	case 0:
		return "Nothing: Fn is free for dictation", false
	case 1:
		return "Changes the input source", true
	case 3:
		return "Starts macOS dictation", true
	default:
		return "Opens the emoji and symbols picker", true
	}
}

func readFn(ctx context.Context) fnState {
	st := fnState{Supported: runtime.GOOS == "darwin", Usage: -1}
	if !st.Supported {
		return st
	}
	out, err := fnRunner(ctx, "read", fnDomain, fnKey)
	if err == nil {
		if n, perr := strconv.Atoi(out); perr == nil {
			st.Usage = n
		}
	}
	st.Action, st.Conflict = fnDescribe(st.Usage)
	return st
}

// GET /api/v1/speech/fn
func (s *Server) handleFnState(w http.ResponseWriter, r *http.Request) {
	if !s.LocalTrust {
		s.fail(w, r, http.StatusNotFound, sessions.CodeOperationRejected, "The Fn key is set up in the Mac app.", nil)
		return
	}
	s.writeJSON(w, http.StatusOK, readFn(r.Context()))
}

// POST /api/v1/speech/fn {"usage": 0}: only "do nothing" (0) or back to the
// macOS default are offered, so this cannot be used to set anything else.
func (s *Server) handleFnSet(w http.ResponseWriter, r *http.Request) {
	if !s.LocalTrust || runtime.GOOS != "darwin" {
		s.fail(w, r, http.StatusNotFound, sessions.CodeOperationRejected, "The Fn key is set up in the Mac app.", nil)
		return
	}
	var body struct {
		Usage *int `json:"usage"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	switch {
	case body.Usage != nil && *body.Usage == 0:
		if _, err := fnRunner(r.Context(), "write", fnDomain, fnKey, "-int", "0"); err != nil {
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeOperationRejected, "Could not change the Fn key setting: "+err.Error(), err)
			return
		}
	case body.Usage == nil:
		// Back to what macOS does by default.
		_, _ = fnRunner(r.Context(), "delete", fnDomain, fnKey)
	default:
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Only \"do nothing\" (0) can be set from here.", nil)
		return
	}
	s.writeJSON(w, http.StatusOK, readFn(r.Context()))
}
