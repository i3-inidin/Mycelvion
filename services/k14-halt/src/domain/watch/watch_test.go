package watch

import (
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts/haltstest"
)

func TestHeartbeats(t *testing.T) {
	play(t, evidence, func(s *stage) {
		s.expect(time.Hour, "")
		s.says("")
		if s.questions() != 0 || s.node.Commands() != 0 {
			s.Errorf("%d questions and %d commands", s.questions(), s.node.Commands())
		}
	})
}

// A missing transport is not a missing component: K13 is asked, and nothing halts.
func TestMissingTransport(t *testing.T) {
	play(t, evidence, func(s *stage) {
		s.change(func() { s.beats = false })
		s.expect(time.Hour, "")
		s.says("but it answers that it works")
		if s.questions() < 700 {
			s.Errorf("%d questions in an hour", s.questions())
		}
		s.change(func() { s.beats = true })
		s.expect(6*time.Second, "")
		s.says("")
	})
}

// Without any sign of life for 30 seconds the installation stops. The halt ends when K13 is back, and
// the same one returns when it is missing again.
func TestMissingEvidence(t *testing.T) {
	play(t, evidence, func(s *stage) {
		s.leave() // half a second after the last heartbeat
		s.expect(29*time.Second, "")
		s.says("k13 gives no sign of life: no answer")
		s.expect(time.Second, halts.Active)
		first := s.node.Newest()
		if first.Effect != halts.Stop || first.Scope != halts.System || first.Reason.Code != halts.EvidenceMissing {
			s.Errorf("halt %+v", first)
		}
		s.expect(time.Hour, halts.Active)
		s.change(func() { s.answer = nil })
		s.expect(6*time.Second, halts.Observation)
		s.leave()
		s.expect(20*time.Second, halts.Observation)
		s.expect(16*time.Second, halts.Active)
		s.change(func() { s.beats = true })
		s.expect(6*time.Second, halts.Observation)
		if again := s.node.Newest(); again.ID != first.ID {
			s.Errorf("another halt %+v", again)
		}
		if s.node.Commands() != 4 {
			s.Errorf("%d commands", s.node.Commands())
		}
	})
}

// K13's own word that it is halted counts at once, over both ways. When it disappears afterwards the
// halt stays.
func TestHaltedEvidence(t *testing.T) {
	play(t, evidence, func(s *stage) {
		s.change(func() { s.ready, s.answer = false, ErrHalted })
		s.expect(6*time.Second, halts.Active)
		s.says("k13: it says that it is halted")
		s.leave()
		s.expect(time.Minute, halts.Active)
		s.change(func() { s.ready, s.beats = true, true })
		s.expect(6*time.Second, halts.Observation)
		s.change(func() { s.beats, s.answer = false, ErrHalted })
		s.expect(7*time.Second, halts.Observation)
		s.expect(4*time.Second, halts.Active)
	})
}

// K18 has no heartbeats. Halted or away for 60 seconds, it takes writing from the installation.
func TestMissingKeys(t *testing.T) {
	for _, answer := range []error{errAway, ErrHalted} {
		play(t, keys, func(s *stage) {
			s.expect(time.Hour, "")
			s.change(func() { s.answer = answer }) // the last good answer is at most five seconds old
			s.expect(50*time.Second, "")
			s.says(answer.Error())
			s.expect(11*time.Second, halts.Active)
			if halt := s.node.Newest(); halt.Effect != halts.ReadOnly {
				s.Errorf("halt %+v", halt)
			}
			s.change(func() { s.answer = nil })
			s.expect(6*time.Second, halts.Observation)
			s.says("")
		})
	}
}

// Only the leader asks and halts. A new one waits as long as after a start, because nobody has asked
// for it before.
func TestNewLeader(t *testing.T) {
	play(t, evidence, func(s *stage) {
		s.node.Lead(0)
		s.leave()
		s.expect(time.Hour, "")
		s.says("no heartbeat of k13 for 1h0m0s")
		if s.questions() != 0 {
			s.Errorf("a node that does not lead has asked %d times", s.questions())
		}
		s.node.Lead(2)
		s.expect(20*time.Second, "")
		s.node.Lead(3)
		s.expect(29*time.Second, "")
		s.expect(3*time.Second, halts.Active)
	})
}

// A heartbeat counts for the time at which it was sent. One that was long on its way is no sign of life,
// and a clock that is ahead gives nobody more time.
func TestLateHeartbeats(t *testing.T) {
	play(t, evidence, func(s *stage) {
		s.change(func() { s.late, s.answer = 40*time.Second, errAway })
		s.expect(29*time.Second, "")
		s.expect(3*time.Second, halts.Active)
		s.change(func() { s.late = -time.Hour })
		s.expect(6*time.Second, halts.Observation)
		s.leave()
		s.expect(36*time.Second, halts.Active)
	})
}

// Without a majority nothing changes; what is due happens as soon as there is one.
func TestNoMajority(t *testing.T) {
	play(t, evidence, func(s *stage) {
		s.node.Isolate(true)
		s.leave()
		s.expect(time.Hour, "")
		s.node.Isolate(false)
		s.expect(time.Second, halts.Active)
	})
}

// A finding of K15 brings back what is in observation, and is not written down when nothing is.
func TestFinding(t *testing.T) {
	node := haltstest.New()
	id := node.Order(t, halts.Tool, "mail-gateway").ID
	find := func(subject string, want halts.Phase, commands int) {
		t.Helper()
		before := node.Commands()
		err := Return(t.Context(), node, Finding{Dimension: "tool", Subject: subject, Found: wire.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if halt := node.Halt(id); halt.State != want || node.Commands()-before != commands {
			t.Errorf("%s: %s after %d commands", subject, halt.State, node.Commands()-before)
		}
	}
	find("mail-gateway", halts.Active, 0)
	node.Release(t, id, 15)
	find("crm-gateway", halts.Observation, 1)
	find("mail-gateway", halts.Active, 1)
	node.Isolate(true)
	if err := Return(t.Context(), node, Finding{}); !errors.Is(err, halts.ErrNoMajority) {
		t.Errorf("a finding without a majority: %v", err)
	}
}
