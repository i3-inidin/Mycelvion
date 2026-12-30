// What becomes of a signal: it counts once, joins or opens an incident, and has the consequences that
// the rules say (K21 LLD 2).

package desk

import (
	"context"
	"errors"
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
	// Incident returns an incident as it is now, or nil. It can change until the change ends.
	Incident(ctx context.Context, id wire.ID) (*incidents.Incident, error)
	// Hold returns an incident, or nil, and keeps out everything else about its group like Lock.
	Hold(ctx context.Context, id wire.ID) (*incidents.Incident, error)
	// Save keeps a signal with its incident, as Change does.
	Save(ctx context.Context, step Step) error
	// Change keeps an incident. Everybody else hears of the changes, and they are proven.
	Change(ctx context.Context, incident incidents.Incident, changes []incidents.Change) error
	// Plan lets work be done at some time, unless it is planned already.
	Plan(ctx context.Context, duty Duty, about wire.ID, at time.Time) error
}

// Keeper lets a change of the ledger take effect completely or not at all.
type Keeper interface {
	Within(ctx context.Context, work func(ledger Ledger) error) error
}

// Directory knows who answers for an agent or a tool.
type Directory interface {
	// WhoAnswers returns them. That nobody does is an answer as well; an error means that K02 or K04
	// cannot say it now.
	WhoAnswers(ctx context.Context, part signals.Part, name string) (incidents.Answerable, error)
}

// Intake takes signals.
type Intake struct {
	keeper    Keeper
	directory Directory
	grouping  time.Duration
}

// NewIntake returns the intake. Grouping is the time after its last signal in which an incident takes
// further ones.
func NewIntake(keeper Keeper, directory Directory, grouping time.Duration) *Intake {
	return &Intake{keeper: keeper, directory: directory, grouping: grouping}
}

// about names what an incident is about. As an error it ends a change that has to know first who answers
// for it, because nobody is asked while a change holds back other signals.
type about struct {
	part signals.Part
	name string
}

// Error implements error.
func (a about) Error() string { return "who answers for the " + string(a.part) + " is not known yet" }

// answers has what K02 and K04 said for one signal.
type answers map[about]incidents.Answerable

// Take handles a signal. When it returns nil, the signal is kept and everything that follows from it is
// on its way; after an error nothing has happened, and the signal has to come again.
func (i *Intake) Take(ctx context.Context, signal signals.Signal) error {
	signal, known := signal.Readable(), answers{}
	for {
		err := i.keeper.Within(ctx, func(ledger Ledger) error { return i.take(ctx, ledger, signal, known) })
		missing, ask := errors.AsType[about](err)
		if !ask {
			return err
		}
		found, err := i.directory.WhoAnswers(ctx, missing.part, missing.name)
		if err != nil { // the incident opens all the same and says so; Duties asks again
			found = incidents.Answerable{Unknown: true}
		}
		known[missing] = found
	}
}

// take handles a signal inside of a change. A consequence that has failed at once is a signal as well.
func (i *Intake) take(ctx context.Context, ledger Ledger, signal signals.Signal, known answers) error {
	group := signal.Group()
	if err := ledger.Lock(ctx, group); err != nil {
		return err
	}
	before, err := ledger.Known(ctx, signal.ID)
	if err != nil || before {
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
		if current, err = begin(ctx, ledger, signal, known, now); err != nil {
			return err
		}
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
		if err := i.take(ctx, ledger, next.Failure(change.Taken, now), known); err != nil {
			return err
		}
	}
	return nil
}

// begin returns the incident that a signal opens.
func begin(
	ctx context.Context, ledger Ledger, signal signals.Signal, known answers, now time.Time,
) (*incidents.Incident, error) {
	part, name := signal.Kind.About(signal.Subject)
	found, asked := known[about{part, name}]
	if !asked {
		return nil, about{part, name}
	}
	begun := incidents.Begin(signal, found, now)
	if found.Unknown {
		return &begun, ledger.Plan(ctx, AskWho, begun.ID, now.Add(askPauses[0]))
	}
	return &begun, nil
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
