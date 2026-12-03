package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Voice dictation is a proxy, so the things worth testing are the boundary
// behaviours: that audio reaches the speech server in the shape it expects,
// that the transcript comes back, and that a missing or unhappy server is a
// clear refusal rather than a hang or a panic.

// newSpeechTestServer builds an API server with one account, since dictation is
// authenticated like every other session action.
//
// The account is made directly in the store rather than through a sign-up
// endpoint: there is no longer such a thing. People arrive through Google, and
// a test that drove a real OAuth round trip to check a transcription would be
// testing the wrong thing.
func newSpeechTestServer(t *testing.T) (http.Handler, string) {
	t.Helper()
	srv, handler := newTestServer(t)
	_, token, err := srv.Store.UpsertSSOUser(context.Background(),
		"google_voice", "voice@equal.in", "Voice Tester", store.RoleAdmin)
	if err != nil {
		t.Fatalf("creating the test account: %v", err)
	}
	return handler, token
}

func postAudio(t *testing.T, handler http.Handler, token string, audio []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("audio", "speech.webm")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(audio); err != nil {
		t.Fatalf("write audio: %v", err)
	}
	form.Close()

	req := httptest.NewRequest("POST", "/api/v1/speech/transcribe", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	return res
}

func TestTranscribeReturnsText(t *testing.T) {
	// Stands in for the local Whisper server, and asserts the request shape
	// while it is at it: a wrong field name would otherwise show up only as a
	// silent empty transcript in the UI.
	var gotModel, gotFilename string
	speech := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("upstream parse: %v", err)
		}
		gotModel = r.FormValue("model")
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Fatalf("upstream file: %v", err)
		}
		defer file.Close()
		gotFilename = header.Filename
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"text":"  refactor the parser  "}`))
	}))
	defer speech.Close()
	t.Setenv("JCODE_MANAGER_SPEECH_URL", speech.URL)

	handler, token := newSpeechTestServer(t)
	res := postAudio(t, handler, token, bytes.Repeat([]byte{7}, 2048))

	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", res.Code, res.Body.String())
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// Trimmed: whisper.cpp pads transcripts with leading spaces, and that
	// padding would land in the composer.
	if body.Text != "refactor the parser" {
		t.Errorf("text = %q, want %q", body.Text, "refactor the parser")
	}
	if gotFilename != "speech.webm" {
		t.Errorf("filename = %q", gotFilename)
	}
	if gotModel == "" {
		t.Error("model was not sent; OpenAI-compatible servers require it")
	}
}

func TestTranscribePlainTextReply(t *testing.T) {
	// Some whisper.cpp configurations answer plain text. Losing a perfectly
	// good transcription to a JSON decode error would be the worst outcome.
	speech := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello there"))
	}))
	defer speech.Close()
	t.Setenv("JCODE_MANAGER_SPEECH_URL", speech.URL)

	handler, token := newSpeechTestServer(t)
	res := postAudio(t, handler, token, bytes.Repeat([]byte{1}, 2048))
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d", res.Code)
	}
	if !strings.Contains(res.Body.String(), "hello there") {
		t.Errorf("body = %s", res.Body.String())
	}
}

func TestTranscribeRejectsEmptyAudio(t *testing.T) {
	handler, token := newSpeechTestServer(t)
	res := postAudio(t, handler, token, nil)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", res.Code)
	}
}

func TestTranscribeReportsUnreachableServer(t *testing.T) {
	// Port 1 has nothing on it. The user must be told the speech server is
	// absent, not left watching a spinner.
	t.Setenv("JCODE_MANAGER_SPEECH_URL", "http://127.0.0.1:1")

	handler, token := newSpeechTestServer(t)
	res := postAudio(t, handler, token, bytes.Repeat([]byte{3}, 2048))
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", res.Code)
	}
}

func TestTranscribeReportsUpstreamFailure(t *testing.T) {
	speech := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "model not loaded", http.StatusInternalServerError)
	}))
	defer speech.Close()
	t.Setenv("JCODE_MANAGER_SPEECH_URL", speech.URL)

	handler, token := newSpeechTestServer(t)
	res := postAudio(t, handler, token, bytes.Repeat([]byte{5}, 2048))
	if res.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", res.Code)
	}
}

func TestSpeechStatusReflectsAvailability(t *testing.T) {
	handler, token := newSpeechTestServer(t)

	speech := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Setenv("JCODE_MANAGER_SPEECH_URL", speech.URL)
	res := do(handler, "GET", "/api/v1/speech/status", token, "")
	if !strings.Contains(res.Body.String(), `"available":true`) {
		t.Errorf("expected available with a live server, got %s", res.Body.String())
	}
	speech.Close()

	t.Setenv("JCODE_MANAGER_SPEECH_URL", "http://127.0.0.1:1")
	res = do(handler, "GET", "/api/v1/speech/status", token, "")
	if !strings.Contains(res.Body.String(), `"available":false`) {
		t.Errorf("expected unavailable with no server, got %s", res.Body.String())
	}
}

func TestTranscribeRequiresAuth(t *testing.T) {
	handler, _ := newSpeechTestServer(t)
	res := postAudio(t, handler, "", bytes.Repeat([]byte{9}, 2048))
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", res.Code)
	}
}

// Dictation over silence must not type Whisper's prompt echo into a message.
func TestTranscribeDropsAPromptEchoForDictation(t *testing.T) {
	speech := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"text":"Terms: Hvað er hann? Terms: Hvað er hann? Terms: Hvað er hann? Thank you."}`))
	}))
	defer speech.Close()
	t.Setenv("JCODE_MANAGER_SPEECH_URL", speech.URL)
	handler, token := newSpeechTestServer(t)
	res := postAudio(t, handler, token, bytes.Repeat([]byte{7}, 2048))
	if res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	var got struct{ Text, Dropped string }
	_ = json.Unmarshal(res.Body.Bytes(), &got)
	if got.Text != "" || got.Dropped == "" {
		t.Fatalf("a prompt echo reached the message box: %+v", got)
	}
}
