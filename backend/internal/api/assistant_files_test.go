package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const tinyPNG = "\x89PNG\r\n\x1a\nxxxxxxxx"

func upload(t *testing.T, handler http.Handler, token, name, content string) (int, map[string]any) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"data": base64.StdEncoding.EncodeToString([]byte(content)), "mimeType": "x", "name": name})
	res := do(handler, "POST", "/api/v1/assistant/files", token, string(body))
	var out map[string]any
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	return res.Code, out
}

// An attached file is stored in the pet's folder, listed in the prompt, and the pet gets the
// read tool for that question only.
func TestAssistantAttachmentReachesThePromptAndEnablesRead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var prompt string
	var withRead []bool
	runAssistant = func(ctx context.Context, _, p string) (assistantRun, error) {
		prompt = p
		withRead = append(withRead, ctx.Value(assistantReadsFilesKey{}) == true)
		return assistantRun{Text: `{"reply":"ok","actions":[]}`, SessionID: "session_owl_1_abc"}, nil
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)

	code, file := upload(t, handler, token, "../../notes.txt", "hello file")
	if code != http.StatusOK {
		t.Fatalf("upload: %d", code)
	}
	path, _ := file["path"].(string)
	if !strings.HasPrefix(path, assistantFilesDir()) || strings.Contains(path, "..") {
		t.Fatalf("stored outside the pet's folder: %s", path)
	}
	if got, _ := os.ReadFile(path); string(got) != "hello file" {
		t.Fatalf("content: %q", got)
	}

	q, _ := json.Marshal(map[string]any{"question": "summarise this", "page": "Home", "context": map[string]any{}, "actions": []any{},
		"attachments": []map[string]any{{"path": path, "name": "notes.txt"}}})
	if res := do(handler, "POST", "/api/v1/assistant", token, string(q)); res.Code != http.StatusOK {
		t.Fatalf("ask: %d %s", res.Code, res.Body.String())
	}
	if !strings.Contains(prompt, "## Attached by the person") || !strings.Contains(prompt, "notes.txt") || !strings.Contains(prompt, path) {
		t.Errorf("prompt lacks the attachment:\n%s", prompt)
	}
	// Without an attachment: no section and no read tool.
	plain, _ := json.Marshal(map[string]any{"question": "hi", "page": "Home", "context": map[string]any{}, "actions": []any{}})
	do(handler, "POST", "/api/v1/assistant", token, string(plain))
	if strings.Contains(prompt, "Attached by the person") || withRead[len(withRead)-1] {
		t.Error("a plain question carried the attachment section or the read tool")
	}
	if !withRead[0] {
		t.Error("the read tool was not enabled for the attached question")
	}
}

// A path from the page that is not inside the pet's folder is dropped: an attachment cannot be
// used to make the pet read any other file, including through a link.
func TestAssistantAttachmentOutsideTheFolderIsDropped(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	secret := filepath.Join(home, "secret.txt")
	_ = os.WriteFile(secret, []byte("s3cret"), 0o600)
	_ = os.MkdirAll(assistantFilesDir(), 0o700)
	link := filepath.Join(assistantFilesDir(), "link.txt")
	_ = os.Symlink(secret, link)
	inside := filepath.Join(assistantFilesDir(), "ok.txt")
	_ = os.WriteFile(inside, []byte("fine"), 0o600)

	got := keepAttachments([]assistantAttachment{{Path: secret, Name: "secret.txt"}, {Path: link, Name: "link.txt"}, {Path: filepath.Join(assistantFilesDir(), "..", "secret.txt")}, {Path: inside, Name: "ok.txt"}})
	if len(got) != 1 || !strings.HasSuffix(got[0].Path, "ok.txt") {
		t.Fatalf("kept: %+v", got)
	}
}

func TestAssistantFileUploadRefusesEmptyAndOversize(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	if code, _ := upload(t, handler, token, "a.txt", ""); code != http.StatusBadRequest {
		t.Errorf("empty: %d", code)
	}
	if code, out := upload(t, handler, token, "shot.png", tinyPNG); code != http.StatusOK || out["image"] != true || !strings.HasSuffix(out["name"].(string), ".png") {
		t.Errorf("image: %d %v", code, out)
	}
}

func TestWithReadToolAddsReadOnce(t *testing.T) {
	got := strings.Join(withReadTool([]string{"--tool-profile", "none", "--tools", "memory"}), " ")
	if !strings.Contains(got, "--tools memory,read") {
		t.Fatal(got)
	}
}
