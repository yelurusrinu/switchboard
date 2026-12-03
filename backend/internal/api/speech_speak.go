package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

// Reading a reply aloud for the phone.
//
// The phone's own web view often has no voices, so its assistant stayed silent.
// The Mac speaks instead: it renders the words with macOS's built-in `say` and
// sends the audio back for the phone to play. Nothing leaves the Mac, and it
// needs no setup or download.

// maxSpeakChars keeps one reply to about a minute and a half of speech. The
// phone shortens what it sends; this is the server's own limit.
const maxSpeakChars = 1800

// voiceName is what `say -v` accepts: letters, digits, spaces, brackets and
// dots. Anything else is refused rather than passed to a command line.
var voiceName = regexp.MustCompile(`^[A-Za-z0-9 ().'-]{1,60}$`)

// canSpeak says whether this server can render speech.
func canSpeak() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	_, err := exec.LookPath("say")
	return err == nil
}

// renderSpeech turns text into AAC audio (an .m4a), which every phone plays.
func renderSpeech(ctx context.Context, text, voice string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "dispatch-say-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "reply.m4a")
	args := []string{"-o", out, "--file-format=m4af", "--data-format=aac"}
	if voice != "" {
		args = append(args, "-v", voice)
	}
	// The text goes on stdin so a reply that starts with "-" is never an option.
	cmd := exec.CommandContext(ctx, "say", append(args, "-f", "-")...)
	cmd.Stdin = strings.NewReader(text)
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return os.ReadFile(out)
}

// handleSpeak renders a reply as audio for the phone to play.
func (s *Server) handleSpeak(w http.ResponseWriter, r *http.Request) {
	if !canSpeak() {
		s.fail(w, r, http.StatusNotImplemented, sessions.CodeInvalidInput, "this server cannot speak aloud", nil)
		return
	}
	var req struct {
		Text  string `json:"text"`
		Voice string `json:"voice"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "could not read the request", err)
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "there is nothing to say", nil)
		return
	}
	if r := []rune(text); len(r) > maxSpeakChars {
		text = string(r[:maxSpeakChars])
	}
	voice := strings.TrimSpace(req.Voice)
	if voice != "" && !voiceName.MatchString(voice) {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "that is not a voice name", nil)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	audio, err := renderSpeech(ctx, text, voice)
	if err != nil || len(audio) == 0 {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeUnknown, "could not make the speech", err)
		return
	}
	w.Header().Set("Content-Type", "audio/mp4")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(audio)
}
