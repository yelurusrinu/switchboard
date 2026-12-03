package events

import (
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func TestPublishAssignsMonotonicSequence(t *testing.T) {
	bus := NewBus()
	sub := bus.Subscribe(16)
	defer sub.Close()

	for i := 0; i < 5; i++ {
		bus.Emit(TypeTextDelta, "s1", map[string]any{"text": "x"})
	}

	var last uint64
	for i := 0; i < 5; i++ {
		select {
		case env := <-sub.Events():
			// Protocol v1 has no event ids, so these sequence numbers are the
			// only way the browser can detect an out-of-order or missing event.
			if env.Seq <= last {
				t.Fatalf("sequence went backwards: %d after %d", env.Seq, last)
			}
			last = env.Seq
			if env.Timestamp.IsZero() {
				t.Error("timestamp must be stamped")
			}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for an event")
		}
	}
}

func TestFanOutReachesEverySubscriber(t *testing.T) {
	bus := NewBus()
	first := bus.Subscribe(8)
	second := bus.Subscribe(8)
	defer first.Close()
	defer second.Close()

	bus.Emit(TypeTurnStarted, "s1", nil)

	for name, sub := range map[string]*Subscriber{"first": first, "second": second} {
		select {
		case env := <-sub.Events():
			if env.Type != TypeTurnStarted {
				t.Errorf("%s got %q", name, env.Type)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s never received the event", name)
		}
	}
}

// A subscriber that stops reading must degrade itself, never block the harness
// reader or other subscribers.
func TestSlowSubscriberIsDroppedNotBlocking(t *testing.T) {
	bus := NewBus()
	slow := bus.Subscribe(4)
	fast := bus.Subscribe(256)
	defer slow.Close()
	defer fast.Close()

	done := make(chan struct{})
	go func() {
		for i := 0; i < 100; i++ {
			bus.Emit(TypeTextDelta, "s1", map[string]any{"i": i})
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("publishing blocked on a slow subscriber")
	}

	if slow.Dropped() == 0 {
		t.Error("the slow subscriber should have recorded drops")
	}
	// The fast subscriber's queue is large enough to have taken everything.
	if got := len(fast.Events()); got == 0 {
		t.Error("the fast subscriber received nothing")
	}
}

func TestSessionFilterLimitsDelivery(t *testing.T) {
	bus := NewBus()
	sub := bus.Subscribe(32)
	defer sub.Close()

	sub.SubscribeSessions([]string{"wanted"})

	bus.Emit(TypeTextDelta, "unwanted", nil)
	bus.Emit(TypeTextDelta, "wanted", nil)
	// Server-level events have no session and must always arrive.
	bus.Emit(TypeServerDisconnected, "", nil)

	got := []string{}
	deadline := time.After(time.Second)
	for len(got) < 2 {
		select {
		case env := <-sub.Events():
			got = append(got, env.SessionID)
		case <-deadline:
			t.Fatalf("timed out; got %v", got)
		}
	}
	if got[0] != "wanted" || got[1] != "" {
		t.Errorf("delivery = %v, want [wanted, \"\"]", got)
	}
}

func TestSubscribeAllRestoresFullDelivery(t *testing.T) {
	bus := NewBus()
	sub := bus.Subscribe(16)
	defer sub.Close()

	sub.SubscribeSessions([]string{"only-this"})
	sub.SubscribeAll()

	bus.Emit(TypeTextDelta, "anything", nil)
	select {
	case env := <-sub.Events():
		if env.SessionID != "anything" {
			t.Errorf("session = %q", env.SessionID)
		}
	case <-time.After(time.Second):
		t.Fatal("SubscribeAll did not restore delivery")
	}
}

func TestCloseIsIdempotentAndRemovesSubscriber(t *testing.T) {
	bus := NewBus()
	sub := bus.Subscribe(4)

	if bus.SubscriberCount() != 1 {
		t.Fatalf("count = %d", bus.SubscriberCount())
	}
	sub.Close()
	if bus.SubscriberCount() != 0 {
		t.Errorf("count after close = %d", bus.SubscriberCount())
	}
	// A double close must not panic on a closed channel: a browser disconnect
	// and an explicit shutdown can race.
	sub.Close()

	// Publishing to a bus with no subscribers must be safe.
	bus.Emit(TypeTextDelta, "s1", nil)
}

func TestConcurrentPublishAndSubscribeIsRaceFree(t *testing.T) {
	bus := NewBus()
	var wg sync.WaitGroup

	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sub := bus.Subscribe(64)
			defer sub.Close()
			for j := 0; j < 50; j++ {
				bus.Emit(TypeTextDelta, "s1", map[string]any{"j": j})
				select {
				case <-sub.Events():
				default:
				}
			}
		}()
	}
	wg.Wait()
}

func TestEmitMarshalsPayload(t *testing.T) {
	bus := NewBus()
	sub := bus.Subscribe(4)
	defer sub.Close()

	bus.Emit(TypeUsageUpdated, "s1", map[string]any{"input": 10, "output": 4})

	env := <-sub.Events()
	var payload struct {
		Input  int `json:"input"`
		Output int `json:"output"`
	}
	if err := json.Unmarshal(env.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Input != 10 || payload.Output != 4 {
		t.Errorf("payload = %+v", payload)
	}
}
