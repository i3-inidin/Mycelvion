package deliver

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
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
	// tried counts the attempts, and taken is what the receiver has got, in its order.
	tried int
	taken []string
}

// play lets a test run with a courier.
func play(t *testing.T, courier func(s *stage, log *slog.Logger) *Courier, test func(s *stage)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		s := &stage{T: t, node: haltstest.New(), log: servicetest.NewLog()}
		s.courier = courier(s, slog.New(s.log))
		ctx, cancel := context.WithCancel(t.Context())
		var running sync.WaitGroup
		running.Go(func() { _ = s.courier.Run(ctx) })
		test(s)
		cancel()
		running.Wait()
	})
}

// take is the receiver. It takes all or nothing.
func (s *stage) take(names ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tried++
	if s.away || slices.Contains(names, s.refused) {
		return errAway
	}
	s.taken = append(s.taken, names...)
	return nil
}

// calledIn checks that a call is made in the run of its cause, and for K14 itself.
func (s *stage) calledIn(ctx context.Context, origin halts.Origin) {
	s.Helper()
	if call, _ := callctx.From(ctx); call.Run != origin.Run || call.Purpose != origin.Purpose || call.Token != nil {
		s.Errorf("called in %+v because of %+v", call, origin)
	}
}

// change changes the receiver.
func (s *stage) change(away bool, refused string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.away, s.refused = away, refused
}

// expect lets time pass and checks what the receiver has got since the beginning.
func (s *stage) expect(after time.Duration, want ...string) {
	s.Helper()
	time.Sleep(after)
	synctest.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Equal(s.taken, want) {
		s.Errorf("the receiver has %q, expected %q", s.taken, want)
	}
}

// says checks how the notice in the health report begins. K15 gets a time only when there is a notice.
func (s *stage) says(want string) {
	s.Helper()
	fault := s.courier.Fault()
	if (fault == nil) != (want == "") || (fault != nil && !strings.HasPrefix(fault.Error(), want)) {
		s.Errorf("the health report says %v, expected %q", fault, want)
	}
	if waits := s.courier.Waits(); (waits == 0) != (want == "") {
		s.Errorf("something waits for %s, and the health report says %v", waits, fault)
	}
}

// done checks whether the follow-up of a halt shows people that it is done.
func (s *stage) done(id wire.ID, want bool) {
	s.Helper()
	if followUps := s.node.Halt(id).FollowUps; len(followUps) != 1 || followUps[0].Done.IsZero() == want {
		s.Errorf("follow-ups %+v, expected done: %v", followUps, want)
	}
}

// While a receiver is away K14 tries again every five seconds, and one attempt after its return is
// enough. The log says both once.
func TestAway(t *testing.T) {
	play(t, toTransport, func(s *stage) {
		s.change(true, "")
		s.node.Order(t, halts.Tool, "mail-gateway")
		time.Sleep(time.Second)
		s.node.Order(t, halts.Tool, "crm-gateway")
		s.expect(20 * time.Second)
		s.says("2 wait for the event transport, the oldest for 21s: no answer")
		if waits := s.courier.Waits(); s.tried != 5 || waits != 21*time.Second {
			s.Errorf("%d attempts in %s", s.tried, waits)
		}
		s.change(false, "")
		s.expect(4*time.Second, "k14.halted", "k14.halted")
		s.says("")
		want := []string{"something waits for its receiver", "the receiver takes what has waited for it"}
		if messages := s.log.Messages(); !slices.Equal(messages, want) {
			s.Errorf("log %q", messages)
		}
	})
}

// Only the leader delivers, and only what a majority knows. A new leader finds what waits.
func TestLeader(t *testing.T) {
	play(t, toTransport, func(s *stage) {
		s.node.Lead(0)
		s.node.Order(t, halts.Tool, "mail-gateway")
		s.expect(time.Hour)
		s.says("")
		s.node.Lead(2)
		s.expect(time.Second, "k14.halted")

		s.change(true, "")
		s.node.Order(t, halts.Tool, "crm-gateway")
		s.expect(time.Second, "k14.halted")
		s.says("1 wait for the event transport")
		s.node.Lead(0)
		s.expect(5*time.Second, "k14.halted")
		s.says("")

		s.change(false, "")
		s.node.Isolate(true)
		s.node.Lead(3)
		s.expect(time.Minute, "k14.halted")
		s.node.Isolate(false)
		s.expect(time.Second, "k14.halted", "k14.halted")
	})
}
