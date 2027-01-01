package deliver

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// toTokens is a courier to K19.
func toTokens(s *stage, log *slog.Logger) *Courier {
	return NewRevocations(s.node, func(ctx context.Context, revocation halts.Revocation) error {
		s.calledIn(ctx, halts.Origin{Run: revocation.Origin.Run, Purpose: "system.revocations"})
		return s.take(revocation.Target)
	}, log)
}

// Every halt with action tokens is brought to K19 at once, and again when it comes back.
func TestRevocations(t *testing.T) {
	play(t, toTokens, func(s *stage) {
		s.expect(time.Hour)
		first := s.node.Order(t, halts.Tool, "mail-gateway")
		s.node.Order(t, halts.Key, "k19.action-token/k19@3")
		s.expect(0, "mail-gateway")
		s.done(first.ID, true)
		s.node.Release(t, first.ID, 15)
		s.expect(time.Minute, "mail-gateway")
		second := s.node.Order(t, halts.Tool, "mail-gateway") // disturbs the observation of the first one
		s.expect(0, "mail-gateway", "mail-gateway", "mail-gateway")
		s.done(first.ID, true)
		s.done(second.ID, true)
		s.says("")
		if messages := s.log.Messages(); len(messages) != 0 {
			s.Errorf("log %q", messages)
		}
	})
}

// One halt whose tokens K19 does not revoke holds up nobody, and is tried again.
func TestOneRefused(t *testing.T) {
	play(t, toTokens, func(s *stage) {
		s.change(false, "mail-gateway")
		first := s.node.Order(t, halts.Tool, "mail-gateway")
		s.node.Order(t, halts.Tool, "crm-gateway")
		s.node.Order(t, halts.Tool, "crm-delete")
		s.expect(6*time.Second, "crm-gateway", "crm-delete")
		s.says("1 wait for k19")
		s.done(first.ID, false)
		s.change(false, "")
		s.expect(5*time.Second, "crm-gateway", "crm-delete", "mail-gateway")
		s.done(first.ID, true)
		s.says("")
	})
}

// A halt that is over has no follow-up any more: what was allowed after it must stay.
func TestOver(t *testing.T) {
	play(t, toTokens, func(s *stage) {
		s.change(true, "")
		halt := s.node.Order(t, halts.Tool, "mail-gateway")
		s.node.Release(t, halt.ID, 1)
		s.expect(time.Minute)
		s.node.Order(t, halts.Key, "k19.action-token/k19@3") // time alone changes nothing on this node
		s.change(false, "")
		s.expect(time.Hour)
		s.says("")
	})
}
