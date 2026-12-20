package scheduler

import (
	"context"
	"log"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

type job struct {
	name    string
	next    func(now time.Time) time.Time // when to fire after "now"
	fn      func()
	running atomic.Bool
}

type Scheduler struct {
	jobs []*job
}

func New() *Scheduler {
	return &Scheduler{}
}

func (s *Scheduler) Every(name string, interval time.Duration, fn func()) {
	if interval <= 0 {
		panic("scheduler: interval must be positive")
	}
	s.add(name, func(now time.Time) time.Time { return now.Add(interval) }, fn)
}

func (s *Scheduler) EveryNDaysAtMidnight(name string, days int, fn func()) {
	if days < 1 {
		panic("scheduler: days must be at least 1")
	}
	s.add(name, func(now time.Time) time.Time {
		year, month, day := now.Date()
		return time.Date(year, month, day+days, 0, 0, 0, 0, now.Location())
	}, fn)
}

func (s *Scheduler) add(name string, next func(time.Time) time.Time, fn func()) {
 	s.jobs = append(s.jobs, &job{name: name, next: next, fn: fn})
}

func (s *Scheduler) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, j := range s.jobs {
		wg.Add(1)
		go func(j *job) {
			defer wg.Done()
			j.loop(ctx)
		}(j)
	}
	wg.Wait()
}

func (j *job) loop(ctx context.Context) {
	timer := time.NewTimer(time.Until(j.next(time.Now())))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			j.launch()
			timer.Reset(time.Until(j.next(time.Now())))
		}
	}
}

func (j *job) launch() {
	if !j.running.CompareAndSwap(false, true) {
		log.Printf("scheduler: skipping %q because its previous run is still in progress", j.name)
		return
	}
	go func() {
		defer j.running.Store(false)
		defer func() {
			if r := recover(); r != nil {
				log.Printf("scheduler: job %q panicked: %v\n%s", j.name, r, debug.Stack())
			}
		}()
		j.fn()
	}()
}
