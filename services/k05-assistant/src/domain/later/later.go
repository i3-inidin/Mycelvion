// Package later brings something to another component that does not have to take it at once. It is tried again as
// long as that can succeed, and nobody waits for it.
package later

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// most is how many jobs can wait.
	most = 1000
	// pause is the time after an attempt that has failed. Whoever is away for one job is away for all.
	pause = 2 * time.Second
	// ending is how long the last attempts may take together when the unit ends.
	ending = 3 * time.Second
)

// ErrFull says that a job is lost because too many others wait.
var ErrFull = errors.New("too many jobs wait")

// Job is something to do about a run.
type Job struct {
	Run wire.ID
	// Until is when it cannot succeed any more.
	Until time.Time
	Do    func(ctx context.Context) error
}

// Line does jobs one after the other.
type Line struct {
	again func(err error) bool
	lost  func(run wire.ID, err error)
	jobs  chan Job

	mu    sync.Mutex
	fault error
}

// New returns an empty line. The first function reports whether another attempt can succeed after an error, the
// second one hears of every job that is given up.
func New(again func(err error) bool, lost func(run wire.ID, err error)) *Line {
	return &Line{again: again, lost: lost, jobs: make(chan Job, most)}
}

// Add puts a job at the end of the line.
func (l *Line) Add(job Job) {
	select {
	case l.jobs <- job:
	default:
		l.lost(job.Run, ErrFull)
	}
}

// Run does the jobs until the context ends, and then tries each that is left once more.
func (l *Line) Run(ctx context.Context) {
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case job := <-l.jobs:
			if !l.try(ctx, job) {
				rest(ctx)
			}
		}
	}
	l.finish(ctx)
}

// rest waits after an attempt that has failed.
func rest(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(pause):
	}
}

// Fault returns why the last attempt has failed when its job waits for another one, or nil.
func (l *Line) Fault() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fault
}

// note keeps the end of the last attempt for Fault.
func (l *Line) note(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fault = err
}

// try does a job and reports whether that was its last attempt.
func (l *Line) try(ctx context.Context, job Job) bool {
	err := job.Do(ctx)
	if err != nil && (ctx.Err() != nil || l.again(err)) && time.Now().Before(job.Until) {
		l.note(err)
		l.Add(job)
		return false
	}
	l.note(nil)
	if err != nil {
		l.lost(job.Run, err)
	}
	return true
}

// finish tries what is left once more.
func (l *Line) finish(ctx context.Context) {
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), ending)
	defer end()
	for {
		select {
		case job := <-l.jobs:
			if err := job.Do(ctx); err != nil {
				l.lost(job.Run, err)
			}
		default:
			return
		}
	}
}
