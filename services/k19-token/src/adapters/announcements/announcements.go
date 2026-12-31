// Package announcements hears from K02 and K18 what is over, and ends the tokens that depend on it
// (K19 LLD 5.1).
package announcements

import (
	"context"
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

var (
	//go:embed generated/k02.events.v1.json
	identityContract []byte
	//go:embed generated/k18.events.v1.json
	operationsContract []byte

	// Identity are the events of K02.
	Identity = contract.MustLoad(identityContract)
	// Operations are the events of K18.
	Operations = contract.MustLoad(operationsContract)

	// Followed are the subjects K19 follows; unit.json names the same.
	Followed = []transport.Follow{
		{Provider: Identity, Subject: "mycelvion.k02.delegations"},
		{Provider: Identity, Subject: "mycelvion.k02.runtimes"},
		{Provider: Identity, Subject: "mycelvion.k02.task-plans"},
		{Provider: Identity, Subject: "mycelvion.k02.revocations"},
		{Provider: Operations, Subject: "mycelvion.k18.keys"},
		{Provider: Operations, Subject: "mycelvion.k18.operations"},
	}
)

const (
	restore = "k18.restore"
	// ourTurn is the step of a restore after which K19 ends all tokens (K18 LLD 6.2).
	ourTurn = "destruction_list_applied"
)

// Ledger ends tokens; postgres.Ledger does.
type Ledger interface {
	Revoke(ctx context.Context, taken revocations.Revocation) (int, error)
}

// Keeper knows whether the ledger can be relied on; epochs.Keeper does.
type Keeper interface {
	Current() error
	// Restore begins a new epoch for the event of a restore.
	Restore(ctx context.Context, event wire.ID) error
}

// Listener ends the tokens that an event is about.
type Listener struct {
	ledger Ledger
	keeper Keeper
}

// New returns the listener for a ledger and its keeper.
func New(ledger Ledger, keeper Keeper) *Listener { return &Listener{ledger, keeper} }

// Attach follows the events as long as the unit runs.
func (l *Listener) Attach(bus *events.Bus) error {
	for _, each := range Followed {
		if err := bus.Follow(each.Provider, each.Subject, l.Hear); err != nil {
			return err
		}
	}
	return nil
}

// Hear does what an event asks for, in a run of its own. After an error the event comes again. A ledger
// that was not compared yet takes no revocation, because its number could hide that some are missing.
func (l *Listener) Hear(ctx context.Context, event events.Event) error {
	ending, matters := endings[event.Type]
	if !matters && event.Type != restore {
		return nil
	}
	var about data
	if err := event.Decode(&about); err != nil {
		return err
	}
	ctx, cancel := callctx.With(ctx, callctx.NewCall(revocations.Purpose))
	defer cancel()
	if event.Type == restore {
		if about.Step != ourTurn {
			return nil
		}
		return l.keeper.Restore(ctx, event.ID)
	}
	if err := l.keeper.Current(); err != nil {
		return err
	}
	over := ending(about)
	over.Event = event.ID
	_, err := l.ledger.Revoke(ctx, over)
	return err
}

// data is what the events say that matter here. Each has only some of it.
type data struct {
	Delegation string            `json:"delegation"`
	Runtime    string            `json:"runtime"`
	Plan       string            `json:"plan"`
	Kind       revocations.Scope `json:"kind"`
	ID         string            `json:"id"`
	Before     wire.Timestamp    `json:"revoked_before"`
	Key        string            `json:"key"`
	Step       string            `json:"step"`
}

// endings says which tokens an event ends, and why. An event that is not here ends none.
var endings = map[string]func(about data) revocations.Revocation{
	"k02.delegation.revoked": func(about data) revocations.Revocation {
		return forever(revocations.Delegation, about.Delegation, revocations.DelegationRevoked)
	},
	"k02.runtime.stopped": func(about data) revocations.Revocation {
		return forever(revocations.Runtime, about.Runtime, revocations.RuntimeStopped)
	},
	"k02.task-plan.closed": func(about data) revocations.Revocation {
		return forever(revocations.Plan, about.Plan, revocations.PlanClosed)
	},
	"k02.revocation": func(about data) revocations.Revocation {
		return revocations.Revocation{
			Reach:  revocations.Reach{Scope: about.Kind, Target: about.ID},
			Reason: revocations.IdentityRevoked, Before: about.Before.Time,
		}
	},
	// No cut-off: K18 signs nothing with a locked key, and the lock can end.
	"k18.key.locked": func(about data) revocations.Revocation {
		return revocations.Revocation{
			Reach:  revocations.Reach{Scope: revocations.Key, Target: about.Key},
			Reason: revocations.KeyLocked,
		}
	},
}

// forever returns the revocation of something that never comes back. It also holds for an access token
// that was issued before and comes later.
func forever(scope revocations.Scope, target string, reason revocations.Reason) revocations.Revocation {
	return revocations.Revocation{
		Reach: revocations.Reach{Scope: scope, Target: target}, Reason: reason, Before: revocations.Forever,
	}
}
