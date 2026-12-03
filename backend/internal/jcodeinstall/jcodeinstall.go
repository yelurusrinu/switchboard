// Package jcodeinstall puts jcode on a Windows machine, in a folder Dispatch owns.
//
// jcode's own PowerShell installer edits the saved user PATH, which a running app never sees, and a jcode downloaded
// by hand lands in Downloads, which is on no PATH at all. So on Windows Dispatch fetches jcode itself, into
// %LOCALAPPDATA%\Dispatch\jcode\bin, and looks there first (winpath puts that folder at the front of PATH).
//
// The release is pinned, not "latest": the harness bridge shipped with Dispatch is built from the same jcode tag,
// and the two speak a wire protocol that has to match. Bumping Tag means rebuilding the bridge too
// (scripts/build-app.sh windows, JCODE_TAG).
//
// Nothing here runs on macOS or Linux, where jcode.sh's own installer is used. The code compiles everywhere so
// the download and checksum logic can be tested anywhere.
package jcodeinstall

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/bhargava/equal-work-manager/backend/internal/brand"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Tag is the jcode release Dispatch installs on Windows. Keep it equal to the bridge's JCODE_TAG.
const Tag = "v1.0.1"

// BaseURL is where release assets live. A variable so tests can point it at a local server.
var BaseURL = "https://github.com/1jehuang/jcode/releases/download"

// Dir is the folder the managed jcode.exe lives in, or "" when this machine has no such place.
func Dir() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	local := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if local == "" {
		return ""
	}
	return filepath.Join(local, brand.Name, "jcode", "bin")
}

// Path is where the managed jcode.exe is (or will be).
func Path() string {
	if d := Dir(); d != "" {
		return filepath.Join(d, "jcode.exe")
	}
	return ""
}

// Installed reports whether the managed copy is already in place.
func Installed() bool {
	p := Path()
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Size() > 1<<20
}

// asset is the release file for this CPU.
func asset(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "jcode-windows-x86_64.exe", nil
	case "arm64":
		return "jcode-windows-aarch64.exe", nil
	}
	return "", fmt.Errorf("no jcode build for Windows on %s", goarch)
}

// Install downloads jcode.exe into Dir, verified against the release's SHA256SUMS, and returns its path. Safe to
// call when it is already there (returns at once). progress, when set, is told what is happening.
func Install(ctx context.Context, progress func(string)) (string, error) {
	dir := Dir()
	if dir == "" {
		return "", errors.New("the managed jcode install is for Windows only")
	}
	return install(ctx, dir, runtime.GOARCH, progress)
}

func install(ctx context.Context, dir, goarch string, progress func(string)) (string, error) {
	say := func(s string) {
		if progress != nil {
			progress(s)
		}
	}
	dest := filepath.Join(dir, "jcode.exe")
	if st, err := os.Stat(dest); err == nil && !st.IsDir() && st.Size() > 1<<20 {
		return dest, nil
	}
	name, err := asset(goarch)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create %s: %w", dir, err)
	}

	client := &http.Client{Timeout: 15 * time.Minute}
	say("Checking the release checksums")
	sums, err := fetchText(ctx, client, fmt.Sprintf("%s/%s/SHA256SUMS", BaseURL, Tag))
	if err != nil {
		return "", fmt.Errorf("download SHA256SUMS: %w", err)
	}
	want := checksumFor(sums, name)
	if want == "" {
		return "", fmt.Errorf("SHA256SUMS for jcode %s does not list %s", Tag, name)
	}

	say("Downloading jcode " + Tag)
	tmp, err := os.CreateTemp(dir, ".jcode-download-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	got, err := download(ctx, client, fmt.Sprintf("%s/%s/%s", BaseURL, Tag, name), tmp)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", fmt.Errorf("download %s: %w", name, err)
	}
	if !strings.EqualFold(got, want) {
		return "", fmt.Errorf("the downloaded %s does not match the release checksum (expected %s, got %s)", name, want, got)
	}

	say("Installing jcode")
	// Replace atomically. If a stale copy is running Windows refuses; the error says so.
	_ = os.Remove(dest)
	if err := os.Rename(tmp.Name(), dest); err != nil {
		return "", fmt.Errorf("put jcode.exe in place: %w", err)
	}
	return dest, nil
}

func fetchText(ctx context.Context, c *http.Client, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return string(b), err
}

// download streams url into w and returns the SHA-256 of what was written.
func download(ctx context.Context, c *http.Client, url string, w io.Writer) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(w, h), resp.Body); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// checksumFor reads "<sha256>  <file>" lines (the sha256sum format) and returns the hash for name.
func checksumFor(sums, name string) string {
	sc := bufio.NewScanner(strings.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0])
		}
	}
	return ""
}

// Resolve turns the plain name "jcode" into the app's own jcode.exe once that is downloaded, so launching jcode never
// depends on PATH. Anything else (a path a test or an operator chose) passes through untouched, and so does "jcode"
// everywhere but Windows, where there is no managed copy.
func Resolve(binary string) string {
	if (binary == "jcode" || binary == "") && Installed() {
		return Path()
	}
	return binary
}
