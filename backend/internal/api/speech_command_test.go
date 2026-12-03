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
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// A spoken command to the assistant (mode=command): Whisper is asked in
// English with a hint naming the app's commands and the user's people, and
// what comes back is read against the app. The reported case end to end:
// Whisper says "send a flag message to 310", the app answers "send a Slack
// message to Srijan", and says what was heard.
func TestTranscribeCommandHintsAndFixes(t *testing.T) {
	var gotPrompt, gotLang string
	whisper := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		gotPrompt, gotLang = r.FormValue("prompt"), r.FormValue("language")
		_, _ = w.Write([]byte(`{"text":" send a flag message to 310"}`))
	}))
	defer whisper.Close()
	t.Setenv("JCODE_MANAGER_SPEECH_URL", whisper.URL)

	srv, handler := newTestServer(t)
	_, token, _ := srv.Store.UpsertSSOUser(context.Background(), "google_v", "v@x.in", "V", store.RoleAdmin)
	// Srijan writes to the user; nobody else sounds like "three ten".
	voiceContacts.Lock()
	voiceContacts.names, voiceContacts.at = nil, time.Time{}
	voiceContacts.Unlock()
	t.Cleanup(func() { voiceContacts.Lock(); voiceContacts.names, voiceContacts.at = nil, time.Time{}; voiceContacts.Unlock() })
	_, _, _ = srv.Store.UpsertInboxItems(context.Background(), "slack", []store.InboxItem{
		{ID: "slack-dm-1", Source: "slack", Title: "hi", Sender: "Srijan Mukherjee", SourceTime: time.Now()},
		{ID: "slack-dm-2", Source: "slack", Title: "hey", Sender: "Dhoorjati Varma", SourceTime: time.Now()},
	}, true)

	send := func(mode string) map[string]string {
		var body bytes.Buffer
		f := multipart.NewWriter(&body)
		p, _ := f.CreateFormFile("audio", "speech.webm")
		_, _ = p.Write(bytes.Repeat([]byte{7}, 2048))
		if mode != "" {
			_ = f.WriteField("mode", mode)
		}
		f.Close()
		req := httptest.NewRequest("POST", "/api/v1/speech/transcribe", &body)
		req.Header.Set("Content-Type", f.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("%d %s", res.Code, res.Body.String())
		}
		var out map[string]string
		_ = json.Unmarshal(res.Body.Bytes(), &out)
		return out
	}

	out := send("command")
	if out["text"] != "send a Slack message to Srijan" || out["heard"] != "send a flag message to 310" {
		t.Fatalf("command: %v", out)
	}
	if gotLang != "en" || !strings.Contains(gotPrompt, "Send a Slack message to") || !strings.Contains(gotPrompt, "Srijan") || !strings.Contains(gotPrompt, "Dhoorjati") {
		t.Fatalf("hint: lang=%q prompt=%q", gotLang, gotPrompt)
	}

	// Dictation and voice notes (no mode) now get the people and app words as
	// a hint, and names fixed when written as a name; never the command
	// readings ("flag message" stays as said, a lowercase "310" is not a name).
	out = send("")
	if out["text"] != "send a flag message to 310" || !strings.HasPrefix(gotPrompt, "People: ") || !strings.Contains(gotPrompt, "Srijan") || strings.Contains(gotPrompt, "Send a Slack message to") {
		t.Fatalf("dictation: %v prompt=%q", out, gotPrompt)
	}
	// mode=plain: Whisper as it is, no hint, no fixing.
	out = send("plain")
	if out["text"] != "send a flag message to 310" || gotPrompt != "" {
		t.Fatalf("plain: %v prompt=%q", out, gotPrompt)
	}
}

// A spoken question tells the model it was heard, so it reads misheard
// words against its actions and the people it has; a typed one does not.
func TestAssistantPromptSaysWhenSpoken(t *testing.T) {
	spoken := buildAssistantPrompt(assistantRequest{Question: "send a flag message to 310", Spoken: true})
	if !strings.Contains(spoken, "Said aloud") || !strings.Contains(spoken, "Slack message") {
		t.Fatalf("no note: %s", spoken[len(spoken)-400:])
	}
	if typed := buildAssistantPrompt(assistantRequest{Question: "send a flag message"}); strings.Contains(typed, "Said aloud") {
		t.Fatal("typed question marked as spoken")
	}
}
