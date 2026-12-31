// What people have to do until a day (K21 LLD 2.3): it is kept, somebody sees it, and it is met or missed.

package desk

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/obligations"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
)

// Remind looks on the day of an obligation whether it is met.
const Remind Duty = "obligations"

// Debts are the obligations in the ledger.
type Debts interface {
	// Owe keeps an obligation and plans Remind for its day. If there is an open one of the same kind and
	// reference, only the one with the earlier day stays.
	Owe(ctx context.Context, owed obligations.Obligation) error
	// Meet ends the open obligation of a kind and reference, if there is one.
	Meet(ctx context.Context, kind obligations.Kind, reference string) error
	// Miss marks an obligation that is still open, and reports whether it was.
	Miss(ctx context.Context, id wire.ID) (bool, error)
	// Obligation returns an obligation as it is now, or nil.
	Obligation(ctx context.Context, id wire.ID) (*obligations.Obligation, error)
	// OpenAbout returns the incidents about an agent that nobody has closed.
	OpenAbout(ctx context.Context, agent wire.Pseudonym) ([]wire.ID, error)
}

// Page chooses obligations for a list.
type Page struct {
	State obligations.State
	// Area is that of the person who reads; obligations about the platform have none and count as well.
	Area wire.Area
	// Due and After are the day and the ID of the last one before.
	Due   time.Time
	After wire.ID
	Limit int
}

// Obligations returns what a person may see of what has to be done, the most urgent first.
func (d *Desk) Obligations(
	ctx context.Context, by Person, state obligations.State, limit int,
) ([]obligations.Obligation, error) {
	page := Page{State: state, Area: by.Area, Limit: candidates}
	about := func(each obligations.Obligation) Matter { return by.matter(each.ID, each.Area, each.Owners) }
	next := func(last *obligations.Obligation) ([]obligations.Obligation, error) {
		if last != nil {
			page.Due, page.After = last.Due.Time, last.ID
		}
		return d.records.Obligations(ctx, page)
	}
	return visible(ctx, d.access, limit, about, next)
}

// remind makes a signal of an obligation that nobody has met.
func (d *Duties) remind(ctx context.Context, ledger Ledger, work Work) (Result, error) {
	owed, err := ledger.Obligation(ctx, work.About)
	if err != nil || owed == nil {
		return Result{}, err
	}
	late, err := ledger.Miss(ctx, owed.ID)
	if err != nil || !late {
		return Result{}, err
	}
	signal := owed.Late(time.Now())
	part, name := signal.Kind.About(signal.Subject)
	// Those who should have done it hear of it; nobody has to be asked for them.
	_, err = d.intake.take(ctx, ledger, signal, answers{
		{part, name}: incidents.Answerable{People: owed.Owners, Area: owed.Area},
	})
	return Result{}, err
}

// Met notes that somebody has done what had to be done.
func (i *Intake) Met(ctx context.Context, kind obligations.Kind, reference string) error {
	return i.keeper.Within(ctx, func(ledger Ledger) error { return ledger.Meet(ctx, kind, reference) })
}

// ReviewDue notes that people have to look whether a legal hold is still needed.
func (i *Intake) ReviewDue(ctx context.Context, hold wire.ID, area wire.Area, due time.Time) error {
	return i.keeper.Within(ctx, func(ledger Ledger) error {
		return ledger.Owe(ctx, i.times.Review(hold, area, due))
	})
}

// Reassigned notes that an agent has an owner and a responsible person again. They answer for its open
// incidents from now on, so K02 is asked again who they are.
func (i *Intake) Reassigned(ctx context.Context, agent wire.Pseudonym) error {
	return i.keeper.Within(ctx, func(ledger Ledger) error {
		if err := ledger.Meet(ctx, obligations.ReassignAgent, string(agent)); err != nil {
			return err
		}
		open, err := ledger.OpenAbout(ctx, agent)
		if err != nil {
			return err
		}
		for _, id := range open {
			if err := ledger.Plan(ctx, AskWho, id, time.Now()); err != nil {
				return err
			}
		}
		return nil
	})
}

// Passed notes that the agent of an incident has passed its tests. The responsible person has to let it
// run again.
func (i *Intake) Passed(ctx context.Context, incident, entry wire.ID, passed time.Time) error {
	return i.keeper.Within(ctx, func(ledger Ledger) error {
		held, err := ledger.Hold(ctx, incident)
		if err != nil || held == nil {
			return err
		}
		_, blocked := held.Consequence(func(each incidents.Taken) bool {
			return each.Consequence == rules.Revalidate && each.Entry == entry && each.State == incidents.Done
		})
		if !blocked {
			return nil
		}
		return ledger.Owe(ctx, i.times.Confirm(*held, entry, passed))
	})
}
