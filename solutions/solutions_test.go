package solutions

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fzerorubigd/pentomino-solver/day"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

var (
	dec9  = day.Day{Calendar: day.Gregorian, Year: 2026, Month: 12, Day: 9}
	jdec9 = day.Day{Calendar: day.Jalali, Year: 1405, Month: 9, Day: 18}
)

// listSolver finds the given boards for every day, in order.
func listSolver(boards ...string) Solver {
	return func(_ context.Context, _ day.Day, found func(string)) error {
		for _, b := range boards {
			found(b)
		}
		return nil
	}
}

func newService(t *testing.T, dir string, solve Solver, max int) *Service {
	t.Helper()
	s, err := New(dir, solve, max, quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// next is safe to call from any goroutine: on an error it marks the test
// failed and returns an empty pick.
func next(t *testing.T, s *Service, d day.Day) Pick {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p, err := s.Next(ctx, d)
	if err != nil {
		t.Errorf("Next(%s): %v", d.Key(), err)
	}
	return p
}

func TestEverySolutionComesOnceBeforeTheFirstComesAgain(t *testing.T) {
	s := newService(t, t.TempDir(), listSolver("a", "b", "a", "c"), 3)
	var got []string
	for range 7 {
		got = append(got, next(t, s, dec9).Cells)
	}
	if want := "a b c a b c a"; strings.Join(got, " ") != want {
		t.Errorf("handed out %v, want %s", got, want)
	}
}

func TestThePickSaysWhereItIsInTheList(t *testing.T) {
	s := newService(t, t.TempDir(), listSolver("a", "b"), 3)
	next(t, s, dec9)
	p := next(t, s, dec9)
	if p.N != 2 || p.Known != 2 || p.Day != dec9 {
		t.Errorf("pick = %+v", p)
	}
	// Going back to the first needs the whole list, so the list is complete.
	p = next(t, s, dec9)
	if p.N != 1 || p.Known != 2 || !p.Complete {
		t.Errorf("pick after the wrap = %+v", p)
	}
}

func TestEachDayHasItsOwnIndex(t *testing.T) {
	s := newService(t, t.TempDir(), listSolver("a", "b", "c"), 3)
	next(t, s, dec9)
	next(t, s, dec9)
	if p := next(t, s, jdec9); p.N != 1 {
		t.Errorf("the Jalali day started at %d", p.N)
	}
	if p := next(t, s, dec9); p.N != 3 {
		t.Errorf("the Gregorian day went on at %d", p.N)
	}
}

// gate is a solver the test drives by hand: each send on boards is one
// solution found, and closing boards ends the solve.
type gate struct {
	boards  chan string
	started chan day.Day
	calls   atomic.Int32
}

func newGate() *gate {
	return &gate{boards: make(chan string), started: make(chan day.Day, 10)}
}

func (g *gate) solve(ctx context.Context, d day.Day, found func(string)) error {
	g.calls.Add(1)
	g.started <- d
	for {
		select {
		case b, ok := <-g.boards:
			if !ok {
				return nil
			}
			found(b)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func TestTheFirstSolutionComesBeforeTheSolveEnds(t *testing.T) {
	g := newGate()
	s := newService(t, t.TempDir(), g.solve, 3)
	go func() { g.boards <- "a" }()

	p := next(t, s, dec9)
	if p.Cells != "a" || p.N != 1 || p.Complete {
		t.Errorf("pick = %+v", p)
	}
	close(g.boards)
}

func TestAnAskBeyondWhatIsFoundWaitsForTheNextSolutionInsteadOfStartingOver(t *testing.T) {
	g := newGate()
	s := newService(t, t.TempDir(), g.solve, 3)
	go func() { g.boards <- "a" }()
	next(t, s, dec9)

	got := make(chan Pick)
	go func() { got <- next(t, s, dec9) }()
	select {
	case p := <-got:
		t.Fatalf("handed out %+v while the solve had found nothing more", p)
	case <-time.After(100 * time.Millisecond):
	}

	g.boards <- "b"
	if p := <-got; p.Cells != "b" || p.N != 2 {
		t.Errorf("pick = %+v", p)
	}
	close(g.boards)
	if p := next(t, s, dec9); p.Cells != "a" || !p.Complete {
		t.Errorf("after the solve ended: %+v", p)
	}
}

func TestCallersAskingAtOnceEachGetADifferentSolution(t *testing.T) {
	g := newGate()
	s := newService(t, t.TempDir(), g.solve, 3)
	const n = 20

	var mu sync.Mutex
	var got []string
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			p := next(t, s, dec9)
			mu.Lock()
			got = append(got, p.Cells)
			mu.Unlock()
		})
	}
	for i := range n {
		g.boards <- fmt.Sprintf("%02d", i)
	}
	wg.Wait()
	close(g.boards)

	sort.Strings(got)
	for i, c := range got {
		if c != fmt.Sprintf("%02d", i) {
			t.Fatalf("handed out %v: each solution should come once", got)
		}
	}
}

func TestADayIsSolvedOnceForEveryCaller(t *testing.T) {
	g := newGate()
	s := newService(t, t.TempDir(), g.solve, 3)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() { next(t, s, dec9) })
	}
	s.Warm(dec9)
	for i := range 5 {
		g.boards <- fmt.Sprint(i)
	}
	wg.Wait()
	close(g.boards)
	if c := g.calls.Load(); c != 1 {
		t.Errorf("the day was solved %d times", c)
	}
}

func TestNoMoreThanTheAllowedSolvesRunAtOnce(t *testing.T) {
	started := make(chan day.Day, 10)
	release := make(chan struct{})
	solve := func(_ context.Context, d day.Day, found func(string)) error {
		started <- d
		<-release
		found("a")
		return nil
	}
	s := newService(t, t.TempDir(), solve, 3)
	days := []day.Day{
		{Calendar: day.Gregorian, Year: 2026, Month: 12, Day: 1},
		{Calendar: day.Gregorian, Year: 2026, Month: 12, Day: 2},
		{Calendar: day.Gregorian, Year: 2026, Month: 12, Day: 3},
		{Calendar: day.Gregorian, Year: 2026, Month: 12, Day: 4},
	}
	var asked sync.WaitGroup
	defer asked.Wait()
	for _, d := range days[:3] {
		asked.Go(func() { next(t, s, d) })
	}
	for range 3 {
		<-started
	}

	got := make(chan error, 1)
	go func() {
		_, err := s.Next(context.Background(), days[3])
		got <- err
	}()
	select {
	case d := <-started:
		t.Fatalf("a fourth solve started for %s", d.Key())
	case <-time.After(100 * time.Millisecond):
	}

	// Once the three solves end, the fourth starts and its caller gets a
	// solution.
	close(release)
	select {
	case d := <-started:
		if d != days[3] {
			t.Errorf("started %s", d.Key())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the fourth solve never started")
	}
	if err := <-got; err != nil {
		t.Error(err)
	}
}

func TestASavedDayIsNotSolvedAgainAndKeepsItsPlace(t *testing.T) {
	dir := t.TempDir()
	s := newService(t, dir, listSolver("a", "b", "c"), 3)
	next(t, s, dec9)
	next(t, s, dec9)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	never := func(context.Context, day.Day, func(string)) error {
		t.Error("a saved day was solved again")
		return nil
	}
	s = newService(t, dir, never, 3)
	if p := next(t, s, dec9); p.Cells != "c" || p.N != 3 || !p.Complete {
		t.Errorf("after a restart: %+v", p)
	}
	s.Warm(dec9)
	if p := next(t, s, dec9); p.Cells != "a" {
		t.Errorf("after a full cycle: %+v", p)
	}
}

func TestAStopPartWayThroughASolveKeepsWhatWasHandedOut(t *testing.T) {
	dir := t.TempDir()
	g := newGate()
	s := newService(t, dir, g.solve, 3)
	go func() {
		g.boards <- "a"
		g.boards <- "b"
	}()
	next(t, s, dec9)
	next(t, s, dec9)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// The next solve finds the same boards in another order, and more.
	s = newService(t, dir, listSolver("c", "b", "a", "d"), 3)
	var got []string
	for range 4 {
		got = append(got, next(t, s, dec9).Cells)
	}
	if want := "c d a b"; strings.Join(got, " ") != want {
		t.Errorf("handed out %v, want %s", got, want)
	}
}

func TestFilesAreKeptPerCalendarAndDay(t *testing.T) {
	dir := t.TempDir()
	s := newService(t, dir, listSolver("a"), 3)
	next(t, s, dec9)
	next(t, s, jdec9)
	for _, f := range []string{"gregorian/2026-12-09.json", "jalali/1405-09-18.json", "index.db"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Error(err)
		}
	}
}

func TestAFailedSolveIsReportedAndTriedAgain(t *testing.T) {
	var calls atomic.Int32
	solve := func(_ context.Context, _ day.Day, found func(string)) error {
		if calls.Add(1) == 1 {
			return errors.New("out of memory")
		}
		found("a")
		return nil
	}
	s := newService(t, t.TempDir(), solve, 3)
	if _, err := s.Next(context.Background(), dec9); err == nil || !strings.Contains(err.Error(), "out of memory") {
		t.Fatalf("Next error = %v", err)
	}
	if p := next(t, s, dec9); p.Cells != "a" {
		t.Errorf("after a retry: %+v", p)
	}
}

func TestADayWithNoSolutionSaysSo(t *testing.T) {
	s := newService(t, t.TempDir(), listSolver(), 3)
	if _, err := s.Next(context.Background(), dec9); !errors.Is(err, ErrNoSolution) {
		t.Errorf("Next error = %v", err)
	}
}

func TestACallerThatGivesUpGetsItsContextError(t *testing.T) {
	g := newGate()
	s := newService(t, t.TempDir(), g.solve, 3)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := s.Next(ctx, dec9); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Next error = %v", err)
	}
	close(g.boards)
}

func TestUpcomingListsTheNextDaysOnBothBoards(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	now := time.Date(2026, 12, 12, 23, 59, 0, 0, berlin)
	var got []string
	for _, d := range Upcoming(day.Standard, now, 3) {
		got = append(got, d.Key())
	}
	want := "gregorian-2026-12-13 jalali-1405-09-22 gregorian-2026-12-14 jalali-1405-09-23 gregorian-2026-12-15 jalali-1405-09-24"
	if strings.Join(got, " ") != want {
		t.Errorf("Upcoming = %v", got)
	}
}

func TestUpcomingLeavesOutDaysOffTheBoard(t *testing.T) {
	now := time.Date(2034, 12, 30, 12, 0, 0, 0, time.UTC)
	for _, d := range Upcoming(day.Standard, now, 3) {
		if !day.Standard.Has(d) {
			t.Errorf("listed %s", d.Key())
		}
	}
	if n := len(Upcoming(day.Standard, now, 3)); n != 4 {
		t.Errorf("listed %d days, want 2034-12-31 and three Jalali days", n)
	}
}

// orderSolver records the order solves start in and holds each one until the
// test releases it.
type orderSolver struct {
	started chan day.Day
	release chan struct{}
}

func (o *orderSolver) solve(_ context.Context, d day.Day, found func(string)) error {
	o.started <- d
	<-o.release
	found("a")
	return nil
}

func gday(n int) day.Day {
	return day.Day{Calendar: day.Gregorian, Year: 2026, Month: 12, Day: n}
}

func TestASolveSomeoneWaitsOnGoesAheadOfSolvesStartedAheadOfTime(t *testing.T) {
	o := &orderSolver{started: make(chan day.Day, 10), release: make(chan struct{}, 10)}
	s := newService(t, t.TempDir(), o.solve, 1)
	s.Warm(gday(1))
	<-o.started
	s.Warm(gday(2), gday(3))

	var asked sync.WaitGroup
	defer asked.Wait()
	asked.Go(func() { next(t, s, gday(4)) })
	time.Sleep(50 * time.Millisecond)

	var order []int
	for range 3 {
		o.release <- struct{}{}
		order = append(order, (<-o.started).Day)
	}
	o.release <- struct{}{}
	if fmt.Sprint(order) != "[4 2 3]" {
		t.Errorf("solves started in order %v, want the asked-for day 4 first", order)
	}
}

func TestAskingForADayQueuedAheadOfTimeMovesItUp(t *testing.T) {
	o := &orderSolver{started: make(chan day.Day, 10), release: make(chan struct{}, 10)}
	s := newService(t, t.TempDir(), o.solve, 1)
	s.Warm(gday(1))
	<-o.started
	s.Warm(gday(2), gday(3))

	var asked sync.WaitGroup
	defer asked.Wait()
	asked.Go(func() { next(t, s, gday(3)) })
	time.Sleep(50 * time.Millisecond)

	o.release <- struct{}{}
	if d := <-o.started; d.Day != 3 {
		t.Errorf("day %d started first, want the asked-for day 3", d.Day)
	}
	o.release <- struct{}{}
	o.release <- struct{}{}
	<-o.started
}

func TestAWaitForASlotEndsWithItsContext(t *testing.T) {
	sl := newSlots(1)
	first := &waiter{urgent: true, ready: make(chan struct{})}
	sl.enqueue(first)
	if err := sl.wait(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	second := &waiter{urgent: true, ready: make(chan struct{})}
	sl.enqueue(second)
	if err := sl.wait(ctx, second); !errors.Is(err, context.Canceled) {
		t.Fatalf("acquire = %v", err)
	}
	// The cancelled waiter is gone: the slot comes back free.
	sl.release(first)
	ctx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	third := &waiter{urgent: true, ready: make(chan struct{})}
	sl.enqueue(third)
	if err := sl.wait(ctx, third); err != nil {
		t.Fatal(err)
	}
}

func TestSolvesStartedAheadOfTimeLeaveASlotForOneSomeoneWaitsOn(t *testing.T) {
	o := &orderSolver{started: make(chan day.Day, 10), release: make(chan struct{}, 10)}
	s := newService(t, t.TempDir(), o.solve, 3)
	s.Warm(gday(1), gday(2), gday(3), gday(4))
	<-o.started
	<-o.started
	select {
	case d := <-o.started:
		t.Fatalf("a third solve started ahead of time, for day %d", d.Day)
	case <-time.After(100 * time.Millisecond):
	}

	got := make(chan Pick, 1)
	go func() { got <- next(t, s, gday(9)) }()
	select {
	case d := <-o.started:
		if d.Day != 9 {
			t.Errorf("day %d took the free slot", d.Day)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the asked-for day did not start while two solves ran")
	}
	// Days 1, 2, 9, 3 and 4 each end on one release.
	for range 5 {
		o.release <- struct{}{}
	}
	if p := <-got; p.Cells != "a" {
		t.Errorf("pick %+v", p)
	}
	for range 2 {
		<-o.started
	}
}

func TestWithOneSlotSolvesStartedAheadOfTimeStillRun(t *testing.T) {
	o := &orderSolver{started: make(chan day.Day, 10), release: make(chan struct{}, 10)}
	s := newService(t, t.TempDir(), o.solve, 1)
	s.Warm(gday(1))
	select {
	case <-o.started:
	case <-time.After(5 * time.Second):
		t.Fatal("never started")
	}
	o.release <- struct{}{}
}

func TestASolutionIsOnDiskBeforeItIsHandedOut(t *testing.T) {
	dir := t.TempDir()
	g := newGate()
	s := newService(t, dir, g.solve, 3)
	go func() {
		for _, b := range []string{"a", "b", "c"} {
			g.boards <- b
		}
	}()
	for range 3 {
		next(t, s, dec9)
	}

	// The solve is still running, as if the process were killed now: what
	// was handed out must already be saved.
	saved, nextAt, err := s.store.load(dec9)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(saved.Solutions, " ") != "a b c" || nextAt != 3 {
		t.Errorf("saved %v, next %d", saved.Solutions, nextAt)
	}
	close(g.boards)
}
