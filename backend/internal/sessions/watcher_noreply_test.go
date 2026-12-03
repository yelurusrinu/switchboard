package sessions

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
)

// A turn that ends with no words and no steps, that nobody stopped, was not answered: the model returned
// nothing (a refusal, an empty reply). The session used to go "running" then idle as if ignored (27 Oct, a
// session whose every message got stop_reason=refusal). It now raises "no_reply" and says so in the turn summary.
func runTurn(t *testing.T, frames []map[string]any, then func(w *Watcher)) (attention []AttentionReason, summary map[string]any) {
	t.Helper()
	const sessionID = "s1"
	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "idle"}}}
		case "send_message":
			out := []map[string]any{{"ev": "message_accepted", "session_id": sessionID, "__event": true}}
			for _, f := range frames {
				f["session_id"], f["__event"] = sessionID, true
				out = append(out, f)
			}
			return append(out, map[string]any{"ev": "turn_done", "session_id": sessionID, "__event": true})
		}
		return nil
	})
	bus := events.NewBus()
	sub := bus.Subscribe(256)
	defer sub.Close()
	w := NewWatcher(sessionID, socket, bus, quietLogger())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := w.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	if then != nil {
		then(w)
	}
	if err := w.Send("hello"); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case env := <-sub.Events():
			if env.Type == events.TypeTurnCompleted {
				var p map[string]any
				_ = json.Unmarshal(env.Payload, &p)
				return w.Snapshot().Attention, p
			}
		case <-deadline:
			t.Fatal("the turn never completed")
		}
	}
}

func has(a []AttentionReason, r AttentionReason) bool {
	for _, x := range a {
		if x == r {
			return true
		}
	}
	return false
}

func TestATurnWithNoWordsAndNoStepsRaisesNoReply(t *testing.T) {
	attn, sum := runTurn(t, nil, nil)
	if !has(attn, AttentionNoReply) {
		t.Fatalf("an empty turn did not raise no_reply: %v", attn)
	}
	if sum["noReply"] != true {
		t.Fatalf("the turn summary does not say so: %v", sum)
	}
}

func TestATurnThatAnswersOrActsIsNotSilent(t *testing.T) {
	attn, sum := runTurn(t, []map[string]any{{"ev": "text_delta", "text": "Here is the answer."}}, nil)
	if has(attn, AttentionNoReply) || sum["noReply"] == true {
		t.Fatalf("an answered turn was called silent: %v %v", attn, sum)
	}
	attn, sum = runTurn(t, []map[string]any{
		{"ev": "tool_start", "call_id": "c1", "name": "bash"},
		{"ev": "tool_done", "call_id": "c1", "name": "bash", "output": "ok"},
	}, nil)
	if has(attn, AttentionNoReply) || sum["noReply"] == true {
		t.Fatalf("a turn that ran a tool was called silent: %v %v", attn, sum)
	}
}

// Stopped by the person: ending with nothing is what they asked for, not a model that said nothing. The mock
// bridge accepts the message and holds the turn open until it gets the real "cancel", then ends it.
func TestACancelledTurnIsNotCalledSilent(t *testing.T) {
	const sessionID = "s1"
	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "idle"}}}
		case "send_message":
			return []map[string]any{{"ev": "message_accepted", "session_id": sessionID, "__event": true}}
		case "cancel":
			return []map[string]any{
				{"ev": "ok"},
				{"ev": "turn_done", "session_id": sessionID, "__event": true},
			}
		}
		return nil
	})
	bus := events.NewBus()
	sub := bus.Subscribe(256)
	defer sub.Close()
	w := NewWatcher(sessionID, socket, bus, quietLogger())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := w.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	if err := w.Send("hello"); err != nil {
		t.Fatal(err)
	}
	// Wait until the turn is running, then stop it as the person would.
	deadline := time.After(5 * time.Second)
	for w.State() != StateRunning {
		select {
		case <-deadline:
			t.Fatal("the turn never started")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := w.Interrupt(ctx); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case env := <-sub.Events():
			if env.Type == events.TypeTurnCompleted {
				if has(w.Snapshot().Attention, AttentionNoReply) {
					t.Fatal("a turn the person stopped was called silent")
				}
				var p map[string]any
				_ = json.Unmarshal(env.Payload, &p)
				if p["noReply"] == true {
					t.Fatal("the summary of a stopped turn says no reply")
				}
				return
			}
		case <-deadline:
			t.Fatal("the stopped turn never ended")
		}
	}
}
