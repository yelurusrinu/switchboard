package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

// Voice dictation.
//
// The Manager does not transcribe anything itself: it forwards recorded audio to
// a local speech-to-text server that speaks the OpenAI transcription API, which
// is what VoiceMode's Whisper service (and most local equivalents) expose. Audio
// never leaves the machine.
//
// This is a proxy rather than a direct call from the browser for two reasons.
// The speech server sets no CORS headers, so a fetch from the page origin is
// refused before it starts; and routing through the Manager keeps the transcriber
// address a single server-side setting instead of something baked into the
// client bundle.
//
// Kokoro, the other half of a VoiceMode install, is text-to-speech: it makes
// audio from text. Dictation needs the opposite direction, so the mic button
// talks to Whisper.

// speechDefaultURL is VoiceMode's Whisper server on its documented port.
const speechDefaultURL = "http://127.0.0.1:2022"

// maxSpeechBytes caps one utterance. A minute of Opus-compressed speech is well
// under a megabyte, so this accepts a long dictation and refuses a file.
const maxSpeechBytes = 25 << 20

// speechBaseURL is the transcription server, overridable for a different port or
// a different local engine.
func speechBaseURL() string {
	if custom := strings.TrimSpace(os.Getenv("JCODE_MANAGER_SPEECH_URL")); custom != "" {
		return strings.TrimRight(custom, "/")
	}
	return speechDefaultURL
}

// handleSpeechStatus reports whether dictation is available.
//
// The UI asks before showing a microphone: an button that can only fail is worse
// than no button, and "no local speech server" is a setup fact the user can act
// on rather than an error to discover mid-sentence.
func (s *Server) handleSpeechStatus(w http.ResponseWriter, r *http.Request) {
	base := speechBaseURL()
	available := false

	// A TCP dial, not a request: some engines answer /health, some do not, and
	// all of them accept a connection when they are up.
	host := strings.TrimPrefix(strings.TrimPrefix(base, "http://"), "https://")
	if idx := strings.Index(host, "/"); idx >= 0 {
		host = host[:idx]
	}
	if !strings.Contains(host, ":") {
		host += ":80"
	}
	if conn, err := net.DialTimeout("tcp", host, 400*time.Millisecond); err == nil {
		conn.Close()
		available = true
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"available": available,
		"url":       base,
		// Whether the Mac can read a reply aloud (the phone's own voice often is missing).
		"speak": canSpeak(),
	})
}

// handleTranscribe forwards recorded audio and returns the text.
func (s *Server) handleTranscribe(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(maxSpeechBytes); err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "could not read the recording", err)
		return
	}
	file, header, err := r.FormFile("audio")
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "no audio was sent", err)
		return
	}
	defer file.Close()

	audio, err := io.ReadAll(io.LimitReader(file, maxSpeechBytes+1))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "could not read the recording", err)
		return
	}
	if len(audio) > maxSpeechBytes {
		s.fail(w, r, http.StatusRequestEntityTooLarge, sessions.CodeInvalidInput,
			"that recording is too long", nil)
		return
	}
	if len(audio) == 0 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "the recording was empty", nil)
		return
	}

	filename := header.Filename
	if filename == "" {
		filename = "speech.webm"
	}

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", filename)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeUnknown, "could not prepare the audio", err)
		return
	}
	if _, err := part.Write(audio); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeUnknown, "could not prepare the audio", err)
		return
	}
	// whisper.cpp ignores `model` but the OpenAI-compatible shape requires it,
	// and other local engines use it to pick weights.
	_ = form.WriteField("model", "whisper-1")
	_ = form.WriteField("response_format", "json")
	if language := strings.TrimSpace(r.FormValue("language")); language != "" {
		_ = form.WriteField("language", language)
	}
	// A spoken command to the assistant (mode=command): English, and a hint
	// with the app's commands and the people the user deals with, so "Slack"
	// and "Srijan" come back as themselves. The words are then read against
	// what the app can do (fixCommand).
	command := r.FormValue("mode") == "command"
	// A piece of a recording (a meeting, a voice note): long, noisy, often
	// silence. A prompt there is copied into the text ("Terms: ..." over
	// and over) and the language drifts, so recordings get English and no
	// prompt, as before 0.1.107. Dictation (short, deliberate) keeps the help.
	recording := strings.TrimSpace(r.FormValue("speakers")) != ""
	// Everything else (dictation) gets the same help with names and the
	// app's words, without the command-only readings.
	// mode=plain turns it off (a caller that wants Whisper as it is).
	speech := !command && !recording && r.FormValue("mode") != "plain"
	if recording && strings.TrimSpace(r.FormValue("language")) == "" {
		_ = form.WriteField("language", "en")
	}
	var contacts []string
	if command || speech {
		contacts = s.contactNames(r.Context())
	}
	if command {
		if strings.TrimSpace(r.FormValue("language")) == "" {
			_ = form.WriteField("language", "en")
		}
		_ = form.WriteField("prompt", commandHint(contacts))
	}
	// Vocabulary bias. Whisper treats `prompt` as prior context, so terms from
	// the session come back spelled correctly instead of as homophones: "RH"
	// is otherwise reliably heard as "Or H". Capped because the prompt window
	// is small and an over-long one starts to crowd out the audio itself.
	// Your people first (names are what it cannot guess), then the session's
	// terms.
	if speech {
		if strings.TrimSpace(r.FormValue("language")) == "" {
			_ = form.WriteField("language", "en")
		}
		vocabulary := strings.TrimSpace(r.FormValue("vocabulary"))
		if len(vocabulary) > 500 {
			vocabulary = truncateString(vocabulary, 500)
		}
		_ = form.WriteField("prompt", speechHint(contacts, vocabulary))
	}
	form.Close()

	endpoint := speechBaseURL() + "/v1/audio/transcriptions"
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, endpoint, &body)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeUnknown, "could not reach the speech server", err)
		return
	}
	req.Header.Set("Content-Type", form.FormDataContentType())

	// Generous, because a long utterance on CPU weights is slow, but bounded so
	// a wedged engine cannot hold the request open forever.
	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		s.fail(w, r, http.StatusServiceUnavailable, sessions.CodeServerConnectionFailed,
			fmt.Sprintf("no local speech server is answering at %s", speechBaseURL()), err)
		return
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeUnknown, "the speech server replied with nothing", err)
		return
	}
	if resp.StatusCode != http.StatusOK {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeUnknown,
			fmt.Sprintf("the speech server refused the audio (%d)", resp.StatusCode),
			fmt.Errorf("%s", strings.TrimSpace(string(payload))))
		return
	}

	// The OpenAI shape is {"text": "..."}; whisper.cpp also answers plain text
	// for some configurations, so a failed decode falls back to the raw body
	// rather than losing a transcription that arrived perfectly well.
	var decoded struct {
		Text string `json:"text"`
	}
	text := ""
	if err := json.Unmarshal(payload, &decoded); err == nil {
		text = decoded.Text
	} else {
		text = string(payload)
	}

	out := map[string]any{"text": strings.TrimSpace(text)}
	// A recording's piece where Whisper repeated a phrase ("Looks fine. Looks
	// fine. Looks fine." for one "looks fine") keeps it once; one that only
	// echoes a prompt ("Terms: ...") is dropped.
	if recording {
		if strings.HasPrefix(strings.TrimSpace(text), "Terms:") || strings.HasPrefix(strings.TrimSpace(text), "People:") {
			out["text"], out["dropped"] = "", "prompt echo"
		} else if isNoiseText(text, s.Speech != nil && s.Speech.UsesVAD()) {
			// Silence or room noise that Whisper wrote words for ("Thank you.", "*gunshot*").
			out["text"], out["dropped"] = "", "no speech heard"
		} else if c := collapseRepeats(text); c != strings.TrimSpace(text) {
			out["text"], out["heard"] = c, strings.TrimSpace(text)
		}
	}
	// Silence or noise: Whisper answers with its own prompt ("Terms: ...") or one
	// phrase over and over. For dictation that would be typed into the message,
	// so it is dropped and the page says nothing was recognised.
	if (command || speech) && looksLikeLoop(text) {
		out["text"], out["dropped"] = "", "no speech heard"
		s.writeJSON(w, http.StatusOK, out)
		return
	}
	if command || speech {
		heard := strings.TrimSpace(text)
		fixed := heard
		if command {
			fixed = fixCommand(heard, contacts)
		} else {
			fixed = fixSpeech(heard, contacts)
		}
		if fixed != heard {
			out["text"], out["heard"] = fixed, heard
		}
	}
	// Who said it (a recording's pieces): matched by voice to the speakers
	// heard so far in it, when the voiceprint server on this Mac is running.
	if key := strings.TrimSpace(r.FormValue("speakers")); key != "" && strings.TrimSpace(text) != "" {
		prefix := strings.TrimSpace(r.FormValue("speakerPrefix"))
		if prefix == "" {
			prefix = "Speaker"
		}
		if emb, err := voiceprint(r.Context(), audio, filename); err == nil {
			out["speaker"] = whoSpoke(key, prefix, emb)
		}
		forgetOldVoices()
	}
	s.writeJSON(w, http.StatusOK, out)
}
