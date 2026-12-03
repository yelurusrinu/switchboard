// Package speechsetup makes dictation work on a fresh Mac without the person
// installing anything.
//
// Dictation needs three things: a speech engine (whisper-server), ffmpeg (the
// engine converts the browser's WebM/Opus with it), and a speech model. The
// app carries the engine in its bundle; this package finds or fetches the
// other two, starts the engine on this Mac only (127.0.0.1:2022, where the
// speech proxy already looks), and keeps it running.
//
// Rules it keeps:
//   - Something already answering on the speech port is used as it is (a
//     VoiceMode install, a developer's own server). Nothing is started beside it.
//   - Downloads resume, are checked against a pinned sha256 before they are
//     used, and land under the app's own folder, never in system places.
//   - ffmpeg already on the Mac (Homebrew) is used rather than fetched.
//   - The engine listens on loopback only: audio never leaves the Mac.
package speechsetup

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// A pinned download: where, how big, and its sha256 (of the file as served).
type Asset struct {
	URL    string
	Size   int64
	SHA256 string
}

// Default assets. The model is whisper large-v3-turbo q5_0 (the one Dispatch
// was tuned on: it hears names and room audio far better than base). Hashes
// are the publishers' own: Hugging Face's LFS hash for the model, and the
// release asset of eugeneware/ffmpeg-static b6.1.1 for ffmpeg.
var (
	ModelFile    = "ggml-large-v3-turbo-q5_0.bin"
	DefaultModel = Asset{
		URL:    "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/" + ModelFile,
		Size:   574041195,
		SHA256: "394221709cd5ad1f40c46e6031ca61bce88931e6e088c188294c6d5a55ffa7e2",
	}
	// The voice-activity model (Silero, 0.9 MB). With it the engine only listens to the stretches that hold a voice, so a
	// quiet room, a fan or music no longer comes back as "Thank you." or "*gunshot*" (Whisper invents those for silence).
	VADFile    = "ggml-silero-v6.2.0.bin"
	DefaultVAD = Asset{
		URL:    "https://huggingface.co/ggml-org/whisper-vad/resolve/main/" + VADFile,
		Size:   885098,
		SHA256: "2aa269b785eeb53a82983a20501ddf7c1d9c48e33ab63a41391ac6c9f7fb6987",
	}
	DefaultFFmpeg = Asset{
		URL:    "https://github.com/eugeneware/ffmpeg-static/releases/download/b6.1.1/ffmpeg-darwin-arm64.gz",
		Size:   19246198,
		SHA256: "8923876afa8db5585022d7860ec7e589af192f441c56793971276d450ed3bbfa",
	}
)

// Part is one thing dictation needs, as the screen shows it.
type Part struct {
	ID    string `json:"id"` // engine | ffmpeg | model
	Label string `json:"label"`
	State string `json:"state"` // ready | pending | working | error
	Done  int64  `json:"done,omitempty"`
	Total int64  `json:"total,omitempty"`
	Note  string `json:"note,omitempty"` // "found on this Mac", "downloaded"
}

// Status is everything the onboarding step needs.
type Status struct {
	Ready   bool   `json:"ready"`  // dictation works now
	Busy    bool   `json:"busy"`   // setting up right now
	Source  string `json:"source"` // "app" (this app's engine), "existing" (one already running), "" (not yet)
	Error   string `json:"error,omitempty"`
	Parts   []Part `json:"parts"`
	Offered bool   `json:"offered"` // this Mac can run it (Apple silicon with the engine bundled, or one running)
}

// Manager sets dictation up and keeps its engine running.
type Manager struct {
	// Dir is the app's own folder for this (models, ffmpeg, scratch, log).
	Dir string
	// Engine is the whisper-server binary to run. Empty: look for one beside
	// the server binary.
	Engine string
	// Addr is where the engine listens and the speech proxy looks.
	Addr   string // default 127.0.0.1:2022
	Model  Asset
	FFmpeg Asset
	// VAD is the voice-activity model. Empty: DefaultVAD.
	VAD Asset
	// ReuseModels are folders that may already hold the model (VoiceMode's).
	ReuseModels []string
	Log         *slog.Logger
	HTTP        *http.Client

	mu      sync.Mutex
	busy    bool
	err     string
	source  string
	parts   map[string]*Part
	cmd     *exec.Cmd
	stopped bool
	cancel  context.CancelFunc
}

func (m *Manager) log() *slog.Logger {
	if m.Log != nil {
		return m.Log
	}
	return slog.Default()
}

func (m *Manager) addr() string {
	if m.Addr != "" {
		return m.Addr
	}
	return "127.0.0.1:2022"
}

func (m *Manager) client() *http.Client {
	if m.HTTP != nil {
		return m.HTTP
	}
	return &http.Client{Timeout: 0}
}

func (m *Manager) modelAsset() Asset {
	if m.Model.URL != "" {
		return m.Model
	}
	return DefaultModel
}

func (m *Manager) ffmpegAsset() Asset {
	if m.FFmpeg.URL != "" {
		return m.FFmpeg
	}
	return DefaultFFmpeg
}

func (m *Manager) vadAsset() Asset {
	if m.VAD.URL != "" {
		return m.VAD
	}
	return DefaultVAD
}

func (m *Manager) modelPath() string  { return filepath.Join(m.Dir, "models", ModelFile) }
func (m *Manager) vadPath() string    { return filepath.Join(m.Dir, "models", VADFile) }
func (m *Manager) ffmpegPath() string { return filepath.Join(m.Dir, "bin", "ffmpeg") }

// engineBinary is the whisper-server to run, or "".
func (m *Manager) engineBinary() string {
	cands := []string{m.Engine}
	if exe, err := os.Executable(); err == nil {
		cands = append(cands, filepath.Join(filepath.Dir(exe), "whisper-server"))
	}
	for _, c := range cands {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return c
		}
	}
	return ""
}

// findFFmpeg: Homebrew's or the system's first, then the one this app fetched.
func (m *Manager) findFFmpeg() string {
	// JCM_SPEECH_NO_SYSTEM_FFMPEG makes it ignore the Mac's own, so a fresh Mac
	// can be tried on one that has it (tests and checks only).
	if os.Getenv("JCM_SPEECH_NO_SYSTEM_FFMPEG") != "" {
		if st, err := os.Stat(m.ffmpegPath()); err == nil && st.Mode()&0o111 != 0 {
			return m.ffmpegPath()
		}
		return ""
	}
	for _, p := range []string{"/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg"} {
		if st, err := os.Stat(p); err == nil && st.Mode()&0o111 != 0 {
			return p
		}
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	if st, err := os.Stat(m.ffmpegPath()); err == nil && st.Mode()&0o111 != 0 {
		return m.ffmpegPath()
	}
	return ""
}

// findModel: ours, or an identical one a VoiceMode install already has.
func (m *Manager) findModel() string {
	a := m.modelAsset()
	paths := []string{m.modelPath()}
	for _, d := range m.ReuseModels {
		paths = append(paths, filepath.Join(d, ModelFile))
	}
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && st.Size() == a.Size {
			return p
		}
	}
	return ""
}

// findVAD is the voice-activity model if it is already here (right size), else "".
func (m *Manager) findVAD() string {
	if st, err := os.Stat(m.vadPath()); err == nil && st.Size() == m.vadAsset().Size {
		return m.vadPath()
	}
	return ""
}

// fetchVAD downloads the voice-activity model. It is small, and the engine still works without it (only noisier), so a
// failure here is logged by the caller and never stops dictation.
func (m *Manager) fetchVAD(ctx context.Context) error {
	return m.download(ctx, "vad", m.vadAsset(), m.vadPath())
}

// UsesVAD says whether the engine this Manager started listens only where there is a voice. False when the engine is
// someone else's (already running) or the voice model is missing: the transcription filter then has to do more.
func (m *Manager) UsesVAD() bool {
	m.mu.Lock()
	app := m.source == "app"
	m.mu.Unlock()
	return app && m.findVAD() != ""
}

// engineArgs is the command line for the speech engine.
//
// Listening only where there is a voice (--vad) and dropping the engine's own sound labels (--suppress-nst) is what stops
// silence and room noise coming back as "Thank you.", "." or "*gunshot*". Measured on this Mac with the real model: those
// clips returned that text without the flags and nothing with them, while ordinary speech, quiet speech under noise and
// one-word answers ("Yes.", "Stop.") came back the same. Without the voice model the engine still starts, without the flags.
func (m *Manager) engineArgs(port, model string, threads int) []string {
	args := []string{"--host", "127.0.0.1", "--port", port, "--model", model,
		"--inference-path", "/v1/audio/transcriptions", "--convert"}
	if threads > 0 {
		args = append(args, "--threads", fmt.Sprint(threads))
	}
	if vad := m.findVAD(); vad != "" {
		args = append(args, "--vad", "--vad-model", vad, "--suppress-nst")
	}
	return args
}

// answering: something already serves speech on the address.
func (m *Manager) answering() bool {
	c, err := net.DialTimeout("tcp", m.addr(), 400*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func (m *Manager) setPart(id string, f func(p *Part)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.parts == nil {
		m.parts = map[string]*Part{}
	}
	p := m.parts[id]
	if p == nil {
		p = &Part{ID: id}
		m.parts[id] = p
	}
	f(p)
}

// Status reports where setup stands without changing anything.
func (m *Manager) Status() Status {
	engine, ff, model := m.engineBinary(), m.findFFmpeg(), m.findModel()
	up := m.answering()
	m.mu.Lock()
	defer m.mu.Unlock()
	st := Status{Busy: m.busy, Error: m.err, Source: m.source}
	st.Offered = runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" && (engine != "" || up)
	mk := func(id, label string, have bool, note string) Part {
		p := Part{ID: id, Label: label, State: "pending"}
		if have {
			p.State, p.Note = "ready", note
		}
		if w := m.parts[id]; w != nil && !have {
			p.State, p.Done, p.Total, p.Note = w.State, w.Done, w.Total, w.Note
		}
		return p
	}
	engNote := "included with the app"
	if up && engine == "" {
		engNote = "already running on this Mac"
	}
	st.Parts = []Part{
		mk("engine", "Speech engine", engine != "" || up, engNote),
		mk("ffmpeg", "Audio converter (ffmpeg)", ff != "" || up, ffNote(ff)),
		mk("model", "Speech model (about 550 MB)", model != "" || up, modelNote(model, m.modelPath())),
	}
	st.Ready = up
	if up && st.Source == "" {
		st.Source = "existing"
	}
	return st
}

func ffNote(p string) string {
	if p == "" {
		return ""
	}
	return "found on this Mac"
}
func modelNote(p, own string) string {
	if p == "" {
		return ""
	}
	if p == own {
		return "downloaded"
	}
	return "found on this Mac"
}

// Ensure sets dictation up in the background and returns at once (poll
// Status). Safe to call again: while it runs, or once it is ready, it does
// nothing more.
func (m *Manager) Ensure(parent context.Context) {
	m.mu.Lock()
	if m.busy || m.cmd != nil {
		m.mu.Unlock()
		return
	}
	m.busy, m.err, m.stopped = true, "", false
	ctx, cancel := context.WithCancel(parent)
	m.cancel = cancel
	m.mu.Unlock()
	go func() {
		err := m.setup(ctx)
		m.mu.Lock()
		m.busy = false
		if err != nil && ctx.Err() == nil {
			m.err = err.Error()
			m.log().Warn("dictation setup failed", "error", err)
		}
		m.mu.Unlock()
	}()
}

func (m *Manager) setup(ctx context.Context) error {
	if m.answering() {
		m.mu.Lock()
		m.source = "existing"
		m.mu.Unlock()
		return nil
	}
	engine := m.engineBinary()
	if engine == "" {
		return errors.New("this copy of Dispatch has no speech engine in it. Reinstall the app, or run a Whisper server on this Mac")
	}
	// Engine is in the bundle: only note it.
	m.setPart("engine", func(p *Part) { p.State = "ready" })

	ff := m.findFFmpeg()
	if ff == "" {
		var err error
		if ff, err = m.fetchFFmpeg(ctx); err != nil {
			m.setPart("ffmpeg", func(p *Part) { p.State, p.Note = "error", err.Error() })
			return fmt.Errorf("ffmpeg: %w", err)
		}
	}
	model := m.findModel()
	if model == "" {
		var err error
		if model, err = m.fetchModel(ctx); err != nil {
			m.setPart("model", func(p *Part) { p.State, p.Note = "error", err.Error() })
			return fmt.Errorf("speech model: %w", err)
		}
	}
	if m.findVAD() == "" {
		if err := m.fetchVAD(ctx); err != nil {
			m.log().Warn("the voice-activity model could not be fetched; dictation will hear more background noise", "error", err)
		}
	}
	return m.start(ctx, engine, ff, model)
}

// ---------------------------------------------------------------- downloads

// download fetches a.URL to dest, resuming a partial file, reporting bytes,
// and moves it into place only when its sha256 matches.
func (m *Manager) download(ctx context.Context, id string, a Asset, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	part := dest + ".part"
	var have int64
	if st, err := os.Stat(part); err == nil {
		have = st.Size()
		if have > a.Size {
			_ = os.Remove(part)
			have = 0
		}
	}
	m.setPart(id, func(p *Part) { p.State, p.Done, p.Total, p.Note = "working", have, a.Size, "" })
	for attempt := 0; attempt < 4 && have < a.Size; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * 2 * time.Second):
			}
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
		if have > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
		}
		res, err := m.client().Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		flags := os.O_CREATE | os.O_WRONLY
		switch res.StatusCode {
		case http.StatusPartialContent:
			flags |= os.O_APPEND
		case http.StatusOK:
			// The server ignored the range (or this is a fresh start): start over.
			flags |= os.O_TRUNC
			have = 0
		default:
			res.Body.Close()
			if res.StatusCode >= 400 && res.StatusCode < 500 && res.StatusCode != http.StatusRequestedRangeNotSatisfiable {
				return fmt.Errorf("the download was refused (HTTP %d)", res.StatusCode)
			}
			if res.StatusCode == http.StatusRequestedRangeNotSatisfiable {
				_ = os.Remove(part)
				have = 0
			}
			continue
		}
		f, err := os.OpenFile(part, flags, 0o644)
		if err != nil {
			res.Body.Close()
			return err
		}
		buf := make([]byte, 256<<10)
		for {
			n, rerr := res.Body.Read(buf)
			if n > 0 {
				if _, werr := f.Write(buf[:n]); werr != nil {
					f.Close()
					res.Body.Close()
					return werr
				}
				have += int64(n)
				m.setPart(id, func(p *Part) { p.Done = have })
			}
			if rerr != nil {
				break
			}
		}
		f.Close()
		res.Body.Close()
	}
	if have != a.Size {
		return fmt.Errorf("the download stopped early (%d of %d bytes). Check the connection and try again", have, a.Size)
	}
	if got, err := fileSHA256(part); err != nil || got != a.SHA256 {
		_ = os.Remove(part)
		return errors.New("the downloaded file did not match its checksum, so it was thrown away. Try again")
	}
	return os.Rename(part, dest)
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (m *Manager) fetchModel(ctx context.Context) (string, error) {
	if err := m.download(ctx, "model", m.modelAsset(), m.modelPath()); err != nil {
		return "", err
	}
	m.setPart("model", func(p *Part) { p.State, p.Note = "ready", "downloaded" })
	return m.modelPath(), nil
}

// fetchFFmpeg downloads the gzip, checks it, and unpacks the one binary.
func (m *Manager) fetchFFmpeg(ctx context.Context) (string, error) {
	gz := filepath.Join(m.Dir, "bin", "ffmpeg.gz")
	if err := m.download(ctx, "ffmpeg", m.ffmpegAsset(), gz); err != nil {
		return "", err
	}
	in, err := os.Open(gz)
	if err != nil {
		return "", err
	}
	defer in.Close()
	zr, err := gzip.NewReader(in)
	if err != nil {
		return "", err
	}
	tmp := m.ffmpegPath() + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, zr); err != nil {
		out.Close()
		return "", err
	}
	out.Close()
	if err := os.Rename(tmp, m.ffmpegPath()); err != nil {
		return "", err
	}
	_ = os.Remove(gz)
	// Downloaded files carry the quarantine flag; a flagged helper may not run.
	_ = exec.Command("/usr/bin/xattr", "-d", "com.apple.quarantine", m.ffmpegPath()).Run()
	m.setPart("ffmpeg", func(p *Part) { p.State, p.Note = "ready", "downloaded" })
	return m.ffmpegPath(), nil
}

// ---------------------------------------------------------------- the engine

func (m *Manager) start(ctx context.Context, engine, ffmpeg, model string) error {
	host, port, err := net.SplitHostPort(m.addr())
	if err != nil {
		return err
	}
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return errors.New("the speech engine only listens on this Mac")
	}
	work := filepath.Join(m.Dir, "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	logf, _ := os.OpenFile(filepath.Join(m.Dir, "engine.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	threads := runtime.NumCPU() / 2
	if threads < 2 {
		threads = 2
	}
	if threads > 6 {
		threads = 6
	}
	cmd := exec.Command(engine, m.engineArgs(port, model, threads)...)
	// It writes scratch files to its working folder, and finds ffmpeg on PATH.
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(ffmpeg)+":/usr/bin:/bin:/usr/sbin:/sbin")
	if logf != nil {
		cmd.Stdout, cmd.Stderr = logf, logf
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("could not start the speech engine: %w", err)
	}
	m.mu.Lock()
	m.cmd = cmd
	m.source = "app"
	m.mu.Unlock()
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	go m.supervise(ctx, engine, ffmpeg, model, exited, logf)

	// Ready when it answers (the first start compiles Metal shaders: ~10 s).
	deadline := time.Now().Add(150 * time.Second)
	for time.Now().Before(deadline) {
		if m.healthy() {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
		m.mu.Lock()
		gone := m.cmd == nil
		m.mu.Unlock()
		if gone {
			return errors.New("the speech engine stopped while starting. See engine.log in the Dispatch folder")
		}
	}
	return errors.New("the speech engine did not start in time")
}

func (m *Manager) healthy() bool {
	c := &http.Client{Timeout: 2 * time.Second}
	res, err := c.Get("http://" + m.addr() + "/health")
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == http.StatusOK
}

// supervise restarts the engine if it dies (a few times), and ends with Stop.
func (m *Manager) supervise(ctx context.Context, engine, ffmpeg, model string, exited chan error, logf *os.File) {
	restarts := 0
	for {
		err := <-exited
		m.mu.Lock()
		stopped := m.stopped
		m.cmd = nil
		m.mu.Unlock()
		if stopped || ctx.Err() != nil || restarts >= 5 {
			if logf != nil {
				logf.Close()
			}
			if !stopped && restarts >= 5 {
				m.mu.Lock()
				m.err = "the speech engine keeps stopping. See engine.log in the Dispatch folder"
				m.mu.Unlock()
			}
			return
		}
		restarts++
		m.log().Warn("speech engine exited, restarting", "error", err, "attempt", restarts)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(restarts) * 2 * time.Second):
		}
		_, port, _ := net.SplitHostPort(m.addr())
		cmd := exec.Command(engine, m.engineArgs(port, model, 0)...)
		cmd.Dir = filepath.Join(m.Dir, "work")
		cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(ffmpeg)+":/usr/bin:/bin:/usr/sbin:/sbin")
		if logf != nil {
			cmd.Stdout, cmd.Stderr = logf, logf
		}
		if err := cmd.Start(); err != nil {
			m.mu.Lock()
			m.err = "could not restart the speech engine: " + err.Error()
			m.mu.Unlock()
			return
		}
		m.mu.Lock()
		m.cmd = cmd
		m.mu.Unlock()
		exited = make(chan error, 1)
		go func(c *exec.Cmd, ch chan error) { ch <- c.Wait() }(cmd, exited)
	}
}

// Stop ends the engine this manager started (never one it found running).
func (m *Manager) Stop() {
	m.mu.Lock()
	m.stopped = true
	cmd, cancel := m.cmd, m.cancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

// Reset forgets a failure so Ensure can try again.
func (m *Manager) Reset() {
	m.mu.Lock()
	m.err = ""
	for _, p := range m.parts {
		if p.State == "error" {
			p.State = "pending"
		}
	}
	m.mu.Unlock()
}
