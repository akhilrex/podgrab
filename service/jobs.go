package service

import (
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

// gocron starts every scheduled job in a brand new goroutine and never checks
// whether the previous run of the same job has finished. A job that takes longer
// than its interval (or that blocks forever on a network call) therefore piles up
// copies of itself until the process runs out of memory. Every scheduled job goes
// through Guard so that only one copy of it can run at a time, and so that a panic
// inside a job is logged instead of killing the whole process.

var (
	runningJobsMu sync.Mutex
	runningJobs   = make(map[string]bool)
)

func tryStartJob(name string) bool {
	runningJobsMu.Lock()
	defer runningJobsMu.Unlock()
	if runningJobs[name] {
		return false
	}
	runningJobs[name] = true
	return true
}

func finishJob(name string) {
	runningJobsMu.Lock()
	delete(runningJobs, name)
	runningJobsMu.Unlock()
}

// RunGuarded runs fn unless another run with the same name is still in progress.
// It reports whether fn was run.
func RunGuarded(name string, fn func()) bool {
	if !tryStartJob(name) {
		Logger.Infow("Job still running from a previous trigger, skipping", "job", name)
		return false
	}
	defer finishJob(name)
	defer func() {
		if r := recover(); r != nil {
			Logger.Errorw("Job panicked", "job", name, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
		}
	}()
	start := time.Now()
	fn()
	Logger.Infow("Job finished", "job", name, "took", time.Since(start).String())
	return true
}

// Guard wraps fn for use with gocron.
func Guard(name string, fn func()) func() {
	return func() {
		RunGuarded(name, fn)
	}
}

// GuardErr wraps a job that returns an error for use with gocron.
func GuardErr(name string, fn func() error) func() {
	return func() {
		RunGuarded(name, func() {
			if err := fn(); err != nil {
				Logger.Errorw("Job failed", "job", name, "error", err.Error())
			}
		})
	}
}

// GoSafe runs fn in a goroutine and recovers from panics, so that a bad feed or
// URL can't take the whole app down.
func GoSafe(name string, fn func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				Logger.Errorw("Background task panicked", "task", name, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			}
		}()
		fn()
	}()
}

// singleRunner runs at most one copy of a task at a time. A request that comes
// in while the task is running isn't dropped: it queues one more run that starts
// as soon as the current one finishes (several requests still mean one rerun).
type singleRunner struct {
	mu      sync.Mutex
	pending atomic.Bool
}

func (r *singleRunner) Run(name string, fn func() error) error {
	for {
		if !r.mu.TryLock() {
			r.pending.Store(true)
			Logger.Infow("Already running; another pass will follow", "job", name)
			return nil
		}
		r.pending.Store(false)
		err := func() error {
			defer r.mu.Unlock()
			return fn()
		}()
		if err != nil || !r.pending.Load() {
			return err
		}
	}
}
