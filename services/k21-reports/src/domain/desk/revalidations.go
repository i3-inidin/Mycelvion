// Agents that have to pass their tests again (K21 LLD 2.2). K04 blocks them and lets them run again; K21
// asks for it, and looks whether it has happened.

package desk

import (
	"context"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/obligations"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
)

const (
	// AskBlock asks K04 to block an agent, as soon as K02 has said which entry of the registry it has.
	AskBlock Duty = "revalidations"
	// CheckBlock looks whether K04 has done it in time.
	CheckBlock Duty = "unconfirmed revalidations"
)

// The codes of revalidations that could not be carried out.
const (
	noEntry      = "k21.invalid.no_entry"
	notConfirmed = "k21.unavailable.not_confirmed"
)

// Admission is what K04 tells about the admission of an agent.
type Admission struct {
	Entry wire.ID
	// Blocked says that the agent has to pass its tests again, for this incident.
	Blocked  bool
	Incident wire.ID
	// Over says that it runs again, or that nobody lets it run any more.
	Over bool
}

// Revalidate sends the agent of an incident to its tests again, for a person who may handle the incident.
func (d *Desk) Revalidate(
	ctx context.Context, book Book, by Person, id wire.ID,
) (incidents.Incident, error) {
	current, err := d.managed(ctx, book, by, id)
	if err != nil {
		return incidents.Incident{}, err
	}
	if current.Agent == "" {
		return incidents.Incident{}, &Refusal{Reason: NoAgent, Detail: "the incident names no agent"}
	}
	next, change, allowed := current.Revalidate(time.Now())
	if !allowed {
		return incidents.Incident{}, &Refusal{
			Reason: WrongState, Detail: "the incident is " + string(current.State) + ", or it is asked for already",
		}
	}
	if err := d.intake.begin(ctx, book, next, change.Taken, nil); err != nil {
		return incidents.Incident{}, err
	}
	return book.Prove(ctx, next, change)
}

// askBlock asks K04 to block an agent: the event that does it needs the entry of the agent.
func (d *Duties) askBlock(ctx context.Context, ledger Ledger, work Work) (Result, error) {
	incident, block, err := requested(ctx, ledger, work)
	if err != nil || incident == nil || incident.State == incidents.Closed {
		return Result{}, err
	}
	entry, err := d.intake.directory.Entry(ctx, wire.Pseudonym(block.Target))
	if err != nil {
		return Result{Again: pause(askPauses, work), Reason: err}, nil
	}
	if entry == "" {
		block.State, block.Code = incidents.Failed, noEntry
		return Result{}, d.fail(ctx, ledger, *incident, block)
	}
	block.Entry = entry
	return Result{}, progress(ctx, ledger, incident.ID, block)
}

// checkBlock ends a revalidation that K04 has not confirmed: the agent may still run.
func (d *Duties) checkBlock(ctx context.Context, ledger Ledger, work Work) (Result, error) {
	incident, block, err := requested(ctx, ledger, work)
	if err != nil || incident == nil {
		return Result{}, err
	}
	block.State, block.Code = incidents.Failed, notConfirmed
	if incident.State == incidents.Closed {
		return Result{}, progress(ctx, ledger, incident.ID, block)
	}
	return Result{}, d.fail(ctx, ledger, *incident, block)
}

// requested returns the consequence that work is about with its incident, or nil when it is asked for no
// longer.
func requested(
	ctx context.Context, ledger Ledger, work Work,
) (*incidents.Incident, incidents.Taken, error) {
	incident, err := ledger.Behind(ctx, work.About)
	if err != nil || incident == nil {
		return nil, incidents.Taken{}, err
	}
	taken, _ := incident.Consequence(func(each incidents.Taken) bool { return each.ID == work.About })
	if taken.State != incidents.Requested {
		return nil, taken, nil
	}
	return incident, taken, nil
}

// Admitted notes what K04 tells about an agent that has to pass its tests again. Each incident is changed
// for itself, so that none waits for another.
func (i *Intake) Admitted(ctx context.Context, said Admission) error {
	var about []wire.ID
	state := incidents.Done
	switch {
	case said.Blocked && said.Incident != "":
		about = []wire.ID{said.Incident}
	case said.Over:
		state = incidents.Ended
		err := i.keeper.Within(ctx, func(ledger Ledger) (err error) {
			if err = ledger.Meet(ctx, obligations.ConfirmRevalidation, string(said.Entry)); err != nil {
				return err
			}
			about, err = ledger.Blocking(ctx, said.Entry)
			return err
		})
		if err != nil {
			return err
		}
	}
	for _, id := range about {
		err := i.keeper.Within(ctx, func(ledger Ledger) error {
			return blocked(ctx, ledger, id, said.Entry, state)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// blocked keeps that the revalidation of an incident is in force, or that it has ended. One that came too
// late is in force all the same.
func blocked(
	ctx context.Context, ledger Ledger, id, entry wire.ID, state incidents.Progress,
) error {
	held, err := ledger.Hold(ctx, id)
	if err != nil || held == nil {
		return err
	}
	from := []incidents.Progress{incidents.Requested, incidents.Failed}
	if state == incidents.Ended {
		from = []incidents.Progress{incidents.Done}
	}
	block, found := held.Consequence(func(each incidents.Taken) bool {
		return each.Consequence == rules.Revalidate && each.Entry == entry && slices.Contains(from, each.State)
	})
	if !found {
		return nil
	}
	block.State, block.Code = state, ""
	next, changes := held.With(block, time.Now())
	if next.State != incidents.Open {
		if err := ledger.Meet(ctx, obligations.AcknowledgeIncident, string(id)); err != nil {
			return err
		}
	}
	return ledger.Change(ctx, next, changes)
}
