// Package update is Work Manager's self-update (ROADMAP M2), the design of
// equal-focus's Tauri updater: a `latest.json` manifest names the newest
// version and a signed `.app.tar.gz`; the app checks on launch and every six
// hours, and "Restart & install" downloads it, verifies the Ed25519
// signature against the public key built in, swaps the .app in place and
// relaunches. No DMG drag, no reinstall.
//
// Where builds live: the hub, the hosted Manager (manager.dev.equal.in). A Mac signs in there once (internal/hubclient) and
// fetches latest.json and the package with that sign-in. Nothing here talks to GitHub, runs `gh` or needs git, so a new Mac
// needs nothing installed to get updates. Who may update is the hub's list, and each check and download is in its audit log.
package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// PublicKey verifies update packages. Its private half is in
// ~/.config/work-manager/update-signing.key (cmd/sign-update).
const PublicKey = "Tbb5fXJUaf3QFs2vHc/j3eh12c3J40uWaYY6KQpU8E4="

// Manifest is latest.json, in equal-focus's (Tauri's) shape.
type Manifest struct {
	Version   string              `json:"version"`
	Notes     string              `json:"notes"`
	PubDate   string              `json:"pub_date"`
	Platforms map[string]Platform `json:"platforms"`
}

// Platform is one build: the package's URL and its signature.
type Platform struct {
	Signature string `json:"signature"`
	URL       string `json:"url"`
}

// platformKey names this machine's build in the manifest.
func platformKey() string {
	if runtime.GOOS == "windows" {
		return "windows-x86_64"
	}
	return "darwin-aarch64"
}

// State is what the app shows.
type State struct {
	Current     string    `json:"current"`
	Latest      string    `json:"latest,omitempty"`
	Available   bool      `json:"available"`
	Notes       string    `json:"notes,omitempty"`
	CheckedAt   time.Time `json:"checkedAt,omitempty"`
	Error       string    `json:"error,omitempty"`
	Installing  bool      `json:"installing,omitempty"`
	Progress    float64   `json:"progress,omitempty"`
	Installable bool      `json:"installable"`
	// Ready: installed on disk; restart to run it.
	Ready bool `json:"ready,omitempty"`
}

// Hub is where updates come from: the hosted Manager, with this Mac's sign-in (hubclient.Client).
type Hub interface {
	Get(ctx context.Context, path string) (*http.Response, error)
}

// ErrNotSignedIn is what a check says when there is no hub sign-in yet.
var ErrNotSignedIn = errors.New("sign in to your company hub to get updates")

// Updater checks and installs.
type Updater struct {
	// Hub is the only source in the app: latest.json and the package come from the hosted Manager, through this Mac's sign-in.
	// No GitHub, no `gh`, no git. Nil (or not signed in) means there is nothing to check yet.
	Hub Hub
	// SignedIn says whether the hub sign-in exists, so a check without one says so instead of failing oddly.
	SignedIn func() bool
	Current  string
	// ManifestURL overrides the GitHub lookup (tests, or a bucket).
	ManifestURL string
	HTTP        *http.Client
	// AppPath is the running .app; empty outside the bundle (then it only checks).
	AppPath string
	// Relaunch, when set, is called after the swap (tests).
	Relaunch func(app string)

	mu    sync.Mutex
	state State
	found *Platform
}

func (u *Updater) client() *http.Client {
	if u.HTTP != nil {
		return u.HTTP
	}
	return &http.Client{Timeout: 60 * time.Second}
}

// downloadTimeout bounds a whole package download. The 60 s of an ordinary call includes reading the body, so a package
// that took longer than that (a slow line, a busy server) was cut off with "context deadline exceeded ... while reading body".
var downloadTimeout = 15 * time.Minute

// bigClient is for the package itself, which is large: time for the whole body, still finite.
func (u *Updater) bigClient() *http.Client {
	if u.HTTP != nil {
		return u.HTTP
	}
	return &http.Client{Timeout: downloadTimeout}
}

// Downloader is a Hub that can fetch a large file with time to read all of it (hubclient.Client).
type Downloader interface {
	Download(ctx context.Context, path string) (*http.Response, error)
}

// Snapshot is the current state.
func (u *Updater) Snapshot() State {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := u.state
	s.Current = u.Current
	s.Installable = u.AppPath != ""
	return s
}

// Start checks now (on launch) and then once a day.
func (u *Updater) Start(ctx context.Context) {
	go func() {
		for {
			_, _ = u.Check(ctx)
			select {
			case <-ctx.Done():
				return
			case <-time.After(CheckEvery):
			}
		}
	}()
}

// CheckEvery: how often a running app looks for a newer version (also on
// every launch).
const CheckEvery = 24 * time.Hour

func (u *Updater) get(ctx context.Context, url, accept string) (*http.Response, error) {
	return u.getWith(ctx, u.client(), url, accept)
}

func (u *Updater) getWith(ctx context.Context, cl *http.Client, url, accept string) (*http.Response, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	res, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("HTTP %d from %s", res.StatusCode, url)
	}
	return res, nil
}

// Check reads the manifest and says whether it is newer.
func (u *Updater) Check(ctx context.Context) (State, error) {
	var m Manifest
	var err error
	var res *http.Response
	switch {
	case u.ManifestURL != "":
		// A fixed address (tests, or a mirror): read as it is.
		res, err = u.get(ctx, u.ManifestURL, "")
	case u.Hub != nil && (u.SignedIn == nil || u.SignedIn()):
		res, err = u.Hub.Get(ctx, "/latest.json")
		if err == nil && res.StatusCode != http.StatusOK {
			res.Body.Close()
			err = fmt.Errorf("the hub answered %d", res.StatusCode)
			if res.StatusCode == http.StatusNotFound {
				err = errors.New("nothing has been published to the hub yet")
			}
		}
	default:
		err = ErrNotSignedIn
	}
	if err == nil {
		err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&m)
		res.Body.Close()
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.state.CheckedAt = time.Now()
	if err != nil {
		u.state.Error = err.Error()
		return u.state, err
	}
	p, ok := m.Platforms[platformKey()]
	if !ok {
		u.state.Error = "no build for this computer in the latest release"
		return u.state, errors.New(u.state.Error)
	}
	// From the hub the package is fetched by its file name, whatever address the manifest was written with.
	if u.ManifestURL == "" {
		p.URL = hubFilePrefix + filepath.Base(p.URL)
	}
	u.state.Error = ""
	u.state.Latest, u.state.Notes = m.Version, m.Notes
	u.state.Available = Newer(m.Version, u.Current)
	if u.state.Available {
		u.found = &p
	} else {
		u.found = nil
	}
	return u.state, nil
}

// Newer: a > b, comparing dotted numbers ("0.1.10" > "0.1.9"); "-dev" and
// the like are ignored.
func Newer(a, b string) bool {
	pa, pb := parts(a), parts(b)
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func parts(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+ "); i >= 0 {
		v = v[:i]
	}
	var out []int
	for _, p := range strings.Split(v, ".") {
		n, _ := strconv.Atoi(p)
		out = append(out, n)
	}
	return out
}

// Install downloads, verifies, swaps and relaunches.
func (u *Updater) Install(ctx context.Context) error {
	u.mu.Lock()
	found, app := u.found, u.AppPath
	if found == nil {
		u.mu.Unlock()
		return errors.New("no update to install; check again")
	}
	if app == "" {
		u.mu.Unlock()
		return errors.New("this copy is not running from the app bundle, so it cannot replace itself")
	}
	if u.state.Installing {
		u.mu.Unlock()
		return errors.New("already installing")
	}
	u.state.Installing, u.state.Progress, u.state.Error = true, 0, ""
	u.mu.Unlock()
	err := u.install(ctx, *found, app)
	u.mu.Lock()
	u.state.Installing = false
	if err != nil {
		u.state.Error = err.Error()
	}
	u.mu.Unlock()
	return err
}

// hubFilePrefix marks a package that is fetched from the hub (the rest of the address is the file name).
const hubFilePrefix = "hub:download/"

func (u *Updater) install(ctx context.Context, p Platform, app string) error {
	if runtime.GOOS == "windows" {
		return u.installWindows(ctx, p, app)
	}
	tmp, err := os.MkdirTemp("", "work-manager-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	pkg := filepath.Join(tmp, "update.tar.gz")
	if err := u.download(ctx, p, pkg); err != nil {
		return err
	}
	data, err := os.ReadFile(pkg)
	if err != nil {
		return err
	}
	if err := Verify(data, p.Signature); err != nil {
		return err
	}
	staged := filepath.Join(tmp, "new")
	if err := untar(data, staged); err != nil {
		return err
	}
	newApp, err := packagedApp(staged, filepath.Base(app))
	if err != nil {
		return err
	}
	// Swap: old aside, new in, old removed. Put back on failure. An app
	// still called by its old name comes back under the new one, beside it.
	dest := app
	if filepath.Base(app) == LegacyAppName {
		dest = filepath.Join(filepath.Dir(app), AppName)
		if _, err := os.Stat(dest); err == nil {
			dest = app // something already has that name: leave both alone
		}
	}
	old := app + ".old"
	_ = os.RemoveAll(old)
	if err := os.Rename(app, old); err != nil {
		return fmt.Errorf("could not move the running app aside: %w", err)
	}
	if err := copyDir(newApp, dest); err != nil {
		_ = os.RemoveAll(dest)
		_ = os.Rename(old, app)
		return fmt.Errorf("could not put the new app in place: %w", err)
	}
	_ = os.RemoveAll(old)
	app = dest
	// Downloaded bytes carry no quarantine flag (we wrote them), so
	// Gatekeeper does not re-prompt. The page asks the native shell to
	// restart into it (the shell owns this process).
	if u.Relaunch != nil {
		u.Relaunch(app)
	}
	u.mu.Lock()
	u.state.Available, u.found = false, nil
	u.state.Ready = true
	u.mu.Unlock()
	return nil
}

// download fetches the package (from the hub with its sign-in, or from a plain address) into path, reporting progress.
func (u *Updater) download(ctx context.Context, p Platform, path string) error {
	var res *http.Response
	var err error
	if name, ok := strings.CutPrefix(p.URL, hubFilePrefix); ok {
		if u.Hub == nil {
			return ErrNotSignedIn
		}
		if d, ok := u.Hub.(Downloader); ok {
			res, err = d.Download(ctx, "/download/"+name)
		} else {
			res, err = u.Hub.Get(ctx, "/download/"+name)
		}
		if err == nil && res.StatusCode != http.StatusOK {
			res.Body.Close()
			err = fmt.Errorf("the hub answered %d for the update", res.StatusCode)
		}
	} else {
		res, err = u.getWith(ctx, u.bigClient(), p.URL, "")
	}
	if err != nil {
		return err
	}
	defer res.Body.Close()
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	total := res.ContentLength
	var n int64
	buf := make([]byte, 256<<10)
	for {
		k, rerr := res.Body.Read(buf)
		if k > 0 {
			if _, werr := f.Write(buf[:k]); werr != nil {
				f.Close()
				return werr
			}
			n += int64(k)
			if total > 0 {
				u.mu.Lock()
				u.state.Progress = float64(n) / float64(total)
				u.mu.Unlock()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return rerr
		}
	}
	return f.Close()
}

// PublicKeyOverride replaces the built-in key (tests only).
var PublicKeyOverride string

// Verify checks a package against the built-in public key.
func Verify(data []byte, signature string) error {
	key := PublicKey
	if PublicKeyOverride != "" {
		key = PublicKeyOverride
	}
	pub, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("the built-in update key is not valid")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signature))
	if err != nil || !ed25519.Verify(ed25519.PublicKey(pub), data, sig) {
		return errors.New("the update's signature does not match: not installed")
	}
	return nil
}

// AppName is the bundle's name on disk; LegacyAppName what it was before.
const (
	AppName       = "Dispatch.app"
	LegacyAppName = "Work Manager.app"
)

// packagedApp finds the app in an unpacked package: the one with the running
// app's name, else the only .app in it. The app was renamed (Work Manager.app
// → Dispatch.app), and packages may carry either name; it is always installed
// over the running one, so the name on disk stays what it is.
func packagedApp(staged, name string) (string, error) {
	if st, err := os.Stat(filepath.Join(staged, name)); err == nil && st.IsDir() {
		return filepath.Join(staged, name), nil
	}
	entries, _ := os.ReadDir(staged)
	var apps []string
	for _, e := range entries {
		if e.IsDir() && strings.HasSuffix(e.Name(), ".app") {
			apps = append(apps, filepath.Join(staged, e.Name()))
		}
	}
	if len(apps) != 1 {
		return "", fmt.Errorf("the package does not contain %s", name)
	}
	return apps[0], nil
}

func untar(data []byte, dest string) error {
	gz, err := gzip.NewReader(strings.NewReader(string(data)))
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		target := filepath.Join(dest, h.Name)
		if !strings.HasPrefix(target, filepath.Clean(dest)+string(os.PathSeparator)) {
			return fmt.Errorf("bad path in package: %s", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, os.FileMode(h.Mode)|0o700); err != nil {
				return err
			}
		case tar.TypeSymlink:
			_ = os.MkdirAll(filepath.Dir(target), 0o755)
			if err := os.Symlink(h.Linkname, target); err != nil {
				return err
			}
		case tar.TypeReg:
			_ = os.MkdirAll(filepath.Dir(target), 0o755)
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(h.Mode))
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			out.Close()
		}
	}
}

func copyDir(src, dst string) error {
	// ditto keeps code signatures, extended attributes and symlinks intact.
	if out, err := exec.Command("ditto", src, dst).CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
