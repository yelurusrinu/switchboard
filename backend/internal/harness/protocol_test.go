package harness

import (
	"encoding/json"
	"testing"
)

// The "output" field is a string in tool_done and a number in token_usage. A
// single typed struct field cannot represent both, and getting this wrong is
// silent: one of the two decodes as a zero value.
func TestOutputFieldIsPolymorphic(t *testing.T) {
	toolDone := []byte(`{"v":1,"ev":"tool_done","session_id":"s","call_id":"c","name":"bash","output":"hello world"}`)
	usage := []byte(`{"v":1,"ev":"token_usage","session_id":"s","input":10,"output":42,"cache_read_input":7}`)

	var tool Frame
	if err := json.Unmarshal(toolDone, &tool); err != nil {
		t.Fatalf("decode tool_done: %v", err)
	}
	if got := tool.Output(); got != "hello world" {
		t.Errorf("tool_done Output() = %q, want %q", got, "hello world")
	}
	if got := tool.OutputTokens(); got != 0 {
		t.Errorf("tool_done OutputTokens() = %d, want 0", got)
	}

	var tokens Frame
	if err := json.Unmarshal(usage, &tokens); err != nil {
		t.Fatalf("decode token_usage: %v", err)
	}
	if got := tokens.OutputTokens(); got != 42 {
		t.Errorf("token_usage OutputTokens() = %d, want 42", got)
	}
	if got := tokens.Output(); got != "" {
		t.Errorf("token_usage Output() = %q, want empty", got)
	}
	if tokens.Input != 10 || tokens.CacheReadInput != 7 {
		t.Errorf("token_usage input=%d cache=%d, want 10 and 7", tokens.Input, tokens.CacheReadInput)
	}
}

// connection_phase is emitted by the live bridge but absent from the published
// SDK's known-event list, so it must decode and must be treated as known here.
func TestConnectionPhaseDecodes(t *testing.T) {
	raw := []byte(`{"v":1,"ev":"connection_phase","session_id":"s","phase":"retrying (2/3)"}`)
	var frame Frame
	if err := json.Unmarshal(raw, &frame); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if frame.Phase != "retrying (2/3)" {
		t.Errorf("Phase = %q", frame.Phase)
	}
	if !IsKnownEvent(EvConnectionPhase) {
		t.Error("connection_phase should be a known event: the live bridge emits it")
	}
}

// An event kind this client has never seen must not be mistaken for a known one,
// because the harness may add events at any time within protocol v1.
func TestUnknownEventIsNotKnown(t *testing.T) {
	if IsKnownEvent("some_future_event") {
		t.Error("unknown event reported as known")
	}
	raw := []byte(`{"v":1,"ev":"some_future_event","session_id":"s","weird":{"nested":true}}`)
	var frame Frame
	if err := json.Unmarshal(raw, &frame); err != nil {
		t.Fatalf("an unknown event must still decode its envelope: %v", err)
	}
	if frame.Ev != "some_future_event" || frame.SessionID != "s" {
		t.Errorf("envelope not decoded: %+v", frame)
	}
}

// A reply frame is distinguished from a stream event solely by reply_to.
func TestReplyToDistinguishesRepliesFromEvents(t *testing.T) {
	var reply Frame
	if err := json.Unmarshal([]byte(`{"v":1,"ev":"ok","reply_to":7}`), &reply); err != nil {
		t.Fatal(err)
	}
	if reply.ReplyTo == nil || *reply.ReplyTo != 7 {
		t.Errorf("ReplyTo = %v, want 7", reply.ReplyTo)
	}

	var event Frame
	if err := json.Unmarshal([]byte(`{"v":1,"ev":"text_delta","session_id":"s","text":"hi"}`), &event); err != nil {
		t.Fatal(err)
	}
	if event.ReplyTo != nil {
		t.Errorf("a stream event must have no reply_to, got %v", event.ReplyTo)
	}
}

func TestSessionInfoDecodesArchiveFields(t *testing.T) {
	raw := []byte(`{"session_id":"s","working_dir":"/tmp","status":"idle","transcript_bytes":123,"archived":true,"archived_at_ms":1700000000000}`)
	var info SessionInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatal(err)
	}
	if !info.Archived || info.ArchivedAtMS == 0 || info.TranscriptBytes != 123 {
		t.Errorf("archive fields not decoded: %+v", info)
	}
}
