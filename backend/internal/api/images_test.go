package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A 1x1 transparent PNG, and the same for the other accepted formats, so the
// sniffing tests use real headers rather than invented bytes.
var (
	pngPixel  = mustDecode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	jpegBytes = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, []byte("JFIF stub")...)
	gifBytes  = []byte("GIF89a stub data here")
	webpBytes = append(append([]byte("RIFF"), []byte{0, 0, 0, 0}...), []byte("WEBPstub")...)
)

func mustDecode(s string) []byte {
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return data
}

func TestSniffImageIdentifiesRealFormats(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"png", pngPixel, "image/png"},
		{"jpeg", jpegBytes, "image/jpeg"},
		{"gif", gifBytes, "image/gif"},
		{"webp", webpBytes, "image/webp"},
	}
	for _, tc := range cases {
		got, ok := sniffImage(tc.data)
		if !ok || got != tc.want {
			t.Errorf("%s: got %q ok=%v, want %q", tc.name, got, ok, tc.want)
		}
	}
}

// The declared MIME type must not decide anything: a caller could claim PNG and
// send something else entirely, and the extension chosen here determines how the
// file is later opened.
func TestSniffImageRejectsThingsThatAreNotImages(t *testing.T) {
	for _, data := range [][]byte{
		[]byte("<svg xmlns=\"http://www.w3.org/2000/svg\"><script>alert(1)</script></svg>"),
		[]byte("#!/bin/sh\nrm -rf /\n"),
		[]byte("MZ\x90\x00"), // a Windows executable
		{},
		[]byte("GIF"), // a truncated header
	} {
		if kind, ok := sniffImage(data); ok {
			t.Errorf("accepted non-image as %q: %q", kind, string(data[:min(len(data), 16)]))
		}
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestUploadImageWritesBesideTheSession(t *testing.T) {
	server, _ := newTestServer(t)
	dir := t.TempDir()
	server.WorkingDirFor = func(context.Context, string) (string, error) { return dir, nil }

	body, _ := json.Marshal(map[string]any{
		"data":     base64.StdEncoding.EncodeToString(pngPixel),
		"mimeType": "image/png",
	})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/s1/images", bytes.NewReader(body))
	request.SetPathValue("id", "s1")
	recorder := httptest.NewRecorder()

	server.handleUploadImage(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
	}
	var reply struct {
		Path  string `json:"path"`
		Name  string `json:"name"`
		Bytes int    `json:"bytes"`
		Type  string `json:"type"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}

	// The path must land inside the session's own directory, under the Manager's
	// subdirectory rather than beside the user's source files.
	wantPrefix := filepath.Join(dir, ".jcode-manager", "pasted")
	if !strings.HasPrefix(reply.Path, wantPrefix) {
		t.Errorf("wrote to %q, want a path under %q", reply.Path, wantPrefix)
	}
	if reply.Type != "image/png" || reply.Bytes != len(pngPixel) {
		t.Errorf("unexpected metadata: %+v", reply)
	}

	written, err := os.ReadFile(reply.Path)
	if err != nil {
		t.Fatalf("file not written: %v", err)
	}
	if !bytes.Equal(written, pngPixel) {
		t.Error("the bytes on disk do not match what was sent")
	}
	if !strings.HasSuffix(reply.Name, ".png") {
		t.Errorf("name %q should carry the sniffed extension", reply.Name)
	}
}

// The extension comes from the sniffed bytes, never from the client, or a caller
// could write "shot.sh" into the session directory by lying about the type.
func TestUploadImageIgnoresTheDeclaredType(t *testing.T) {
	server, _ := newTestServer(t)
	dir := t.TempDir()
	server.WorkingDirFor = func(context.Context, string) (string, error) { return dir, nil }

	body, _ := json.Marshal(map[string]any{
		"data":     base64.StdEncoding.EncodeToString(pngPixel),
		"mimeType": "application/x-sh",
		"name":     "../../escape.sh",
	})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/s1/images", bytes.NewReader(body))
	request.SetPathValue("id", "s1")
	recorder := httptest.NewRecorder()

	server.handleUploadImage(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
	}
	var reply struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	_ = json.Unmarshal(recorder.Body.Bytes(), &reply)

	// The supplied name is discarded entirely, so traversal is impossible.
	if strings.Contains(reply.Name, "..") || strings.Contains(reply.Name, "/") {
		t.Errorf("client-supplied name leaked into %q", reply.Name)
	}
	if !strings.HasSuffix(reply.Path, ".png") {
		t.Errorf("path %q should end in the sniffed extension, not the declared one", reply.Path)
	}
	if !strings.HasPrefix(reply.Path, filepath.Join(dir, ".jcode-manager", "pasted")) {
		t.Errorf("path %q escaped the session directory", reply.Path)
	}
}

func TestUploadImageRejectsBadInput(t *testing.T) {
	server, _ := newTestServer(t)
	dir := t.TempDir()
	server.WorkingDirFor = func(context.Context, string) (string, error) { return dir, nil }

	cases := []struct {
		name string
		body map[string]any
		want int
	}{
		{"not base64", map[string]any{"data": "!!!not base64!!!"}, http.StatusBadRequest},
		{"empty", map[string]any{"data": ""}, http.StatusBadRequest},
		// "not an image" is no longer an error. Dropping a file on the composer
		// is how a user hands the agent a log or a source file, and refusing
		// everything that was not a screenshot was the bug, not the contract.
		// The accepted case is covered by TestUploadAcceptsADroppedFile.
		{
			"too large",
			map[string]any{"data": base64.StdEncoding.EncodeToString(oversizedPNG())},
			http.StatusRequestEntityTooLarge,
		},
	}

	for _, tc := range cases {
		body, _ := json.Marshal(tc.body)
		request := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/s1/images", bytes.NewReader(body))
		request.SetPathValue("id", "s1")
		recorder := httptest.NewRecorder()

		server.handleUploadImage(recorder, request)

		if recorder.Code != tc.want {
			t.Errorf("%s: status %d, want %d (%s)", tc.name, recorder.Code, tc.want, recorder.Body.String())
		}
	}
}

// A real PNG header followed by enough bytes to exceed the cap, so the size check
// is what rejects it rather than the sniffing.
func oversizedPNG() []byte {
	data := make([]byte, maxImageBytes+1024)
	copy(data, pngPixel)
	return data
}

// Dropping a file that is not an image.
//
// The composer accepted screenshots and silently ignored everything else, so
// dragging a source file or a log onto it did nothing at all: no upload, no
// message, no error. Handing the agent a file is the ordinary case, and the
// name is the useful part of it.
func TestUploadAcceptsADroppedFile(t *testing.T) {
	server, _ := newTestServer(t)
	dir := t.TempDir()
	server.WorkingDirFor = func(context.Context, string) (string, error) { return dir, nil }

	contents := []byte("package main\n\nfunc main() {}\n")
	body, _ := json.Marshal(map[string]any{
		"data":     base64.StdEncoding.EncodeToString(contents),
		"name":     "main.go",
		"mimeType": "text/x-go",
	})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/s1/images", bytes.NewReader(body))
	request.SetPathValue("id", "s1")
	recorder := httptest.NewRecorder()

	server.handleUploadImage(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	var reply struct {
		Path  string `json:"path"`
		Name  string `json:"name"`
		Image bool   `json:"image"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	if reply.Image {
		t.Error("a Go file was reported as an image")
	}
	// The original name has to survive: "main.go" is what makes the path
	// meaningful to an agent, where a generated name would not be.
	if !strings.HasSuffix(reply.Name, "-main.go") {
		t.Errorf("name = %q, want it to end in the dropped filename", reply.Name)
	}
	written, err := os.ReadFile(reply.Path)
	if err != nil {
		t.Fatalf("reading back the upload: %v", err)
	}
	if !bytes.Equal(written, contents) {
		t.Error("the file on disk does not match what was uploaded")
	}
}

// The filename is the one part of this request that comes from the user's own
// machine, and it is used to build a path. A name that walks out of the session
// directory must not be able to.
func TestUploadFilenameCannotEscapeTheSessionDirectory(t *testing.T) {
	server, _ := newTestServer(t)
	dir := t.TempDir()
	server.WorkingDirFor = func(context.Context, string) (string, error) { return dir, nil }

	for _, name := range []string{
		"../../../../../../tmp/escaped.txt",
		"../.ssh/authorized_keys",
		"/etc/passwd",
		"..",
		"",
		"sub/dir/file.txt",
	} {
		body, _ := json.Marshal(map[string]any{
			"data": base64.StdEncoding.EncodeToString([]byte("x")),
			"name": name,
		})
		request := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/s1/images", bytes.NewReader(body))
		request.SetPathValue("id", "s1")
		recorder := httptest.NewRecorder()

		server.handleUploadImage(recorder, request)

		if recorder.Code != http.StatusOK {
			t.Errorf("%q: status %d, want 200 (%s)", name, recorder.Code, recorder.Body.String())
			continue
		}
		var reply struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(recorder.Body.Bytes(), &reply)

		// Compared after cleaning, so a path that merely *looks* contained but
		// resolves elsewhere is still caught.
		wanted := filepath.Join(dir, ".jcode-manager", "pasted")
		if !strings.HasPrefix(filepath.Clean(reply.Path), wanted+string(filepath.Separator)) {
			t.Errorf("%q escaped: wrote to %q", name, reply.Path)
		}
	}
}

// An image keeps its old behaviour exactly, including the generated name: a
// screenshot from the clipboard has no filename worth keeping.
func TestUploadStillNamesImagesByTimestamp(t *testing.T) {
	server, _ := newTestServer(t)
	dir := t.TempDir()
	server.WorkingDirFor = func(context.Context, string) (string, error) { return dir, nil }

	body, _ := json.Marshal(map[string]any{
		"data": base64.StdEncoding.EncodeToString(pngPixel),
		"name": "screenshot.png",
	})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/s1/images", bytes.NewReader(body))
	request.SetPathValue("id", "s1")
	recorder := httptest.NewRecorder()

	server.handleUploadImage(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	var reply struct {
		Name  string `json:"name"`
		Type  string `json:"type"`
		Image bool   `json:"image"`
	}
	_ = json.Unmarshal(recorder.Body.Bytes(), &reply)
	if !reply.Image || reply.Type != "image/png" {
		t.Errorf("image = %v, type = %q; want true and image/png", reply.Image, reply.Type)
	}
	if !strings.HasPrefix(reply.Name, "pasted-") || !strings.HasSuffix(reply.Name, ".png") {
		t.Errorf("name = %q, want the generated pasted-<timestamp>.png form", reply.Name)
	}
}
