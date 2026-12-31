package heartbeat_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/heartbeat"
)

const (
	ready     = `k13.heartbeat {"acceptor":"ready","size":3}`
	halted    = `k13.heartbeat {"acceptor":"halted","size":3}`
	logHalt   = `k13.halted {"reason":"log"}`
	otherHalt = `k13.halted {"reason":"consistency"}`
	epochHalt = `k13.halted {"reason":"epoch"}`
)

// stage is a chain that is in the state a test gives it, and what K14 hears of it.
type stage struct {
	mu    sync.Mutex
	head  chain.Head
	halt  *chain.Halt
	since time.Time
	// deaf lets every event fail.
	deaf  bool
	heard []string
}

func (s *stage) Head() chain.Head {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.head
}

func (s *stage) Halted() (*chain.Halt, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.halt, s.since
}

func (s *stage) publish(_ context.Context, kind string, data any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deaf {
		return errors.New("nobody listens")
	}
	text, err := json.Marshal(data)
	s.heard = append(s.heard, kind+" "+string(text))
	return err
}

// set changes the state between two looks of the heart.
func (s *stage) set(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

// stop halts the chain from now on, resume ends the halt.
func (s *stage) stop(reason chain.Reason) {
	s.set(func() { s.halt, s.since = &chain.Halt{Reason: reason, Cause: errors.New("a fault")}, time.Now() })
}

func (s *stage) resume() { s.set(func() { s.halt = nil }) }

// expect lets time pass and checks what K14 hears meanwhile.
func (s *stage) expect(t *testing.T, during time.Duration, events ...string) {
	t.Helper()
	time.Sleep(during)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Equal(s.heard, events) {
		t.Errorf("heard %q, expected %q", s.heard, events)
	}
	s.heard = nil
}

// run starts a heart, which looks at every full second, and a test half a second later.
func run(t *testing.T, of *stage, test func(t *testing.T)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		ended := make(chan error, 1)
		go func() { ended <- heartbeat.New(of, of.publish, slog.New(slog.DiscardHandler)).Run(ctx) }()
		time.Sleep(500 * time.Millisecond)
		test(t)
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
}

func TestAHeartbeatEveryFiveSeconds(t *testing.T) {
	of := &stage{head: chain.Head{Size: 3, Leaf: entry.Empty}}
	run(t, of, func(t *testing.T) {
		of.expect(t, 0, ready)
		of.expect(t, 4*time.Second)
		of.expect(t, time.Second, ready)
		of.expect(t, 10*time.Second, ready, ready)
	})
}

func TestAHaltOfTheLogIsToldWhenItLasts(t *testing.T) {
	of := &stage{head: chain.Head{Size: 3, Leaf: entry.Empty}}
	run(t, of, func(t *testing.T) {
		of.expect(t, 4*time.Second, ready)
		of.stop(chain.Log)
		of.expect(t, 4*time.Second)
		of.resume()
		of.expect(t, time.Second, ready) // the one that was due
		of.stop(chain.Log)
		of.expect(t, 5*time.Second)
		of.expect(t, time.Second, logHalt, halted)
		of.expect(t, 5*time.Second, halted)
		of.resume()
		of.expect(t, time.Second, ready)
	})
}

func TestAContradictionIsToldAtOnce(t *testing.T) {
	of := &stage{head: chain.Head{Size: 3, Leaf: entry.Empty}}
	run(t, of, func(t *testing.T) {
		of.expect(t, time.Second, ready)
		of.stop(chain.Consistency)
		of.expect(t, time.Second, otherHalt, halted)
		of.expect(t, 5*time.Second, halted)
	})
}

// After a loss K14 hears first of the contradiction, and then that two people have to confirm the new epoch.
func TestAnEpochThatNobodyHasConfirmedIsToldAtOnce(t *testing.T) {
	of := &stage{head: chain.Head{Size: 3, Leaf: entry.Empty}}
	run(t, of, func(t *testing.T) {
		of.stop(chain.Consistency)
		of.expect(t, time.Second, ready, otherHalt, halted)
		of.stop(chain.Unconfirmed)
		of.expect(t, time.Second, epochHalt, halted)
		of.expect(t, 5*time.Second, halted)
		of.resume()
		of.expect(t, time.Second, ready)
	})
}

func TestAnUnknownSizeIsNotMadeUp(t *testing.T) {
	of := &stage{halt: &chain.Halt{Reason: chain.Log, Cause: errors.New("the log is being opened")}}
	run(t, of, func(t *testing.T) {
		of.expect(t, 0, logHalt)
		of.expect(t, 20*time.Second)
		of.set(func() { of.halt, of.head = nil, chain.Head{Leaf: entry.Empty} })
		of.expect(t, time.Second, `k13.heartbeat {"acceptor":"ready","size":0}`)
	})
}

func TestWhatCouldNotBeSentIsNotSentLater(t *testing.T) {
	of := &stage{head: chain.Head{Size: 3, Leaf: entry.Empty}, deaf: true}
	run(t, of, func(t *testing.T) {
		of.stop(chain.Consistency)
		of.expect(t, 20*time.Second)
		of.set(func() { of.halt, of.deaf = nil, false })
		of.expect(t, time.Second, ready)
	})
}
