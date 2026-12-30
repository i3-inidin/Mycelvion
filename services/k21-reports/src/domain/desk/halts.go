// Halts that a rule asks for (K21 LLD 2). K14 orders them; nothing here says that something is halted
// before K14 has said so.

package desk

import (
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// OrderHalt orders a halt at K14, for the consequence with the ID of the work.
const OrderHalt Duty = "halts"

// keyKept is the time for which K14 knows the key of an order (K14 LLD 3.2). Later a repeat could become a
// second halt.
const keyKept = 24 * time.Hour

// haltPauses are the times until an order is repeated that K14 has not answered. They stay short: as soon
// as K14 is back, the platform goes on, and what has to be halted with it.
var haltPauses = []time.Duration{time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second}

// Order is what K14 has to halt, and why.
type Order struct {
	// Key makes a repeat the same halt.
	Key      wire.ID
	Scope    signals.Part
	Target   string
	Incident wire.ID
	Rule     string
}

// Ordered is the answer of K14 to an order.
type Ordered struct {
	Halt wire.ID
	// Over says that somebody has released the halt already; only the answer to a repeat can say that.
	Over bool
}

// Brake is K14.
type Brake interface {
	// Halt orders a halt. The error is a NotTaken when K14 did not take the order.
	Halt(ctx context.Context, order Order) (Ordered, error)
}

// NotTaken is the error of an order that another component has not taken.
type NotTaken struct {
	// Code is that of the error.
	Code string
	// Final says that the answer was no, so a person decides. Otherwise there was no answer.
	Final bool
	Cause error
}

// Error implements error.
func (n *NotTaken) Error() string { return n.Code + ": " + n.Cause.Error() }

// Unwrap returns the cause.
func (n *NotTaken) Unwrap() error { return n.Cause }

// orderHalt orders a halt. The incident is held only after the answer, so that signals do not wait for
// K14. An order that K14 does not answer is an incident of its own at once, and is repeated.
func (d *Duties) orderHalt(ctx context.Context, ledger Ledger, work Work) (Result, error) {
	incident, err := ledger.Behind(ctx, work.About)
	if err != nil || incident == nil {
		return Result{}, err
	}
	halt, _ := incident.Consequence(func(each incidents.Taken) bool { return each.ID == work.About })
	switch {
	case halt.State != incidents.Requested:
		return Result{}, nil
	case incident.State == incidents.Closed:
		halt.State = incidents.Failed
		return Result{}, progress(ctx, ledger, incident.ID, halt)
	case time.Since(halt.Created.Time) >= keyKept:
		halt.State = incidents.Failed
		return Result{}, d.fail(ctx, ledger, *incident, halt)
	}
	ordered, err := d.brake.Halt(ctx, Order{
		Key: halt.ID, Scope: halt.Scope, Target: halt.Target, Incident: incident.ID, Rule: halt.Rule,
	})
	halt.Attempts++
	refused, notTaken := errors.AsType[*NotTaken](err)
	switch {
	case err == nil:
		halt.State, halt.Halt, halt.Code = incidents.Done, ordered.Halt, ""
		if ordered.Over {
			halt.State = incidents.Ended
		}
		return Result{}, progress(ctx, ledger, incident.ID, halt)
	case !notTaken:
		return Result{}, err
	case refused.Final:
		halt.State, halt.Code = incidents.Failed, refused.Code
		return Result{}, d.fail(ctx, ledger, *incident, halt)
	}
	halt.Code = refused.Code
	again := Result{Again: pause(haltPauses, work), Reason: err}
	if halt.Attempts > 1 {
		return again, ledger.Keep(ctx, incident.ID, halt)
	}
	return again, d.fail(ctx, ledger, *incident, halt)
}

// fail keeps a consequence that could not be carried out and makes an incident of that.
func (d *Duties) fail(
	ctx context.Context, ledger Ledger, incident incidents.Incident, taken incidents.Taken,
) error {
	failure := d.intake.file(ctx, incident.Failure(taken, time.Now()))
	if err := progress(ctx, ledger, incident.ID, taken); err != nil {
		return err
	}
	_, err := d.intake.take(ctx, ledger, failure.signal, failure.known)
	return err
}

// progress keeps how a consequence has gone on.
func progress(ctx context.Context, ledger Ledger, incident wire.ID, taken incidents.Taken) error {
	held, err := ledger.Hold(ctx, incident)
	if err != nil || held == nil {
		return err
	}
	next, changes := held.With(taken, time.Now())
	return ledger.Change(ctx, next, changes)
}

// Halted notes what K14 tells about a halt: it is in force again, or somebody has released it. Halts that
// do not follow from an incident are no matter of K21.
func (i *Intake) Halted(ctx context.Context, halt wire.ID, inForce bool) error {
	state := incidents.Ended
	if inForce {
		state = incidents.Done
	}
	return i.keeper.Within(ctx, func(ledger Ledger) error {
		incident, err := ledger.BehindHalt(ctx, halt)
		if err != nil || incident == nil {
			return err
		}
		taken, _ := incident.Consequence(func(each incidents.Taken) bool { return each.Halt == halt })
		if taken.State == state {
			return nil
		}
		taken.State = state
		return progress(ctx, ledger, incident.ID, taken)
	})
}
