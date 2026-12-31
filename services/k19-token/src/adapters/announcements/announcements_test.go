package announcements_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/announcements"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

// kept is a ledger with its keeper. It notes what becomes of the events.
type kept struct {
	t        *testing.T
	doubt    error
	fault    error
	taken    []revocations.Revocation
	restored []wire.ID
}

// Current implements announcements.Keeper.
func (k *kept) Current() error { return k.doubt }

// Restore implements announcements.Keeper.
func (k *kept) Restore(ctx context.Context, event wire.ID) error {
	k.checkRun(ctx)
	k.restored = append(k.restored, event)
	return k.fault
}

// Revoke implements announcements.Ledger.
func (k *kept) Revoke(ctx context.Context, taken revocations.Revocation) (int, error) {
	k.checkRun(ctx)
	k.taken = append(k.taken, taken)
	return 1, k.fault
}

// checkRun checks that something happens on K19's own account.
func (k *kept) checkRun(ctx context.Context) {
	if call, inRun := callctx.From(ctx); !inRun || call.Purpose != "system.revocations" || call.Token != nil {
		k.t.Errorf("done as %+v", call)
	}
}

// hear lets K19 hear an event that matches its contract, and returns the identifier of the event.
func (k *kept) hear(kind string, data map[string]any) (wire.ID, error) {
	k.t.Helper()
	from, id := announcements.Identity, wire.NewID()
	if strings.HasPrefix(kind, "k18.") {
		from = announcements.Operations
	}
	event, err := events.New(from, "spiffe://test/"+from.Component(), id, kind, data)
	if err != nil {
		k.t.Fatal(err)
	}
	return id, announcements.New(k, k).Hear(k.t.Context(), event)
}

// proof is the entry an event of K02 names.
var proof = wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("an entry"))}

func TestEventsEndTokens(t *testing.T) {
	thing, before := string(wire.NewID()), wire.At(time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC))
	for kind, each := range map[string]struct {
		data   map[string]any
		scope  revocations.Scope
		target string
		reason revocations.Reason
		before time.Time
	}{
		"k02.delegation.revoked": {
			map[string]any{"delegation": thing, "reason": "delegator", "evidence": proof},
			revocations.Delegation, thing, revocations.DelegationRevoked, revocations.Forever,
		},
		"k02.runtime.stopped": {
			map[string]any{"runtime": thing, "reason": "killed", "evidence": proof},
			revocations.Runtime, thing, revocations.RuntimeStopped, revocations.Forever,
		},
		"k02.task-plan.closed": {
			map[string]any{"plan": thing, "state": "failed", "evidence": proof},
			revocations.Plan, thing, revocations.PlanClosed, revocations.Forever,
		},
		"k02.revocation": {
			map[string]any{"kind": "area", "id": "finance", "revoked_before": before},
			revocations.Area, "finance", revocations.IdentityRevoked, before.Time,
		},
		"k18.key.locked": {
			map[string]any{"key": "k19.action-token/main@4", "reason": "compromise"},
			revocations.Key, "k19.action-token/main@4", revocations.KeyLocked, time.Time{},
		},
	} {
		made := &kept{t: t}
		id, err := made.hear(kind, each.data)
		wanted := revocations.Revocation{
			Reach:  revocations.Reach{Scope: each.scope, Target: each.target},
			Reason: each.reason, Before: each.before, Event: id,
		}
		if err != nil || !slices.Equal(made.taken, []revocations.Revocation{wanted}) {
			t.Errorf("%s: %v, %+v instead of %+v", kind, err, made.taken, wanted)
		}
	}
}

func TestOtherEventsEndNothing(t *testing.T) {
	made, later := &kept{t: t}, wire.At(time.Now().Add(time.Hour))
	for kind, data := range map[string]map[string]any{
		"k02.delegation.review-due": {
			"delegation": wire.NewID(), "delegator": "p-01h2xcejqtf2nbrexx3vqjhp41", "review_due": later,
		},
		"k18.key.rotated": {
			"old": "k19.action-token/main@4", "new": "k19.action-token/main@5", "active_from": later,
		},
		"k18.update": {"phase": "started", "from": "1.0.0", "to": "1.1.0"},
	} {
		if _, err := made.hear(kind, data); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
	if len(made.taken)+len(made.restored) > 0 {
		t.Errorf("ended %+v, restored %v", made.taken, made.restored)
	}
}

func TestARestoreBeginsAnEpochAtItsStep(t *testing.T) {
	// The ledger is in doubt after a restore, and exactly then K19 has to act.
	made := &kept{t: t, doubt: errors.New("not compared")}
	var wanted []wire.ID
	for _, step := range []string{
		"started", "destruction_list_applied", "tokens_revoked", "chain_checked", "completed",
	} {
		id, err := made.hear("k18.restore", map[string]any{"backup": "nightly", "step": step})
		if err != nil {
			t.Errorf("%s: %v", step, err)
		}
		if step == "destruction_list_applied" {
			wanted = append(wanted, id)
		}
	}
	if !slices.Equal(made.restored, wanted) || len(made.taken) > 0 {
		t.Errorf("restored for %v instead of %v, ended %+v", made.restored, wanted, made.taken)
	}
}

func TestAnEventThatCannotBeHandledComesAgain(t *testing.T) {
	missing := errors.New("no database")
	closed := map[string]any{"plan": wire.NewID(), "state": "closed", "evidence": proof}
	restored := map[string]any{"backup": "nightly", "step": "destruction_list_applied"}
	made := &kept{t: t, fault: missing}
	for kind, data := range map[string]map[string]any{"k02.task-plan.closed": closed, "k18.restore": restored} {
		if _, err := made.hear(kind, data); !errors.Is(err, missing) {
			t.Errorf("%s: %v", kind, err)
		}
	}
	made = &kept{t: t, doubt: missing}
	if _, err := made.hear("k02.task-plan.closed", closed); !errors.Is(err, missing) || len(made.taken) > 0 {
		t.Errorf("before the ledger is compared: %v, ended %+v", err, made.taken)
	}
}
