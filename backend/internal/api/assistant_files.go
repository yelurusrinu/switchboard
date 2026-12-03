package api

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Files and images in the pet's chat.
//
// The person attaches a file (a button, a paste or a drop). It is written to the pet's own
// folder and the question carries its path. The pet gets the `read` tool for that one
// question only, and the server drops any path that is not inside that folder, so an
// attachment can never be used to read some other file on the disk.

type assistantAttachment struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Image bool   `json:"image"`
}

type assistantReadsFilesKey struct{}

// assistantFilesDir is where the pet's attachments are written.
func assistantFilesDir() string { return filepath.Join(AssistantDir(), "files") }

// keepAttachments drops any attachment that is not a regular file inside the pet's files
// folder (a path from the page is never trusted), and caps how many go with one question.
func keepAttachments(in []assistantAttachment) []assistantAttachment {
	root, err := filepath.EvalSymlinks(assistantFilesDir())
	if err != nil {
		return nil
	}
	var out []assistantAttachment
	for _, a := range in {
		real, err := filepath.EvalSymlinks(a.Path)
		if err != nil || !strings.HasPrefix(real, root+string(os.PathSeparator)) {
			continue
		}
		if info, err := os.Stat(real); err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, assistantAttachment{Path: real, Name: safeAttachmentName(a.Name), Image: a.Image})
		if len(out) == 8 {
			break
		}
	}
	return out
}

// attachmentsSection is the prompt's list of what the person attached.
func attachmentsSection(list []assistantAttachment) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## Attached by the person (open each with the read tool)\n")
	for _, a := range list {
		kind := "file"
		if a.Image {
			kind = "image"
		}
		fmt.Fprintf(&b, "- %s (%s): %s\n", a.Name, kind, a.Path)
	}
	return b.String()
}

// withReadTool adds the read tool to the run's allow-list.
func withReadTool(args []string) []string {
	out := append([]string(nil), args...)
	for i := 0; i+1 < len(out); i++ {
		if out[i] == "--tools" {
			out[i+1] += ",read"
			return out
		}
	}
	return out
}

// POST /api/v1/assistant/files: store one attachment for the pet's chat.
func (s *Server) handleAssistantFile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Data     string `json:"data"`
		MimeType string `json:"mimeType"`
		Name     string `json:"name"`
	}
	if !s.decodeLimited(w, r, &body, maxAttachmentBytes*2) {
		return
	}
	raw := body.Data
	if i := strings.Index(raw, ","); strings.HasPrefix(raw, "data:") && i > 0 {
		raw = raw[i+1:]
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil || len(data) == 0 {
		s.fail(w, r, http.StatusBadRequest, "invalid_file", "That file could not be read.", nil)
		return
	}
	sniffed, isImage := sniffImage(data)
	limit := maxAttachmentBytes
	if isImage {
		limit = maxImageBytes
	}
	if len(data) > limit {
		s.fail(w, r, http.StatusRequestEntityTooLarge, "file_too_large", fmt.Sprintf("A file here is limited to %d MB.", limit>>20), nil)
		return
	}
	dir := assistantFilesDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		s.fail(w, r, http.StatusInternalServerError, "file_write_failed", "Could not save that file.", err)
		return
	}
	stamp := time.Now().UTC().Format("20060102-150405.000")
	name := safeAttachmentName(body.Name)
	if isImage {
		name = "pasted" + imageTypes[sniffed]
		if n := strings.TrimSpace(body.Name); n != "" && body.Name != "image.png" {
			name = strings.TrimSuffix(safeAttachmentName(n), filepath.Ext(n)) + imageTypes[sniffed]
		}
	}
	full := filepath.Join(dir, stamp+"-"+name)
	if err := os.WriteFile(full, data, 0o600); err != nil {
		s.fail(w, r, http.StatusInternalServerError, "file_write_failed", "Could not save that file.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"path": full, "name": name, "bytes": len(data), "image": isImage})
}
