package watch

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts/haltstest"
)

// errAway is what a component that does not answer looks like.
var errAway = errors.New("no answer")

// stage is a watcher with a component that the test plays, and a clock that only the test moves.
type stage struct {
	*testing.T
	node    *haltstest.Node
	watcher *Watcher

	mu sync.Mutex
	// beats says that heartbeats arrive, late how old they are then, and ready what they say.
	beats, ready bool
	late         time.Duration
	// answer is what the component says when it is asked, and asked how often it was.
	answer error
	asked  int
}

// ask is what the watcher asks the component.
func (s *stage) ask(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked++
	return s.answer
}

// evidence and keys are the components of the design with their longest times.
func evidence(ask Ask) Component { return Evidence(30*time.Second, ask) }
func keys(ask Ask) Component     { return Keys(time.Minute, ask) }

// play lets a test run against a component that works. The watcher looks at every full second, the
// component sends its heartbeats at the same time, and the test acts half a second later.
func play(t *testing.T, component func(ask Ask) Component, test func(s *stage)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		s := &stage{T: t, node: haltstest.New(), ready: true}
		watched := component(s.ask)
		s.beats = watched.beats
		s.watcher = New(watched, s.node, 15, slog.New(slog.DiscardHandler))
		ctx, cancel := context.WithCancel(t.Context())
		var running sync.WaitGroup
		running.Go(func() { _ = s.watcher.Run(ctx) })
		running.Go(func() { s.beat(ctx) })
		time.Sleep(500 * time.Millisecond)
		test(s)
		cancel()
		running.Wait()
	})
}

// beat sends the heartbeats of the component.
func (s *stage) beat(ctx context.Context) {
	for ctx.Err() == nil {
		s.mu.Lock()
		beats, ready, sent := s.beats, s.ready, time.Now().Add(-s.late)
		s.mu.Unlock()
		if beats {
			s.watcher.Heartbeat(ready, sent)
		}
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
}

// change changes the component.
func (s *stage) change(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

// questions returns how often the component was asked.
func (s *stage) questions() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asked
}

// leave lets the component disappear, with its heartbeats.
func (s *stage) leave() {
	s.change(func() { s.beats, s.answer = false, errAway })
}

// expect lets time pass and checks where the halt of the component stands then.
func (s *stage) expect(after time.Duration, want halts.Phase) {
	s.Helper()
	time.Sleep(after)
	if phase := s.node.Signalled(s.watcher.component.reason); phase != want {
		s.Errorf("the halt is %q, expected %q", phase, want)
	}
}

// says checks what the health report has to say.
func (s *stage) says(want string) {
	s.Helper()
	fault := s.watcher.Fault()
	if (fault == nil) != (want == "") || (fault != nil && !strings.Contains(fault.Error(), want)) {
		s.Errorf("the health report says %v, expected %q", fault, want)
	}
}
