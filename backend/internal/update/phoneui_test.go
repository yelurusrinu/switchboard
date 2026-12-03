package update

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func testSigner(t *testing.T) (func([]byte) string, ed25519.PublicKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return func(b []byte) string { return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, b)) }, pub
}

func TestPhoneUIRoundTrip(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"index.html":    "<html>hi</html>",
		"assets/a.js":   "console.log(1)",
		"pets/owl.svg":  "<svg/>",
		".gitkeep":      "",
		"phone-ui.json": "stale",
	})
	sign, pub := testSigner(t)
	if err := WritePhoneUI(dir, "9.9.9", 1, sign); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, PhoneUIFile))
	var ui PhoneUI
	if err := json.Unmarshal(raw, &ui); err != nil {
		t.Fatal(err)
	}
	sig, _ := base64.StdEncoding.DecodeString(ui.Signature)
	if !ed25519.Verify(pub, []byte(ui.Manifest), sig) {
		t.Fatal("the signature does not verify against the manifest string")
	}
	var m PhoneManifest
	if err := json.Unmarshal([]byte(ui.Manifest), &m); err != nil {
		t.Fatal(err)
	}
	if m.Version != "9.9.9" || m.MinShell != 1 {
		t.Fatalf("manifest = %+v", m)
	}
	var paths []string
	for _, f := range m.Files {
		paths = append(paths, f.Path)
	}
	if got := strings.Join(paths, ","); got != "assets/a.js,index.html,pets/owl.svg" {
		t.Fatalf("files = %s (the manifest, the zip and dotfiles must be left out, and sorted)", got)
	}
	z, _ := os.ReadFile(filepath.Join(dir, PhoneZipFile))
	if sha256Hex(z) != m.ZipSHA256 || int64(len(z)) != m.ZipSize {
		t.Fatal("the manifest's zip hash or size does not match the zip")
	}
	zr, err := zip.NewReader(bytes.NewReader(z), int64(len(z)))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != len(m.Files) {
		t.Fatalf("zip has %d files, manifest %d", len(zr.File), len(m.Files))
	}
	for i, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		if f.Name != m.Files[i].Path || sha256Hex(b) != m.Files[i].SHA256 {
			t.Fatalf("zip entry %s does not match its manifest line", f.Name)
		}
	}
}

func TestPhoneUIIsReproducible(t *testing.T) {
	dir := writeTree(t, map[string]string{"index.html": "x", "assets/b.js": "b", "assets/a.js": "a"})
	m1, z1, err := BuildPhoneBundle(dir, "1.0.0", 1)
	if err != nil {
		t.Fatal(err)
	}
	m2, z2, _ := BuildPhoneBundle(dir, "1.0.0", 1)
	if !bytes.Equal(m1, m2) || !bytes.Equal(z1, z2) {
		t.Fatal("the same tree gave different bytes")
	}
}

func TestPhoneUIRefusesWhatCannotRun(t *testing.T) {
	if _, _, err := BuildPhoneBundle(writeTree(t, map[string]string{"a.js": "x"}), "1.0.0", 1); err == nil {
		t.Fatal("a UI with no index.html must not be signed")
	}
	if _, _, err := BuildPhoneBundle(writeTree(t, map[string]string{"index.html": "x"}), " ", 1); err == nil {
		t.Fatal("a bundle with no version must not be signed")
	}
}

// The phone checks signatures against a key written into its Kotlin. If that
// copy drifted from the key the Mac signs with, every update would be refused
// (or worse, a stale key would be trusted). Pin them together.
func TestPhoneKeyMatchesMacKey(t *testing.T) {
	src, err := os.ReadFile("../../../app/android-overrides/DispatchUpdater.kt")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`PUBLIC_KEY\s*=\s*"([^"]+)"`).FindSubmatch(src)
	if m == nil {
		t.Fatal("DispatchUpdater.kt has no PUBLIC_KEY")
	}
	if string(m[1]) != PublicKey {
		t.Fatalf("the phone's key %s differs from the Mac's %s", m[1], PublicKey)
	}
}
