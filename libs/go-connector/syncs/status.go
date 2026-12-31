// What others can ask about a worker: its state, its lag and its fault.

package syncs

import (
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

// The states of k09.connector.v1.
const (
	// Ready: the last sync came to its end, or there is nothing to do.
	Ready = "ready"
	// Syncing: the first full sync has not come to its end yet.
	Syncing = "syncing"
	// Throttled: the source wants fewer requests.
	Throttled = "throttled"
	// Degraded: the last sync ended early, or K09 takes nothing at the moment.
	Degraded = "degraded"
)

// Health says how a worker is doing.
type Health struct {
	State string
	// Synced is when the last sync began that came to its end. It is zero before the first one.
	Synced time.Time
	// LastDelta is the same for the last look at the changes.
	LastDelta time.Time
}

// status is what the worker knows about itself.
type status struct {
	mu      sync.Mutex
	running bool
	idle    bool
	// throttled is how many requests to the source wait because it has asked for that.
	throttled int
	// fault is why the last sync ended early.
	fault error
	// waiting is why K09 takes nothing at the moment.
	waiting   *problem.Problem
	synced    time.Time
	lastDelta time.Time
}

// Health returns how the worker is doing.
func (w *Worker) Health() Health {
	s := &w.status
	s.mu.Lock()
	defer s.mu.Unlock()
	health := Health{State: Ready, Synced: s.synced, LastDelta: s.lastDelta}
	switch {
	case s.throttled > 0:
		health.State = Throttled
	case s.fault != nil || s.waiting != nil:
		health.State = Degraded
	case s.synced.IsZero() && !s.idle:
		health.State = Syncing
	}
	return health
}

// Fault returns why the source is not in step, or nil. It is a notice for an administrator.
func (w *Worker) Fault() error {
	w.status.mu.Lock()
	defer w.status.mu.Unlock()
	if w.status.waiting != nil {
		return w.status.waiting
	}
	return w.status.fault
}

// isRunning reports whether a sync runs.
func (s *status) isRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// begin says that a sync runs.
func (s *status) begin() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running = true
}

// ended keeps how a sync ended, and reports whether it ended with a fault that is new.
func (s *status) ended(idle bool, fault error) (isNew bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	isNew = fault != nil && (s.fault == nil || s.fault.Error() != fault.Error())
	s.running, s.idle, s.fault = false, idle, fault
	return isNew
}

// reached keeps until when K09 has everything.
func (s *status) reached(state State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.synced = state.LastFullSync
	if state.CompleteUntil.After(s.synced) {
		s.synced = state.CompleteUntil
	}
}

// delta keeps when the last look at the changes began.
func (s *status) delta(began time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastDelta = began
}

// throttle counts the requests that wait because the source wants fewer of them.
func (s *status) throttle(waits bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if waits {
		s.throttled++
	} else {
		s.throttled--
	}
}

// waits keeps why K09 takes nothing, and reports whether that is new.
func (s *status) waits(answer *problem.Problem) (isNew bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	isNew = s.waiting == nil
	s.waiting = answer
	return isNew
}

// goesOn says that K09 has answered.
func (s *status) goesOn() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waiting = nil
}
