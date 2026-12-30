// What becomes of a signal: it counts once, joins or opens an incident, and has the consequences that
// the rules say (K21 LLD 2).

package desk

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// Step is one signal with everything it brings about.
type Step struct {
	Incident incidents.Incident
	Signal   signals.Signal
	Outcome  rules.Outcome
	Changes  []incidents.Change
}

// Ledger is what K21 keeps, inside of the change for one signal.
type Ledger interface {
	// Lock keeps out every other signal of a group until the change has ended.
	Lock(ctx context.Context, group string) error
	// Known reports whether a signal has been taken before.
	Known(ctx context.Context, signal wire.ID) (bool, error)
	// RulesFor returns the rules in force for a kind of signals. It is an error when no rule at all is
	// in force yet.
	RulesFor(ctx context.Context, kind signals.Kind) ([]rules.InForce, error)
	// Earlier returns when signals of a group came since a time, the newest first and at most count.
	// Those of an incident that was a false positive do not count.
	Earlier(ctx context.Context, group string, since time.Time, count int) ([]time.Time, error)
	// Newest returns the newest incident of a group, or nil.
	Newest(ctx context.Context, group string) (*incidents.Incident, error)
	// Save keeps a signal with its incident. Everybody else hears of the changes, and they are proven.
	Save(ctx context.Context, step Step) error
}

// Keeper lets a change of the ledger take effect completely or not at all.
type Keeper interface {
	Within(ctx context.Context, work func(ledger Ledger) error) error
}

// Intake takes signals.
type Intake struct {
	keeper   Keeper
	grouping time.Duration
}

// NewIntake returns the intake. Grouping is the time after its last signal in which an incident takes
// further ones.
func NewIntake(keeper Keeper, grouping time.Duration) *Intake {
	return &Intake{keeper: keeper, grouping: grouping}
}

// Take handles a signal. When it returns nil, the signal is kept and everything that follows from it is
// on its way; after an error nothing has happened, and the signal has to come again.
func (i *Intake) Take(ctx context.Context, signal signals.Signal) error {
	return i.keeper.Within(ctx, func(ledger Ledger) error {
		return i.take(ctx, ledger, signal.Readable())
	})
}

// take handles a signal inside of a change. A consequence that has failed at once is a signal as well.
func (i *Intake) take(ctx context.Context, ledger Ledger, signal signals.Signal) error {
	group := signal.Group()
	if err := ledger.Lock(ctx, group); err != nil {
		return err
	}
	known, err := ledger.Known(ctx, signal.ID)
	if err != nil || known {
		return err
	}
	outcome, err := judge(ctx, ledger, signal)
	if err != nil {
		return err
	}
	current, err := ledger.Newest(ctx, group)
	if err != nil {
		return err
	}
	now := time.Now()
	if !current.Takes(signal, i.grouping) {
		begun := incidents.Begin(signal, incidents.Answerable{Area: signal.Area, Unknown: true}, now)
		current = &begun
	}
	next, changes := current.Take(signal, outcome, now)
	step := Step{Incident: next, Signal: signal, Outcome: outcome, Changes: changes}
	if err := ledger.Save(ctx, step); err != nil {
		return err
	}
	for _, change := range changes {
		if change.Taken.State != incidents.Failed {
			continue
		}
		if err := i.take(ctx, ledger, next.Failure(change.Taken, now)); err != nil {
			return err
		}
	}
	return nil
}

// judge returns what the rules say about a signal and those before it.
func judge(ctx context.Context, ledger Ledger, signal signals.Signal) (rules.Outcome, error) {
	inForce, err := ledger.RulesFor(ctx, signal.Kind)
	if err != nil {
		return rules.Outcome{}, err
	}
	var earlier []time.Time
	if count, window := rules.Reach(inForce); count > 0 {
		earlier, err = ledger.Earlier(ctx, signal.Group(), signal.Time.Add(-window), count)
		if err != nil {
			return rules.Outcome{}, err
		}
	}
	return rules.Apply(inForce, signal.Time.Time, earlier), nil
}
