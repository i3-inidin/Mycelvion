package deliver

import (
	"context"
	"log/slog"
	"strconv"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// toChain is a courier to K13.
func toChain(s *stage, log *slog.Logger) *Courier {
	write := func(ctx context.Context, entries []halts.Entry) error {
		names := make([]string, len(entries))
		for index := range entries {
			s.calledIn(ctx, entries[index].Origin)
			names[index] = describe(&entries[index])
		}
		return s.take(names...)
	}
	return NewJournal(s.node, write, func(context.Context) error { return s.take() }, log)
}

// describe returns what an entry says.
func describe(entry *halts.Entry) string {
	switch {
	case entry.Halt != nil:
		return entry.Halt.Target + " " + entry.Halt.Change
	case entry.Release != nil:
		return entry.Release.Change
	default:
		return "gap before " + strconv.Itoa(entry.Gap.Entries)
	}
}

// Every change gets into the chain at once, in the order of the changes and in the run of its cause.
func TestJournal(t *testing.T) {
	play(t, toChain, func(s *stage) {
		first := s.node.Order(t, halts.Tool, "mail-gateway")
		s.expect(0, "mail-gateway active")
		s.node.Release(t, first.ID, 15)
		s.expect(0, "mail-gateway active", "observation")
		s.node.Order(t, halts.Tool, "mail-gateway") // disturbs the observation of the first one
		s.expect(time.Hour, "mail-gateway active", "observation", "mail-gateway active", "mail-gateway returned")
		s.says("")
	})
}

// After a long absence of K13 one mark stands before everything that had to wait. The attempts in
// between leave nothing in the log of the cluster.
func TestLongAbsence(t *testing.T) {
	play(t, toChain, func(s *stage) {
		s.change(true, "")
		s.node.Order(t, halts.Tool, "mail-gateway")
		s.node.Order(t, halts.Tool, "crm-gateway")
		before := s.node.Commands()
		s.expect(10 * time.Minute)
		if after := s.node.Commands(); after != before {
			s.Errorf("%d commands for attempts that failed", after-before)
		}
		s.says("2 wait for k13, the oldest for 10m0s: no answer")
		s.change(false, "")
		s.expect(5*time.Second, "gap before 2", "mail-gateway active", "crm-gateway active")
		s.says("")
	})
}

// A short absence needs no mark.
func TestShortAbsence(t *testing.T) {
	play(t, toChain, func(s *stage) {
		s.change(true, "")
		s.node.Order(t, halts.Tool, "mail-gateway")
		s.expect(24 * time.Second)
		s.change(false, "")
		s.expect(5*time.Second, "mail-gateway active")
	})
}

// An entry that K13 does not take holds up all later ones, because the chain has them in their order.
// The mark before it stays the only one.
func TestEntryRefused(t *testing.T) {
	play(t, toChain, func(s *stage) {
		s.change(false, "mail-gateway active")
		s.node.Order(t, halts.Tool, "mail-gateway")
		s.node.Order(t, halts.Tool, "crm-gateway")
		s.expect(time.Hour, "gap before 2")
		s.says("2 wait for k13, the oldest for 1h0m0s: no answer")
		s.change(false, "")
		s.expect(5*time.Second, "gap before 2", "mail-gateway active", "crm-gateway active")
	})
}
