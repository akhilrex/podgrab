package scheduler

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func runInBackground(t *testing.T, s *Scheduler) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.Run(ctx)
		close(done)
	}()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("Run did not return after its context was cancelled")
		}
	}
}

func TestEveryWaitsOneIntervalThenRepeats(t *testing.T) {
 	var mu sync.Mutex
 	var fired []time.Time
 	s := New()
 	s.Every("tick", 30*time.Millisecond, func() {
 		mu.Lock()
 		fired = append(fired, time.Now())
 		mu.Unlock()
 	})

 	start := time.Now()
 	stop := runInBackground(t, s)
 	time.Sleep(250 * time.Millisecond)
 	stop()

 	mu.Lock()
 	defer mu.Unlock()
 	if len(fired) < 3 {
 		t.Fatalf("job fired %d times in 250ms with a 30ms interval, want at least 3", len(fired))
 	}
 	if first := fired[0].Sub(start); first < 25*time.Millisecond {
 		t.Errorf("first run came after %v; it must wait one interval, not run immediately", first)
 	}
}

func TestJobNeverOverlapsItself(t *testing.T) {
 	var calls atomic.Int32
 	release := make(chan struct{})
 	s := New()
 	s.Every("slow", 10*time.Millisecond, func() {
 		calls.Add(1)
 		<-release
 	})

 	stop := runInBackground(t, s)
 	time.Sleep(120 * time.Millisecond)
 	if got := calls.Load(); got != 1 {
 		t.Fatalf("while the first run was blocked the job was called %d times, want exactly 1", got)
 	}

 	close(release) // later runs return immediately
 	time.Sleep(100 * time.Millisecond)
 	stop()
 	if got := calls.Load(); got < 2 {
 		t.Errorf("job was called %d times after the first run finished, want it to run again", got)
 	}
}

func TestSlowJobDoesNotDelayOtherJobs(t *testing.T) {
	var fast atomic.Int32
	block := make(chan struct{})
	defer close(block)

	s := New()
	s.Every("slow", 10*time.Millisecond, func() { <-block })
	s.Every("fast", 10*time.Millisecond, func() { fast.Add(1) })

	stop := runInBackground(t, s)
	time.Sleep(150 * time.Millisecond)
	stop()
	if got := fast.Load(); got < 3 {
		t.Errorf("fast job ran %d times while the slow job was blocked, want at least 3", got)
	}
}

func TestPanicIsRecoveredAndJobKeepsRunning(t *testing.T) {
	var calls atomic.Int32
	s := New()
	s.Every("woops", 10*time.Millisecond, func() {
		if calls.Add(1) == 1 {
			panic("woops!")
		}
	})

	stop := runInBackground(t, s)
	time.Sleep(150 * time.Millisecond)
	stop()
	if got := calls.Load(); got < 3 {
		t.Errorf("job ran %d times; a panic on the first run must not stop later runs", got)
	}
}

func TestRunReturnsImmediatelyWithoutJobs(t *testing.T) {
	stop := runInBackground(t, New())
	stop()
}

func TestInvalidArgumentsPanic(t *testing.T) {
	mustPanic := func(name string, f func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s did not panic", name)
			}
		}()
		f()
	}
	mustPanic("Every(0)", func() { New().Every("x", 0, func() {}) })
	mustPanic("Every(-1)", func() { New().Every("x", -time.Second, func() {}) })
	mustPanic("EveryNDaysAtMidnight(0)", func() { New().EveryNDaysAtMidnight("x", 0, func() {}) })
}

func TestEveryNDaysAtMidnightNext(t *testing.T) {
 	s := New()
 	s.EveryNDaysAtMidnight("backup", 2, func() {})
 	next := s.jobs[0].next

 	utc := time.UTC
 	cases := []struct {
 		name      string
 		now, want time.Time
 	}{
 		{"mid-afternoon", time.Date(2026, 12, 18, 15, 4, 5, 0, utc), time.Date(2026, 12, 20, 0, 0, 0, 0, utc)},
 		{"just after a midnight run", time.Date(2026, 12, 20, 0, 0, 0, 500_000_000, utc), time.Date(2026, 12, 22, 0, 0, 0, 0, utc)},
 		{"year rollover", time.Date(2026, 12, 31, 23, 59, 0, 0, utc), time.Date(2027, 1, 2, 0, 0, 0, 0, utc)},
 	}
 	for _, c := range cases {
 		if got := next(c.now); !got.Equal(c.want) {
 			t.Errorf("%s: next(%v) = %v, want %v", c.name, c.now, got, c.want)
 		}
 	}
}

func TestEveryNDaysAtMidnightUsesCalendarDaysAcrossDST(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("time zone database unavailable: %v", err)
	}

	s := New()
	s.EveryNDaysAtMidnight("backup", 2, func() {})

	// US daylight saving time began on 2026-03-08, so the span below is 47 hours.
	now := time.Date(2026, 3, 7, 10, 0, 0, 0, loc)
	want := time.Date(2026, 3, 9, 0, 0, 0, 0, loc)
	if got := s.jobs[0].next(now); !got.Equal(want) {
		t.Errorf("next(%v) = %v, want %v (local midnight, two calendar days later)", now, got, want)
	}
}
