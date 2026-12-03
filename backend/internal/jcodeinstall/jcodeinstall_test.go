package jcodeinstall

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func serve(t *testing.T, name string, body []byte, sumOverride string) {
	t.Helper()
	sum := sha256.Sum256(body)
	if sumOverride == "" {
		sumOverride = hex.EncodeToString(sum[:])
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/"+Tag+"/SHA256SUMS", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%s  %s\n%s  other.tar.gz\n", sumOverride, name, strings.Repeat("0", 64))
	})
	mux.HandleFunc("/"+Tag+"/"+name, func(w http.ResponseWriter, _ *http.Request) { w.Write(body) })
	srv := httptest.NewServer(mux)
	old := BaseURL
	BaseURL = srv.URL
	t.Cleanup(func() { BaseURL = old; srv.Close() })
}

func bigBody() []byte { return bytes.Repeat([]byte("MZ"), 700_000) }

func TestInstallDownloadsAndVerifies(t *testing.T) {
	body := bigBody()
	serve(t, "jcode-windows-x86_64.exe", body, "")
	dir := filepath.Join(t.TempDir(), "jcode", "bin")
	var said []string
	path, err := install(context.Background(), dir, "amd64", func(s string) { said = append(said, s) })
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, "jcode.exe") {
		t.Fatalf("path %s", path)
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, body) {
		t.Fatal("the file on disk is not what was served")
	}
	if len(said) != 3 {
		t.Fatalf("progress: %v", said)
	}
}

func TestInstallRefusesAChecksumMismatch(t *testing.T) {
	serve(t, "jcode-windows-x86_64.exe", bigBody(), strings.Repeat("a", 64))
	dir := t.TempDir()
	if _, err := install(context.Background(), dir, "amd64", nil); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("expected a checksum refusal, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "jcode.exe")); err == nil {
		t.Fatal("a file that failed verification must not be left as jcode.exe")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".jcode-download-*")); len(left) != 0 {
		t.Fatalf("temp file left behind: %v", left)
	}
}

func TestInstallLeavesAnExistingCopyAlone(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "jcode.exe")
	os.WriteFile(existing, bigBody(), 0o755)
	// No server at all: if it tried to download, it would fail.
	BaseURL = "http://127.0.0.1:1"
	if p, err := install(context.Background(), dir, "amd64", nil); err != nil || p != existing {
		t.Fatalf("got %s %v", p, err)
	}
}

func TestAssetPerCPU(t *testing.T) {
	if a, _ := asset("amd64"); a != "jcode-windows-x86_64.exe" {
		t.Fatal(a)
	}
	if a, _ := asset("arm64"); a != "jcode-windows-aarch64.exe" {
		t.Fatal(a)
	}
	if _, err := asset("386"); err == nil {
		t.Fatal("an unsupported CPU must be refused")
	}
}

func TestNotWindowsHasNoManagedFolder(t *testing.T) {
	if Dir() != "" && filepath.Base(Dir()) != "bin" {
		t.Fatal("unexpected managed dir")
	}
}
