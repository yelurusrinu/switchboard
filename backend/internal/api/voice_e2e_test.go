package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/bhargava/equal-work-manager/backend/internal/voice"
)

// fakeLive plays one turn of the Gemini Live protocol: it hears text, asks for a stock change, then speaks.
func fakeLive(t *testing.T, setups chan<- map[string]any, sawAudio chan<- bool) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		send := func(v any) { b, _ := json.Marshal(v); _ = c.Write(ctx, websocket.MessageText, b) }
		read := func() map[string]any {
			_, b, err := c.Read(ctx)
			if err != nil {
				return nil
			}
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			return m
		}
		setup := read()
		setups <- setup
		send(map[string]any{"setupComplete": map[string]any{}})
		for {
			m := read()
			if m == nil {
				return
			}
			ri, _ := m["realtimeInput"].(map[string]any)
			if ri == nil {
				continue
			}
			if ri["audio"] != nil {
				select {
				case sawAudio <- true:
				default:
				}
				continue
			}
			text, _ := ri["text"].(string)
			if !strings.Contains(text, "bearing") {
				continue
			}
			send(map[string]any{"serverContent": map[string]any{"inputTranscription": map[string]any{"text": text, "languageCode": "hi-en"}}})
			send(map[string]any{"toolCall": map[string]any{"functionCalls": []map[string]any{{
				"id": "call-1", "name": "propose_action",
				"args": map[string]any{"kind": "update_inventory", "sku": "BRG-6205", "qty_change": -1},
			}}}})
			resp := read()
			tr, _ := resp["toolResponse"].(map[string]any)
			frs, _ := tr["functionResponses"].([]any)
			if len(frs) != 1 {
				t.Errorf("want one function response, got %v", resp)
				return
			}
			fr := frs[0].(map[string]any)
			body := fr["response"].(map[string]any)
			if fr["id"] != "call-1" || body["scheduling"] != "WHEN_IDLE" || body["action_id"] == nil {
				t.Errorf("bad function response: %v", fr)
			}
			pcm := base64.StdEncoding.EncodeToString(make([]byte, 480))
			send(map[string]any{"serverContent": map[string]any{"modelTurn": map[string]any{"parts": []map[string]any{{"inlineData": map[string]any{"mimeType": "audio/pcm;rate=24000", "data": pcm}}}}}})
			send(map[string]any{"serverContent": map[string]any{"outputTranscription": map[string]any{"text": "Ek bearing nikaalun? Confirm karo."}}})
			send(map[string]any{"usageMetadata": map[string]any{"promptTokenCount": 120, "responseTokenCount": 40}})
			send(map[string]any{"serverContent": map[string]any{"turnComplete": true}})
		}
	}))
}

func TestVoiceSocketRunsAFullTurnAgainstLiveProtocol(t *testing.T) {
	srv, handler := newTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	setups := make(chan map[string]any, 1)
	sawAudio := make(chan bool, 1)
	live := fakeLive(t, setups, sawAudio)
	defer live.Close()
	defer voice.SetEndpoint("ws" + strings.TrimPrefix(live.URL, "http"))()
	usePack(t, srv, "factory")
	if err := srv.Store.SetVoiceConfig(ctx, "gemini_api_key", "test-key"); err != nil {
		t.Fatal(err)
	}
	token := developerToken(t, srv, "tech")

	app := httptest.NewServer(handler)
	defer app.Close()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(app.URL, "http")+"/ws/voice?noisy=1&token="+token,
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{"http://127.0.0.1:7777"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()

	setup := (<-setups)["setup"].(map[string]any)
	gen, _ := setup["generationConfig"].(map[string]any)
	if gen == nil || gen["responseModalities"] == nil || setup["responseModalities"] != nil {
		t.Fatalf("responseModalities must sit in generationConfig: %v", setup)
	}
	vad := setup["realtimeInputConfig"].(map[string]any)["automaticActivityDetection"].(map[string]any)
	if vad["startOfSpeechSensitivity"] != "START_SENSITIVITY_LOW" {
		t.Fatalf("noisy mode should lower start sensitivity: %v", vad)
	}
	fns := setup["tools"].([]any)[0].(map[string]any)["functionDeclarations"].([]any)
	if fns[0].(map[string]any)["behavior"] != "NON_BLOCKING" {
		t.Fatalf("tools must be NON_BLOCKING for scheduling to apply: %v", fns[0])
	}

	events := map[string]map[string]any{}
	gotAudio := false
	next := func(until string) {
		for {
			typ, b, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("waiting for %s: %v (got %v)", until, err, events)
			}
			if typ == websocket.MessageBinary {
				gotAudio = true
				continue
			}
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			typ2, _ := m["type"].(string)
			if typ2 == "status" && m["state"] == "error" {
				t.Fatalf("bridge error: %v", m)
			}
			events[typ2] = m
			if typ2 == until || (until == "ready" && m["state"] == "ready") {
				return
			}
		}
	}
	next("ready")
	_ = conn.Write(ctx, websocket.MessageBinary, make([]byte, 1280))
	select {
	case <-sawAudio:
	case <-ctx.Done():
		t.Fatal("mic audio never reached Gemini")
	}
	_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"text","text":"store se ek bearing 6205 nikaal do"}`))
	next("turn")

	if !gotAudio {
		t.Error("model audio was not forwarded to the browser")
	}
	act := events["action"]["action"].(map[string]any)
	if act["status"] != "pending" {
		t.Fatalf("action should wait for confirmation: %v", act)
	}
	if events["first_audio"] == nil {
		t.Errorf("the browser should get a first-audio latency event: %v", events)
	}
	if stock, _ := srv.Store.FindStock(ctx, "BRG-6205"); stock[0].Qty != 4 {
		t.Fatalf("stock changed before confirm: %d", stock[0].Qty)
	}

	_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"confirm","id":"`+act["id"].(string)+`"}`))
	next("action")
	if events["action"]["action"].(map[string]any)["status"] != "done" {
		t.Fatalf("confirm did not run: %v", events["action"])
	}
	if stock, _ := srv.Store.FindStock(ctx, "BRG-6205"); stock[0].Qty != 3 {
		t.Fatalf("want 3 after confirm, got %d", stock[0].Qty)
	}

	md, _ := srv.shiftReport(ctx, time.Now().UTC().Format("2006-01-02"))
	for _, want := range []string{"store se ek bearing 6205 nikaal do", "Ek bearing nikaalun?", "BRG-6205", "**1** records changed"} {
		if !strings.Contains(md, want) {
			t.Errorf("report missing %q:\n%s", want, md)
		}
	}
	m, _ := srv.Store.VoiceMetricsSummary(ctx)
	if m.Turns != 1 || m.InTokens != 120 {
		t.Errorf("metrics not recorded: %+v", m)
	}
}
