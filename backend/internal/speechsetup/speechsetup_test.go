package speechsetup

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func asset(url string, b []byte) Asset { return Asset{URL: url, Size: int64(len(b)), SHA256: sum(b)} }

// A server that honours Range, and can cut the first answer short.
func fileServer(t *testing.T, data []byte, cutFirst int) (*httptest.Server, *int) {
	t.Helper()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		start := 0
		if rg := r.Header.Get("Range"); rg != "" {
			fmt.Sscanf(rg, "bytes=%d-", &start)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(data)-1, len(data)))
			w.WriteHeader(http.StatusPartialContent)
		}
		body := data[start:]
		if calls == 1 && cutFirst > 0 && cutFirst < len(body) {
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
			_, _ = w.Write(body[:cutFirst])
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			// Drop the connection mid-body.
			if hj, ok := w.(http.Hijacker); ok {
				c, _, _ := hj.Hijack()
				c.Close()
			}
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestDownloadResumesAfterADroppedConnection(t *testing.T) {
	data := bytes.Repeat([]byte("model-bytes-"), 20000)
	srv, calls := fileServer(t, data, 50000)
	m := &Manager{Dir: t.TempDir()}
	dest := filepath.Join(m.Dir, "models", "m.bin")
	if err := m.download(context.Background(), "model", asset(srv.URL, data), dest); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, data) {
		t.Fatal("the file is not what was served")
	}
	if *calls < 2 {
		t.Fatalf("expected a resumed second request, got %d", *calls)
	}
	if _, err := os.Stat(dest + ".part"); err == nil {
		t.Fatal("the partial file was left behind")
	}
}

func TestDownloadRefusesAWrongChecksumAndKeepsNothing(t *testing.T) {
	data := []byte("hello speech")
	srv, _ := fileServer(t, data, 0)
	bad := asset(srv.URL, data)
	bad.SHA256 = sum([]byte("something else"))
	m := &Manager{Dir: t.TempDir()}
	dest := filepath.Join(m.Dir, "models", "m.bin")
	err := m.download(context.Background(), "model", bad, dest)
	if err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("want a checksum error, got %v", err)
	}
	if _, e := os.Stat(dest); e == nil {
		t.Fatal("a file that failed its checksum was kept")
	}
	if _, e := os.Stat(dest + ".part"); e == nil {
		t.Fatal("a file that failed its checksum was left to resume from")
	}
}

func TestDownloadRefusedByTheServer(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	m := &Manager{Dir: t.TempDir()}
	err := m.download(context.Background(), "model", Asset{URL: srv.URL, Size: 10, SHA256: "x"}, filepath.Join(m.Dir, "a"))
	if err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("got %v", err)
	}
}

func TestFFmpegIsFetchedUnpackedAndRunnable(t *testing.T) {
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte("#!/bin/sh\necho ffmpeg-stub\n"))
	zw.Close()
	srv, _ := fileServer(t, gz.Bytes(), 0)
	m := &Manager{Dir: t.TempDir(), FFmpeg: asset(srv.URL, gz.Bytes())}
	p, err := m.fetchFFmpeg(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(p)
	if err != nil || st.Mode()&0o111 == 0 {
		t.Fatalf("not executable: %v %v", st, err)
	}
	if _, err := os.Stat(filepath.Join(m.Dir, "bin", "ffmpeg.gz")); err == nil {
		t.Fatal("the archive was left behind")
	}
}

func TestAnExistingModelIsReusedNotFetched(t *testing.T) {
	data := []byte("pretend this is 550 MB")
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, ModelFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
	m := &Manager{Dir: t.TempDir(), Model: asset("http://127.0.0.1:1/never", data), ReuseModels: []string{other}}
	if got := m.findModel(); got != filepath.Join(other, ModelFile) {
		t.Fatalf("did not reuse the model found on this Mac: %q", got)
	}
	// A truncated one (a download that died) is not taken for the real thing.
	_ = os.WriteFile(filepath.Join(other, ModelFile), data[:5], 0o644)
	if got := m.findModel(); got != "" {
		t.Fatalf("a truncated model was accepted: %q", got)
	}
}

func TestSomethingAlreadyAnsweringIsLeftAlone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer srv.Close()
	m := &Manager{Dir: t.TempDir(), Addr: strings.TrimPrefix(srv.URL, "http://")}
	m.Ensure(context.Background())
	waitFor(t, func() bool { return !m.Status().Busy })
	st := m.Status()
	if !st.Ready || st.Source != "existing" || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if m.cmd != nil {
		t.Fatal("started a second engine beside the one running")
	}
}

func TestMissingEngineSaysSo(t *testing.T) {
	m := &Manager{Dir: t.TempDir(), Addr: "127.0.0.1:1"}
	m.Ensure(context.Background())
	waitFor(t, func() bool { return !m.Status().Busy })
	if st := m.Status(); st.Ready || !strings.Contains(st.Error, "no speech engine") {
		t.Fatalf("%+v", st)
	}
}

// A stand-in engine: a shell script that serves /health on the port it is
// given, to prove the manager starts it loopback-only with the right
// arguments, waits for it, and stops it.
func TestEngineIsStartedOnLoopbackAndStopped(t *testing.T) {
	dir := t.TempDir()
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	argsFile := filepath.Join(dir, "args.txt")
	engine := filepath.Join(dir, "whisper-server")
	script := "#!/bin/sh\necho \"$@\" > " + argsFile + "\npwd >> " + argsFile + "\necho \"PATH=$PATH\" >> " + argsFile + "\nexec python3 -c \"\nimport http.server,sys\nclass H(http.server.BaseHTTPRequestHandler):\n  def do_GET(s):\n    s.send_response(200); s.end_headers(); s.wfile.write(b'ok')\n  def log_message(*a): pass\nhttp.server.HTTPServer(('127.0.0.1',$PORT),H).serve_forever()\n\"\n"
	script = strings.ReplaceAll(script, "$PORT", fmt.Sprint(port))
	if err := os.WriteFile(engine, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ff := filepath.Join(dir, "ffmpeg")
	_ = os.WriteFile(ff, []byte("#!/bin/sh\n"), 0o755)
	model := filepath.Join(dir, "m.bin")
	_ = os.WriteFile(model, []byte("m"), 0o644)
	m := &Manager{Dir: filepath.Join(dir, "app"), Engine: engine, Addr: fmt.Sprintf("127.0.0.1:%d", port), Model: Asset{URL: "x", Size: 1, SHA256: sum([]byte("m"))}, ReuseModels: []string{dir}}
	_ = os.MkdirAll(m.Dir, 0o755)
	// Make findModel pick the stand-in model by name.
	_ = os.Rename(model, filepath.Join(dir, ModelFile))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := m.start(ctx, engine, ff, filepath.Join(dir, ModelFile)); err != nil {
		t.Fatal(err)
	}
	if !m.healthy() {
		t.Fatal("not answering")
	}
	b, _ := os.ReadFile(argsFile)
	out := string(b)
	for _, want := range []string{"--host 127.0.0.1", fmt.Sprintf("--port %d", port), "--convert", "--inference-path /v1/audio/transcriptions", filepath.Join(m.Dir, "work"), "PATH=" + dir} {
		if !strings.Contains(out, want) {
			t.Errorf("the engine was not started with %q:\n%s", want, out)
		}
	}
	m.Stop()
	waitFor(t, func() bool { return !m.answering() })
}

func TestNonLoopbackAddressIsRefused(t *testing.T) {
	m := &Manager{Dir: t.TempDir(), Addr: "0.0.0.0:2022"}
	err := m.start(context.Background(), "/bin/true", "/bin/true", "/x")
	if err == nil || !strings.Contains(err.Error(), "only listens on this Mac") {
		t.Fatalf("got %v", err)
	}
}

func waitFor(t *testing.T, f func() bool) {
	t.Helper()
	for i := 0; i < 400; i++ {
		if f() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("timed out waiting")
}

// With the voice-activity model the engine only listens where there is a voice and drops its own sound labels, which is what
// stops silence coming back as "Thank you." Without the model it still starts (only noisier), so a failed 0.9 MB download
// can never take dictation down.
func TestEngineGetsVoiceFlagsOnlyWhenTheVoiceModelIsHere(t *testing.T) {
	dir := t.TempDir()
	m := &Manager{Dir: dir, VAD: Asset{URL: "x", Size: 3, SHA256: sum([]byte("vad"))}}
	without := strings.Join(m.engineArgs("2022", "/m.bin", 5), " ")
	if strings.Contains(without, "--vad") || strings.Contains(without, "--suppress-nst") {
		t.Fatalf("voice flags without the voice model: %s", without)
	}
	if !strings.Contains(without, "--model /m.bin") || !strings.Contains(without, "--threads 5") {
		t.Fatalf("the ordinary flags are missing: %s", without)
	}
	_ = os.MkdirAll(filepath.Join(dir, "models"), 0o755)
	_ = os.WriteFile(m.vadPath(), []byte("vad"), 0o644)
	with := strings.Join(m.engineArgs("2022", "/m.bin", 0), " ")
	for _, want := range []string{"--vad", "--vad-model " + m.vadPath(), "--suppress-nst"} {
		if !strings.Contains(with, want) {
			t.Errorf("missing %q in %s", want, with)
		}
	}
	if strings.Contains(with, "--threads") {
		t.Errorf("a restart passes no thread count: %s", with)
	}
}

func TestTheVoiceModelIsFetchedAndCheckedLikeTheOthers(t *testing.T) {
	data := []byte("pretend silero")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(data) }))
	defer srv.Close()
	m := &Manager{Dir: t.TempDir(), VAD: Asset{URL: srv.URL, Size: int64(len(data)), SHA256: sum(data)}}
	if m.findVAD() != "" {
		t.Fatal("found a model that is not there")
	}
	if err := m.fetchVAD(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m.findVAD() == "" {
		t.Fatal("not found after fetching")
	}
	bad := &Manager{Dir: t.TempDir(), VAD: Asset{URL: srv.URL, Size: int64(len(data)), SHA256: sum([]byte("other"))}}
	if err := bad.fetchVAD(context.Background()); err == nil || bad.findVAD() != "" {
		t.Fatal("a file with the wrong checksum was kept")
	}
}
