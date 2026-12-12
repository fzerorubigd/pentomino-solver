package solutions

import (
	"context"
	"sync"
)

// slots limits how many solves run at once. A solve someone is waiting on is
// urgent, and a free slot goes to the urgent solve that has waited longest.
// Solves started ahead of time take turns after them, and never fill the last
// slot, so an urgent solve waits only for other urgent ones.
type slots struct {
	mu      sync.Mutex
	free    int
	ahead   int
	aheadOf int
	waiting []*waiter
}

type waiter struct {
	urgent bool
	// ahead is set while the waiter holds a slot as a solve started ahead
	// of time.
	ahead bool
	ready chan struct{}
}

func newSlots(n int) *slots {
	aheadOf := n - 1
	if aheadOf < 1 {
		aheadOf = 1
	}
	return &slots{free: n, aheadOf: aheadOf}
}

// enqueue puts w in line for a slot. Waiters in the same class get slots in
// the order they were enqueued.
func (s *slots) enqueue(w *waiter) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waiting = append(s.waiting, w)
	s.dispatchLocked()
}

// wait waits until w, enqueued before, holds a slot. Promote w to make it
// urgent.
func (s *slots) wait(ctx context.Context, w *waiter) error {
	select {
	case <-w.ready:
		return nil
	case <-ctx.Done():
		s.mu.Lock()
		defer s.mu.Unlock()
		for i, o := range s.waiting {
			if o == w {
				s.waiting = append(s.waiting[:i], s.waiting[i+1:]...)
				return ctx.Err()
			}
		}
		// The slot was handed over as ctx ended; give it back.
		s.releaseLocked(w)
		return ctx.Err()
	}
}

// promote makes w urgent. A w that already holds a slot keeps it.
func (s *slots) promote(w *waiter) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.urgent = true
	s.dispatchLocked()
}

// release gives back the slot w holds.
func (s *slots) release(w *waiter) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.releaseLocked(w)
}

func (s *slots) releaseLocked(w *waiter) {
	s.free++
	if w.ahead {
		w.ahead = false
		s.ahead--
	}
	s.dispatchLocked()
}

// dispatchLocked hands free slots to waiters: urgent ones first, then the
// others while they hold fewer than aheadOf slots.
func (s *slots) dispatchLocked() {
	for s.free > 0 && len(s.waiting) > 0 {
		next := -1
		for i, w := range s.waiting {
			if w.urgent {
				next = i
				break
			}
		}
		if next < 0 {
			if s.ahead >= s.aheadOf {
				return
			}
			next = 0
			s.waiting[0].ahead = true
			s.ahead++
		}
		w := s.waiting[next]
		s.waiting = append(s.waiting[:next], s.waiting[next+1:]...)
		s.free--
		close(w.ready)
	}
}
