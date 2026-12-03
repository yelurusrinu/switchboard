package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

/**
 * handleRemember saves a memory from the composer's `#` prefix (ROADMAP S5).
 *
 * Written by jcode itself (`jcode memory import`), never by editing its store
 * here: jcode owns the file, keeps a graph beside the entries, and may be
 * writing it at the same moment. The CLI is the one writer that cannot race.
 *
 * Scope "project" (the default, question 17) goes to the store for the
 * session's folder, which is the store jcode opens for work in that folder;
 * "global" goes to the store every session reads.
 */
func (s *Server) handleRemember(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content string `json:"content"`
		Scope   string `json:"scope"`
	}
	if !s.decodeLimited(w, r, &body, 64<<10) {
		return
	}
	content := strings.TrimSpace(body.Content)
	if content == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say what to remember.", nil)
		return
	}
	scope := body.Scope
	if scope == "" {
		scope = "project"
	}
	if scope != "project" && scope != "global" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Scope must be project or global.", nil)
		return
	}
	dir := ""
	if scope == "project" {
		resolved, err := s.resolveWorkingDir(r.Context(), r.PathValue("id"))
		if err != nil || resolved == "" {
			s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected,
				"This session has no folder, so there is no project to remember this for. Save it globally instead.", err)
			return
		}
		dir = resolved
	}

	id, err := importMemory(r.Context(), s.jcodeBinary(), scope, dir, content)
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected,
			"jcode could not save the memory: "+err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusCreated, map[string]any{"id": id, "content": content, "scope": scope, "folder": dir})
}

// importMemory writes one high-trust preference through jcode's own CLI.
func importMemory(ctx context.Context, binary, scope, dir, content string) (string, error) {
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	id := "mem_" + hex.EncodeToString(raw[:])
	now := time.Now().UTC().Format(time.RFC3339Nano)
	entry := []map[string]any{{
		"id":           id,
		"category":     "preference",
		"content":      content,
		"tags":         []string{"work-manager"},
		"created_at":   now,
		"updated_at":   now,
		"access_count": 0,
		"source":       "work-manager",
		// The person said it outright: jcode's highest trust.
		"trust": "high",
	}}
	data, _ := json.Marshal(entry)
	file, err := os.CreateTemp("", "jcm-memory-*.json")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return "", err
	}
	file.Close()

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := []string{"memory", "import", "--scope", scope, "--no-update", file.Name()}
	if scope == "project" {
		args = append(args, "-C", filepath.Clean(dir))
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		if len(msg) > 300 {
			msg = strings.ToValidUTF8(msg[len(msg)-300:], "")
		}
		return "", &rememberError{msg}
	}
	if !strings.Contains(string(out), "Imported 1") {
		return "", &rememberError{strings.TrimSpace(string(out))}
	}
	return id, nil
}

type rememberError struct{ msg string }

func (e *rememberError) Error() string { return e.msg }
