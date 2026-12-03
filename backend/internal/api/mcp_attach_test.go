package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAttachableFilesReadsRealFilesAndRefusesTheRest(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "app.apk")
	if err := os.WriteFile(f, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := attachableFiles(map[string]any{"files": []string{f}})
	if err != nil || len(got) != 1 || got[0].Name != "app.apk" {
		t.Fatalf("%+v %v", got, err)
	}
	if b, _ := base64.StdEncoding.DecodeString(got[0].Data); string(b) != "hello" {
		t.Fatalf("data %q", b)
	}
	if _, err := attachableFiles(map[string]any{"files": []string{dir}}); err == nil || !strings.Contains(err.Error(), "not a file") {
		t.Fatalf("folder: %v", err)
	}
	if _, err := attachableFiles(map[string]any{"files": []string{filepath.Join(dir, "missing")}}); err == nil || !strings.Contains(err.Error(), "cannot find") {
		t.Fatalf("missing: %v", err)
	}
	if got, err := attachableFiles(map[string]any{}); err != nil || len(got) != 0 {
		t.Fatalf("none: %v %v", got, err)
	}
	if n := attachedNote(map[string]any{"files": []string{f}}); n != " (with app.apk)" {
		t.Fatalf("note %q", n)
	}
}

// A real-sized file (the phone app is about 16 MB) must get through the DM
// endpoint's body limit once it is base64: this was refused as "not valid".
func TestSlackMessageAcceptsAFileSizedBody(t *testing.T) {
	big := make([]byte, 16<<20)
	body := `{"to":"me","text":"x","files":[{"name":"a.apk","data":"` + base64.StdEncoding.EncodeToString(big) + `"}]}`
	if int64(len(body)) <= 2<<20 {
		t.Fatal("test body should be well over the ordinary limit")
	}
	if int64(len(body)) > composedLimit {
		t.Fatalf("a 16 MB file (%d bytes encoded) exceeds composedLimit %d", len(body), composedLimit)
	}
}

// The Dispatch app is about 26 MB as a dmg. It is refused neither by the tool's own cap nor by the route's body limit,
// and the route really accepts it: through the HTTP handler, with a body that large.
func TestASlackDMWithAnAppSizedFileIsAccepted(t *testing.T) {
	if testing.Short() {
		t.Skip("moves a 27 MB body")
	}
	dir := t.TempDir()
	dmg := filepath.Join(dir, "Dispatch.dmg")
	if err := os.WriteFile(dmg, make([]byte, 27<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := attachableFiles(map[string]any{"files": []string{dmg}})
	if err != nil || len(files) != 1 {
		t.Fatalf("a 27 MB file must be attachable: %v", err)
	}
	// Through the route: it must get past reading the body (and then fail only because Slack is not connected here).
	_, h, token := waServer(t) // a server with the Inbox on and no Slack connected: the route reads the body, then says so
	body, _ := json.Marshal(map[string]any{"to": "me", "text": "latest build", "files": files})
	if int64(len(body)) <= composedLimit {
		t.Fatalf("this test should use a body larger than mail's limit (%d), got %d", composedLimit, len(body))
	}
	res := do(h, "POST", "/api/v1/inbox/slack/message", token, string(body))
	if res.Code == http.StatusBadRequest && strings.Contains(res.Body.String(), "request body is not valid") {
		t.Fatalf("a 27 MB DM was refused as an invalid body: %d %s", res.Code, res.Body.String())
	}
}

// 50 MB is the ceiling (what Slack takes), and a bigger total is refused with a message that says so.
func TestSlackAttachmentCeilingIs50MB(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.bin"), filepath.Join(dir, "b.bin")
	for _, f := range []string{a, b} {
		fh, err := os.Create(f)
		if err != nil {
			t.Fatal(err)
		}
		_ = fh.Truncate(26 << 20) // sparse: costs no disk
		fh.Close()
	}
	if _, err := attachableFiles(map[string]any{"files": []string{a}}); err != nil {
		t.Fatalf("26 MB alone is fine: %v", err)
	}
	_, err := attachableFiles(map[string]any{"files": []string{a, b}})
	if err == nil || !strings.Contains(err.Error(), "50 MB at most") {
		t.Fatalf("52 MB together must be refused, saying 50 MB: %v", err)
	}
	// The route's limit holds exactly 50 MB of file, once it is base64 and has its text and names around it.
	if need := int64((50<<20)*4/3) + 4096; slackMessageLimit < need {
		t.Fatalf("slackMessageLimit %d cannot hold 50 MB of file as base64 (%d)", slackMessageLimit, need)
	}
}

// Mail keeps its own, smaller limit: Gmail refuses about 25 MB, and this change is for Slack only.
func TestMailBodyLimitIsUnchanged(t *testing.T) {
	if composedLimit != 26<<20 {
		t.Fatalf("composedLimit moved to %d", composedLimit)
	}
	if slackMessageLimit <= composedLimit {
		t.Fatalf("Slack's limit (%d) should be the larger one (mail %d)", slackMessageLimit, composedLimit)
	}
}
