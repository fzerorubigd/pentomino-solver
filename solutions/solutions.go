// Package solutions keeps every solution for a calendar day and hands them out
// in turn. Solutions are kept on disk for good; a day is solved once.
//
// Each day has one index shared by every caller. Next returns the solution at
// the index and moves it on. A day still being solved hands out solutions as
// the solver finds them, so the first caller does not wait for the whole set.
// The index goes back to the first solution only after the solve is complete
// and every solution has been handed out once.
//
// Only so many solves run at once. A solve someone is waiting on takes the
// next free slot ahead of any solve started in advance by Warm, and solves
// started in advance leave one slot free for it.
package solutions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/fzerorubigd/pentomino-solver/day"
)

// Solver finds the solutions for d and passes each one to found, as the cells
// of the solved board. It may pass the same board more than once.
type Solver func(ctx context.Context, d day.Day, found func(cells string)) error

// ErrNoSolution means a complete solve found nothing for the day.
var ErrNoSolution = errors.New("the day has no solution")

// Pick is one solution handed out by Next.
type Pick struct {
	Day   day.Day
	Cells string
	// N is the solution's place in the day's list, from 1.
	N int
	// Known is how many solutions the day has so far.
	Known int
	// Complete reports whether Known is the whole set.
	Complete bool
}

// Service hands out solutions. Its methods are safe to call concurrently.
type Service struct {
	store *store
	solve Solver
	slots *slots
	log   *slog.Logger
	// ctx bounds every solve; it ends with Close.
	ctx    context.Context
	cancel context.CancelFunc
	solves sync.WaitGroup

	mu   sync.Mutex
	days map[string]*dayState
}

type dayState struct {
	day day.Day

	mu        sync.Mutex
	solutions []string
	seen      map[string]bool
	complete  bool
	solving   bool
	waiter    *waiter
	failed    error
	next      int
	saved     int
	lastSave  time.Time
	changed   chan struct{}
	loadError error
}

// New returns a Service that keeps its files in dir and runs at most
// maxSolves solves at once. A solve beyond that waits for a free slot.
func New(dir string, solve Solver, maxSolves int, log *slog.Logger) (*Service, error) {
	if maxSolves < 1 {
		return nil, fmt.Errorf("at least one solve must be allowed, got %d", maxSolves)
	}
	st, err := newStore(dir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		store:  st,
		solve:  solve,
		slots:  newSlots(maxSolves),
		log:    log,
		ctx:    ctx,
		cancel: cancel,
		days:   map[string]*dayState{},
	}, nil
}

// Close stops solves that wait for a slot, waits for running ones to return,
// and closes the index.
func (s *Service) Close() error {
	s.cancel()
	s.solves.Wait()
	return s.store.close()
}

// Next returns the day's next solution and moves the day's index on. For a
// day not yet solved it starts the solve and returns once the solver has found
// the solution at the index.
func (s *Service) Next(ctx context.Context, d day.Day) (Pick, error) {
	st := s.state(d)
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.loadError != nil {
		return Pick{}, st.loadError
	}

	for st.next >= len(st.solutions) {
		if st.complete {
			if len(st.solutions) == 0 {
				return Pick{}, ErrNoSolution
			}
			st.next = 0
			break
		}
		if st.failed != nil && !st.solving {
			err := st.failed
			st.failed = nil
			return Pick{}, fmt.Errorf("solving %s: %w", d.Key(), err)
		}
		s.startSolve(st, true)
		changed := st.changed
		st.mu.Unlock()
		select {
		case <-changed:
			st.mu.Lock()
		case <-ctx.Done():
			st.mu.Lock()
			return Pick{}, ctx.Err()
		}
	}

	i := st.next
	if i >= st.saved {
		if err := s.saveSolutions(st); err != nil {
			return Pick{}, err
		}
	}
	if err := s.store.saveIndex(d, i+1); err != nil {
		return Pick{}, err
	}
	st.next = i + 1
	return Pick{
		Day:      d,
		Cells:    st.solutions[i],
		N:        i + 1,
		Known:    len(st.solutions),
		Complete: st.complete,
	}, nil
}

// Warm starts solving each day that is not solved yet and returns at once.
func (s *Service) Warm(days ...day.Day) {
	for _, d := range days {
		st := s.state(d)
		st.mu.Lock()
		if st.loadError == nil {
			s.startSolve(st, false)
		}
		st.mu.Unlock()
	}
}

// Upcoming lists the n days after now's date, on both calendars, leaving out
// any day board b has no year cell for.
func Upcoming(b day.Board, now time.Time, n int) []day.Day {
	var days []day.Day
	for i := 1; i <= n; i++ {
		t := now.AddDate(0, 0, i)
		for _, c := range []day.Calendar{day.Gregorian, day.Jalali} {
			if d := day.Of(c, t); b.Has(d) {
				days = append(days, d)
			}
		}
	}
	return days
}

func (s *Service) state(d day.Day) *dayState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.days[d.Key()]; ok {
		return st
	}
	st := &dayState{day: d, seen: map[string]bool{}, changed: make(chan struct{})}
	saved, next, err := s.store.load(d)
	if err != nil {
		st.loadError = err
	} else {
		st.solutions = saved.Solutions
		st.complete = saved.Complete
		st.saved = len(saved.Solutions)
		st.next = next
		for _, c := range st.solutions {
			st.seen[c] = true
		}
	}
	s.days[d.Key()] = st
	return st
}

// startSolve runs the day's solve unless it is complete or running. A solve
// someone waits on is urgent: it takes the next free slot before any solve
// started ahead of time. It must be called with st.mu held.
func (s *Service) startSolve(st *dayState, urgent bool) {
	if st.complete {
		return
	}
	if st.solving {
		if urgent {
			s.slots.promote(st.waiter)
		}
		return
	}
	st.solving = true
	st.waiter = &waiter{urgent: urgent, ready: make(chan struct{})}
	// Enqueued here, not in run, so solves queue in the order they start.
	s.slots.enqueue(st.waiter)
	s.solves.Add(1)
	go s.run(st, st.waiter)
}

func (s *Service) run(st *dayState, w *waiter) {
	defer s.solves.Done()
	err := s.slots.wait(s.ctx, w)
	if err == nil {
		start := time.Now()
		err = s.solve(s.ctx, st.day, func(cells string) { s.found(st, cells) })
		s.slots.release(w)
		s.log.Info("solve ended", "day", st.day.Key(), "took", time.Since(start).Round(time.Millisecond), "err", err)
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	st.solving = false
	st.waiter = nil
	if err == nil {
		st.complete = true
		st.seen = nil
	} else {
		st.failed = err
	}
	if serr := s.saveSolutions(st); serr != nil {
		s.log.Error("could not save solutions", "day", st.day.Key(), "err", serr)
	}
	st.notify()
}

// saveEvery bounds how often a running solve writes its growing list. Next
// also saves before it hands out a solution that is not on disk yet.
const saveEvery = 2 * time.Second

func (s *Service) found(st *dayState, cells string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.seen[cells] {
		return
	}
	st.seen[cells] = true
	st.solutions = append(st.solutions, cells)
	if time.Since(st.lastSave) >= saveEvery {
		if err := s.saveSolutions(st); err != nil {
			s.log.Error("could not save solutions", "day", st.day.Key(), "err", err)
		}
	}
	st.notify()
}

func (s *Service) saveSolutions(st *dayState) error {
	if err := s.store.saveSolutions(st.day, st.solutions, st.complete); err != nil {
		return err
	}
	st.saved = len(st.solutions)
	st.lastSave = time.Now()
	return nil
}

// notify wakes every caller waiting on the day. It must be called with st.mu
// held.
func (st *dayState) notify() {
	close(st.changed)
	st.changed = make(chan struct{})
}
