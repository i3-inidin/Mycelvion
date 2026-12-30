package deliver

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts/haltstest"
)

// errAway is what a component that does not answer looks like.
var errAway = errors.New("no answer")

// stage is a courier with a receiver that the test plays, and a clock that only the test moves.
type stage struct {
	*testing.T
	node    *haltstest.Node
	courier *Courier
	log     *servicetest.Log

	mu sync.Mutex
	// away says that the receiver takes nothing, and refused names what it alone does not take.
	away    bool
	refused string
	// tried counts the attempts, and taken what the receiver has, by the target of the halt.
	tried int
	taken map[string]int
}

// revoke is K19.
func (s *stage) revoke(_ context.Context, revocation halts.Revocation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tried++
	if s.away || revocation.Target == s.refused {
		return errAway
	}
	s.taken[revocation.Target]++
	return nil
}

// play lets a test run with the courier for revocations.
func play(t *testing.T, test func(s *stage)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		s := &stage{T: t, node: haltstest.New(), log: servicetest.NewLog(), taken: map[string]int{}, refused: "nothing"}
		s.courier = NewRevocations(s.node, s.revoke, slog.New(s.log))
		ctx, cancel := context.WithCancel(t.Context())
		var running sync.WaitGroup
		running.Go(func() { _ = s.courier.Run(ctx) })
		test(s)
		cancel()
		running.Wait()
	})
}

// change changes the receiver.
func (s *stage) change(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

// expect lets time pass and checks how often the receiver has taken what.
func (s *stage) expect(after time.Duration, want map[string]int) {
	s.Helper()
	time.Sleep(after)
	synctest.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !maps.Equal(s.taken, want) {
		s.Errorf("the receiver has taken %v, expected %v", s.taken, want)
	}
}

// says checks what the health report has to say.
func (s *stage) says(want string) {
	s.Helper()
	fault := s.courier.Fault()
	if (fault == nil) != (want == "") || (fault != nil && !strings.HasPrefix(fault.Error(), want)) {
		s.Errorf("the health report says %v, expected %q", fault, want)
	}
}

// done checks whether the follow-up of a halt shows people that it is done.
func (s *stage) done(id wire.ID, want bool) {
	s.Helper()
	if followUps := s.node.Halt(id).FollowUps; len(followUps) != 1 || followUps[0].Done.IsZero() == want {
		s.Errorf("follow-ups %+v, expected done: %v", followUps, want)
	}
}

// Every halt with action tokens is brought to K19 at once, and again when it comes back.
func TestRevocations(t *testing.T) {
	play(t, func(s *stage) {
		s.expect(time.Hour, map[string]int{})
		first := s.node.Order(t, halts.Tool, "mail/send")
		s.node.Order(t, halts.Key, "k19.action-token/k19@3")
		s.expect(0, map[string]int{"mail/send": 1})
		s.done(first.ID, true)
		s.node.Release(t, first.ID, 15)
		s.expect(time.Minute, map[string]int{"mail/send": 1})
		second := s.node.Order(t, halts.Tool, "mail/send") // disturbs the observation of the first one
		s.expect(0, map[string]int{"mail/send": 3})
		s.done(first.ID, true)
		s.done(second.ID, true)
		s.says("")
		if messages := s.log.Messages(); len(messages) != 0 {
			s.Errorf("log %q", messages)
		}
	})
}

// While K19 is away K14 tries again every five seconds, and one attempt after its return is enough.
func TestAway(t *testing.T) {
	play(t, func(s *stage) {
		s.change(func() { s.away = true })
		first := s.node.Order(t, halts.Tool, "mail/send")
		time.Sleep(time.Second)
		s.node.Order(t, halts.Agent, "a-01h2xcejqtf2nbrexx3vqjhp41")
		s.expect(20*time.Second, map[string]int{})
		s.says("2 wait for k19, the oldest for 21s: no answer")
		s.done(first.ID, false)
		if s.tried != 5 {
			s.Errorf("%d attempts in 21 seconds", s.tried)
		}
		s.change(func() { s.away = false })
		s.expect(5*time.Second, map[string]int{"mail/send": 1, "a-01h2xcejqtf2nbrexx3vqjhp41": 1})
		s.says("")
		s.done(first.ID, true)
		want := []string{"something waits for its receiver", "the receiver takes what has waited for it"}
		if messages := s.log.Messages(); !slices.Equal(messages, want) {
			s.Errorf("log %q", messages)
		}
	})
}

// One halt whose tokens K19 does not revoke holds up nobody, and is tried again.
func TestOneRefused(t *testing.T) {
	play(t, func(s *stage) {
		s.change(func() { s.refused = "mail/send" })
		first := s.node.Order(t, halts.Tool, "mail/send")
		s.node.Order(t, halts.Tool, "crm/update")
		s.node.Order(t, halts.Tool, "crm/delete")
		s.expect(6*time.Second, map[string]int{"crm/update": 1, "crm/delete": 1})
		s.says("1 wait for k19")
		s.done(first.ID, false)
		s.change(func() { s.refused = "nothing" })
		s.expect(5*time.Second, map[string]int{"crm/update": 1, "crm/delete": 1, "mail/send": 1})
		s.says("")
	})
}

// A halt that is over has no follow-up any more: what was allowed after it must stay.
func TestOver(t *testing.T) {
	play(t, func(s *stage) {
		s.change(func() { s.away = true })
		halt := s.node.Order(t, halts.Tool, "mail/send")
		s.node.Release(t, halt.ID, 1)
		s.expect(time.Minute, map[string]int{})
		s.node.Order(t, halts.Key, "k19.action-token/k19@3") // time alone changes nothing on this node
		s.change(func() { s.away = false })
		s.expect(time.Hour, map[string]int{})
		s.says("")
	})
}

// Only the leader delivers, and only what a majority knows. A new leader finds what waits.
func TestLeader(t *testing.T) {
	play(t, func(s *stage) {
		s.node.Lead(0)
		s.node.Order(t, halts.Tool, "mail/send")
		s.expect(time.Hour, map[string]int{})
		s.says("")
		s.node.Lead(2)
		s.expect(time.Second, map[string]int{"mail/send": 1})

		s.change(func() { s.away = true })
		s.node.Order(t, halts.Tool, "crm/update")
		s.expect(time.Second, map[string]int{"mail/send": 1})
		s.says("1 wait for k19")
		s.node.Lead(0)
		s.expect(5*time.Second, map[string]int{"mail/send": 1})
		s.says("")

		s.change(func() { s.away = false })
		s.node.Isolate(true)
		s.node.Lead(3)
		s.expect(time.Minute, map[string]int{"mail/send": 1})
		s.node.Isolate(false)
		s.expect(time.Second, map[string]int{"mail/send": 1, "crm/update": 1})
	})
}
