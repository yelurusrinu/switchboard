package api

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/bhargava/equal-work-manager/backend/internal/brand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Pasted images.
//
// jcode's protocol v1 cannot carry an image. Verified against the live bridge
// (backend/cmd/count/probe-images.py): send_message accepts a `content` string,
// and three plausible image shapes -- a content array with an image part, an
// `images` field, and an `attachments` field -- were all accepted without an
// error frame and then silently dropped, leaving history empty. A plain string
// sent the same way does appear, so the method is sound and the conclusion is
// not an artifact of the probe. There is also no write side to the file API:
// write_file, save_file, create_file and edit_file are all "unknown request",
// and read_file only takes a relative path inside the session directory.
//
// So the Manager writes the image to disk itself and sends the agent a path.
// This works because the Manager runs on the same machine as jcode, which is a
// property of the design, not an assumption: it talks to a Unix socket.
//
// The alternative, refusing to support paste, would leave a screenshot
// unusable. The alternative of base64 in the message body would put megabytes
// of noise into the transcript that the agent cannot decode.
//
// The agent reads the file with its own tools. The harness's read_file is not one
// of them: it answers "file is not UTF-8 text" for any image, which is another
// reason the bytes cannot travel over this protocol.

// maxImageBytes caps a single pasted image after decoding.
//
// Screenshots are the reason this feature exists and are typically well under a
// megabyte; 10MB leaves room for a large one while refusing anything that looks
// like a mistake or an attempt to fill the disk.
const maxImageBytes = 10 << 20

// maxAttachmentBytes caps a dropped non-image file after decoding.
//
// Larger than an image because the files people drop on an agent are source
// trees, logs and CSVs rather than screenshots, and a 10MB log is ordinary.
// Still bounded: the whole payload is held in memory as base64 and again as
// bytes, so this is a real ceiling and not a formality.
const maxAttachmentBytes = 50 << 20

// safeAttachmentName reduces a client-supplied filename to something that
// cannot escape the directory it is written to.
//
// The name is the one piece of this request that comes from the user's own
// machine, and it is used to build a path. `filepath.Base` strips any directory
// part, so "../../.ssh/authorized_keys" becomes "authorized_keys"; the rest
// removes separators and leading dots so nothing can be hidden or nested. An
// empty result is replaced rather than rejected, because a nameless file is a
// browser quirk, not an error worth showing.
func safeAttachmentName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = strings.Map(func(r rune) rune {
		switch {
		case r == os.PathSeparator, r == '/', r == '\\', r == 0:
			return -1
		case r < 0x20:
			return -1
		}
		return r
	}, name)
	name = strings.TrimLeft(name, ".")
	if name == "" || name == "." || name == ".." {
		return "dropped-file"
	}
	// Long names are a filesystem problem, not a security one, but they are
	// still worth refusing before the write fails.
	if len(name) > 120 {
		extension := filepath.Ext(name)
		if len(extension) > 16 {
			extension = ""
		}
		name = name[:120-len(extension)] + extension
	}
	return name
}

// imageTypes maps an accepted MIME type to its file extension.
//
// An allow-list, not a suffix taken from the client: the extension decides how
// the file is opened later, and it must never be attacker-controlled. SVG is
// deliberately absent, since it can carry script.
var imageTypes = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

// imageMagic identifies the real format from the first bytes, so a file cannot
// claim one type and contain another.
func sniffImage(data []byte) (string, bool) {
	switch {
	case len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		return "image/png", true
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "image/jpeg", true
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return "image/gif", true
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp", true
	}
	return "", false
}

func (s *Server) handleUploadImage(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")

	var body struct {
		// Base64 without a data: prefix. The client strips it, and the server
		// tolerates one anyway rather than failing on a detail.
		Data     string `json:"data"`
		MimeType string `json:"mimeType"`
		Name     string `json:"name"`
	}
	// Base64 inflates by about a third, and the JSON wrapper adds a little more.
	// The decoded-size check below is the real limit; this only has to be loose
	// enough not to reject a legitimate file first.
	if !s.decodeLimited(w, r, &body, maxAttachmentBytes*2) {
		return
	}

	raw := body.Data
	if index := strings.Index(raw, ","); strings.HasPrefix(raw, "data:") && index > 0 {
		raw = raw[index+1:]
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, "invalid_image", "That file could not be decoded.", nil)
		return
	}
	if len(data) == 0 {
		s.fail(w, r, http.StatusBadRequest, "invalid_image", "That file was empty.", nil)
		return
	}

	/**
	 * Two kinds of upload, told apart by the bytes rather than by a flag.
	 *
	 * An image keeps its old behaviour exactly: sniffed, allow-listed, and
	 * given a generated `pasted-<timestamp>` name, because a screenshot from the
	 * clipboard has no name worth keeping and its declared type cannot be
	 * trusted.
	 *
	 * Anything else is a file the user dropped from their own machine, and there
	 * the name is the most useful thing about it: an agent told to look at
	 * `main.go` can do something with that, while `pasted-20260831-044326.bin`
	 * tells it nothing. The name is sanitised rather than trusted.
	 */
	sniffed, isImage := sniffImage(data)

	limit, kind := maxAttachmentBytes, "file"
	if isImage {
		limit, kind = maxImageBytes, "image"
	}
	if len(data) > limit {
		s.fail(w, r, http.StatusRequestEntityTooLarge, "image_too_large",
			fmt.Sprintf("A dropped %s is limited to %d MB.", kind, limit>>20), nil)
		return
	}

	// Where the agent can reach it. The session's own directory is the only place
	// that is certain to be meaningful to it.
	dir, err := s.sessionImageDir(r.Context(), sessionID)
	if err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		/**
		 * Say where, and say why.
		 *
		 * "The image could not be saved next to the session" left nothing to act
		 * on. A session whose working directory is `/` cannot have a
		 * `.jcode-manager` directory created in it, which is the ordinary cause
		 * and is entirely outside the Manager's control. Naming the directory
		 * turns a dead end into something the user can fix by starting the
		 * session somewhere writable.
		 */
		s.fail(w, r, http.StatusInternalServerError, "image_write_failed",
			fmt.Sprintf("Could not create %s. The session's directory is not writable.", dir), err)
		return
	}

	stamp := time.Now().UTC().Format("20060102-150405.000")
	name := fmt.Sprintf("pasted-%s%s", stamp, imageTypes[sniffed])
	if !isImage {
		// The timestamp still prefixes the name, so dropping the same file twice
		// does not silently overwrite the first copy, and so the directory sorts
		// chronologically like the pasted images beside it.
		name = fmt.Sprintf("%s-%s", stamp, safeAttachmentName(body.Name))
	}
	full := filepath.Join(dir, name)
	if err := os.WriteFile(full, data, 0o644); err != nil {
		s.fail(w, r, http.StatusInternalServerError, "image_write_failed",
			fmt.Sprintf("Could not write %s.", full), err)
		return
	}

	// `type` stays the sniffed image type when there is one, so existing callers
	// see exactly what they saw before. For anything else the client's declared
	// type is echoed back: it is a label here, never a decision.
	reported := sniffed
	if !isImage {
		reported = strings.TrimSpace(body.MimeType)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"path":  full,
		"name":  name,
		"bytes": len(data),
		"type":  reported,
		"image": isImage,
	})
}

// sessionImageDir is where pasted images for a session are written.
//
// A dedicated subdirectory rather than the working directory itself, so a paste
// never lands beside a user's source files, and so the whole lot can be found
// and removed later.
func (s *Server) sessionImageDir(ctx context.Context, sessionID string) (string, error) {
	// A seam for tests, which have no live harness to ask. Production leaves it
	// nil and the real service answers.
	resolve := s.WorkingDirFor
	if resolve == nil {
		resolve = s.Sessions.WorkingDir
	}
	dir, err := resolve(ctx, sessionID)
	if err != nil {
		return "", err
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", errors.New("that session does not report a working directory")
	}
	return filepath.Join(dir, brand.ProjectDirName(), "pasted"), nil
}
