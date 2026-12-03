package terminal

import (
	"testing"
	"time"
)

func TestIdleCountsOnlyUnwatchedQuiet(t *testing.T) {
	s := &Session{CreatedAt: time.Now().Add(-13 * time.Hour), viewers: map[chan []byte]struct{}{}}
	if s.Idle(time.Now()) < 12*time.Hour {
		t.Fatal("quiet unwatched shell not idle")
	}
	s.viewers[make(chan []byte)] = struct{}{}
	if s.Idle(time.Now()) != 0 {
		t.Fatal("watched shell counted idle")
	}
	delete(s.viewers, nil)
	s.viewers = map[chan []byte]struct{}{}
	s.lastWrite = time.Now().Add(-time.Minute)
	if s.Idle(time.Now()) > 2*time.Minute {
		t.Fatal("recent output not counted")
	}
}
