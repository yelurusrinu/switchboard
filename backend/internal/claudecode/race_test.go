package claudecode

import (
	"sync"
	"testing"
	"time"
)

// List reads each session's own lock while holding the manager's. Two different
// mutexes, always taken in the same order, so this is safe; asserted under -race
// rather than reasoned about, because a lock-order bug here would wedge the
// sidebar for every session at once.
func TestListIsSafeUnderConcurrentModelChanges(t *testing.T) {
	m := NewManager(quietLogger())
	for _, id := range []string{"a", "b", "c"} {
		m.Adopt(id, t.TempDir(), time.Now(), false)
	}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); _ = m.List() }()
		go func() {
			defer wg.Done()
			if s, ok := m.Get("a"); ok {
				_ = s.SetModel("opus")
			}
		}()
	}
	wg.Wait()
}
