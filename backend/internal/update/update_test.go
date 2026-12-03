package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.1.10", "0.1.9", true}, {"0.2.0", "0.1.0-dev", true}, {"0.1.0", "0.1.0", false}, {"v1.0", "0.9.9", true}, {"0.1.0", "0.1.1", false}} {
		if Newer(c.a, c.b) != c.want {
			t.Errorf("Newer(%s, %s)", c.a, c.b)
		}
	}
}

func pkg(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func TestInstallVerifiesAndSwaps(t *testing.T) {
	// A throwaway key pair stands in for the real one.
	pub, priv, _ := ed25519.GenerateKey(nil)
	old := PublicKeyOverride
	PublicKeyOverride = base64.StdEncoding.EncodeToString(pub)
	defer func() { PublicKeyOverride = old }()
	data := pkg(t, map[string]string{"Work Manager.app/Contents/Info.plist": "new", "Work Manager.app/Contents/MacOS/x": "bin"})
	good := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, data))
	serveSig := good
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest.json":
			_ = json.NewEncoder(w).Encode(Manifest{Version: "0.2.0", Notes: "Faster inbox", Platforms: map[string]Platform{platformKey(): {Signature: serveSig, URL: "http://" + r.Host + "/pkg.tar.gz"}}})
		case "/pkg.tar.gz":
			_, _ = w.Write(data)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	app := filepath.Join(dir, "Work Manager.app")
	_ = os.MkdirAll(filepath.Join(app, "Contents"), 0o755)
	_ = os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte("old"), 0o644)
	relaunched := ""
	u := &Updater{Current: "0.1.0", ManifestURL: srv.URL + "/latest.json", AppPath: app, Relaunch: func(a string) { relaunched = a }}
	st, err := u.Check(context.Background())
	if err != nil || !st.Available || st.Latest != "0.2.0" || st.Notes != "Faster inbox" {
		t.Fatalf("check: %+v %v", st, err)
	}
	// A tampered signature: refused, the app untouched.
	u.found.Signature = base64.StdEncoding.EncodeToString(make([]byte, 64))
	if err := u.Install(context.Background()); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("tampered: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(app, "Contents", "Info.plist")); string(b) != "old" {
		t.Fatal("a bad package touched the app")
	}
	_, _ = u.Check(context.Background())
	if err := u.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The legacy name comes back as Dispatch.app, the old bundle gone.
	renamed := filepath.Join(dir, AppName)
	if b, _ := os.ReadFile(filepath.Join(renamed, "Contents", "Info.plist")); string(b) != "new" {
		t.Fatalf("not swapped: %q", b)
	}
	if _, err := os.Stat(app); err == nil {
		t.Error("the old-named bundle is still there")
	}
	if relaunched != renamed || !u.Snapshot().Ready {
		t.Errorf("relaunch %q ready %v", relaunched, u.Snapshot().Ready)
	}
	if _, err := os.Stat(app + ".old"); err == nil {
		t.Error("old copy left behind")
	}
}

func TestPackagedAppTakesTheOnlyApp(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "Dispatch.app", "Contents"), 0o755)
	if got, err := packagedApp(dir, "Work Manager.app"); err != nil || filepath.Base(got) != "Dispatch.app" {
		t.Fatalf("got %q %v", got, err)
	}
	_ = os.MkdirAll(filepath.Join(dir, "Other.app"), 0o755)
	if _, err := packagedApp(dir, "Work Manager.app"); err == nil {
		t.Fatal("two apps: should refuse")
	}
}

// fakeHub stands in for the hub client: a handler behind a test server, with the Mac's token.
type fakeHub struct {
	base, token string
	forbidden   bool
}

func (f *fakeHub) Get(ctx context.Context, path string) (*http.Response, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, f.base+path, nil)
	req.Header.Set("Authorization", "Bearer "+f.token)
	return http.DefaultClient.Do(req)
}

func TestUpdatesComeFromTheHubAndNeverGitHub(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	old := PublicKeyOverride
	PublicKeyOverride = base64.StdEncoding.EncodeToString(pub)
	defer func() { PublicKeyOverride = old }()
	data := pkg(t, map[string]string{"Work Manager.app/Contents/Info.plist": "new"})
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, data))
	var paths []string
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		auth = append(auth, r.Header.Get("Authorization"))
		if r.Header.Get("Authorization") != "Bearer mac-token" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/latest.json":
			// The manifest was written for GitHub: the app must not follow that address.
			_ = json.NewEncoder(w).Encode(Manifest{Version: "0.2.0", Platforms: map[string]Platform{platformKey(): {Signature: sig, URL: "https://github.com/x/y/releases/download/v0.2.0/pkg.tar.gz"}}})
		case "/download/pkg.tar.gz":
			_, _ = w.Write(data)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	app := filepath.Join(dir, "Work Manager.app")
	_ = os.MkdirAll(filepath.Join(app, "Contents"), 0o755)
	_ = os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte("old"), 0o644)
	signed := false
	u := &Updater{Current: "0.1.0", AppPath: app, Hub: &fakeHub{base: srv.URL, token: "mac-token"}, SignedIn: func() bool { return signed }, Relaunch: func(string) {}}
	// Not signed in: it says so, and asks nobody.
	if _, err := u.Check(context.Background()); err != ErrNotSignedIn || len(paths) != 0 {
		t.Fatalf("unsigned: %v %v", err, paths)
	}
	signed = true
	st, err := u.Check(context.Background())
	if err != nil || !st.Available || st.Latest != "0.2.0" {
		t.Fatalf("check: %+v %v", st, err)
	}
	if err := u.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i, p := range paths {
		if auth[i] != "Bearer mac-token" {
			t.Errorf("%s was fetched without the Mac's token", p)
		}
	}
	if strings.Join(paths, ",") != "/latest.json,/download/pkg.tar.gz" {
		t.Fatalf("the app asked for %v", paths)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, AppName, "Contents", "Info.plist")); string(b) != "new" {
		t.Fatalf("not installed: %q", b)
	}
}

func TestNoGhAndNoGitHubInTheUpdater(t *testing.T) {
	src, err := os.ReadFile("update.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"api.github.com", `"gh"`, "GH_TOKEN", "auth\", \"token", "git clone", "git pull"} {
		if strings.Contains(string(src), bad) {
			t.Errorf("update.go still mentions %q", bad)
		}
	}
}

// The Windows hand-over script has to stop everything in the install folder before the installer runs, run it quietly in
// update mode and start the app again. It must also refuse a path that could break out of the quotes.
func TestWindowsUpdateScript(t *testing.T) {
	got, err := windowsUpdateScript(`C:\Users\me\AppData\Local\Temp\dispatch-update\Dispatch-Setup.exe`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"taskkill /F /IM " + windowsMainExe,
		"taskkill /F /IM " + windowsServerExe,
		"taskkill /F /IM " + windowsBridgeExe,
		`"C:\Users\me\AppData\Local\Temp\dispatch-update\Dispatch-Setup.exe" /P /UPDATE /R`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("script is missing %q:\n%s", want, got)
		}
	}
	// Stopping comes before installing.
	if strings.Index(got, "taskkill") > strings.Index(got, "/UPDATE") {
		t.Error("the installer runs before the app is stopped")
	}
	for _, bad := range []string{`C:\a" & calc & "`, "C:\\a\r\nformat c:", `C:\%TEMP%\x.exe`} {
		if _, err := windowsUpdateScript(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestPlatformKeyNamesThisComputer(t *testing.T) {
	want := "darwin-aarch64"
	if runtime.GOOS == "windows" {
		want = "windows-x86_64"
	}
	if platformKey() != want {
		t.Fatalf("platformKey = %q, want %q", platformKey(), want)
	}
}

// The Windows path downloads an installer and RUNS it, so the signature check is the whole safety story: a package that
// does not match the built-in key must be refused before any script is written or started.
func TestWindowsInstallRefusesATamperedInstaller(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	old := PublicKeyOverride
	PublicKeyOverride = base64.StdEncoding.EncodeToString(pub)
	defer func() { PublicKeyOverride = old }()
	setup := []byte("MZ pretend installer")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(setup) }))
	defer srv.Close()

	u := &Updater{}
	bad := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte("something else")))
	err := u.installWindows(context.Background(), Platform{URL: srv.URL + "/Dispatch-Setup-9.exe", Signature: bad}, "")
	if err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("a tampered installer was not refused: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(os.TempDir(), "dispatch-update", "update.cmd")); statErr == nil {
		t.Fatal("a script was written for an installer that failed its check")
	}
	if u.Snapshot().Ready {
		t.Fatal("marked ready after a refusal")
	}

	// A good signature gets as far as starting the script, which only works on Windows.
	good := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, setup))
	err = u.installWindows(context.Background(), Platform{URL: srv.URL + "/Dispatch-Setup-9.exe", Signature: good}, "")
	if runtime.GOOS != "windows" && (err == nil || !strings.Contains(err.Error(), "could not start the installer")) {
		t.Fatalf("a good package should reach the launch step: %v", err)
	}
}

// A package download is not cut off at the ordinary call timeout: it is bigger than a status call and a slow line (or a busy
// server) takes longer to read. The cut-off showed as "context deadline exceeded (Client.Timeout ... while reading body)".
func TestPackageDownloadUsesTheLongTimeout(t *testing.T) {
	u := &Updater{}
	if got := u.client().Timeout; got >= downloadTimeout {
		t.Fatalf("an ordinary call must stay short, got %s", got)
	}
	if got := u.bigClient().Timeout; got != downloadTimeout {
		t.Fatalf("the package download needs the long timeout, got %s", got)
	}
	if downloadTimeout < 10*time.Minute {
		t.Fatalf("too short for a slow line: %s", downloadTimeout)
	}
}
