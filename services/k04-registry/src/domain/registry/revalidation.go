// Revalidation: an incident blocks an agent until K08 has tested it again and the responsible person has
// confirmed that (K04 LLD 3.2).

package registry

import (
	"context"
	"errors"
	"log/slog"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Retest is what K08 has found since an incident (revalidation in the contract).
type Retest struct {
	Run      wire.ID        `json:"test_run"`
	Result   string         `json:"result"`
	Reported wire.Timestamp `json:"reported"`
}

// Report says which agent K08 has tested again, and because of which incident.
type Report struct {
	Entry    wire.ID
	Number   Number
	Incident wire.ID
	Found    Retest
}

// block takes an agent out of use because of an incident until K08 has tested it again. One incident does
// that once, so an event that comes again changes nothing.
func block(ctx context.Context, book Book, found Admission, wanted StateChange) (Admission, error) {
	switch {
	case !found.runsHere():
		return Admission{}, refuse(InvalidRequest, "state: K08 tests only agents of the platform")
	case wanted.Incident == "":
		return Admission{}, refuse(InvalidRequest, "incident: K08 needs its cases")
	case found.State != Admitted && found.State != Revalidation:
		return Admission{}, refuse(WrongState, "the admission is "+string(found.State))
	}
	first, err := book.AddRevalidation(ctx, found.ID, wanted.Incident)
	if err != nil {
		return Admission{}, err
	}
	if !first {
		return Admission{}, refuse(WrongState, "the incident has led to a revalidation already")
	}
	blocked := found.becomes(Revalidation, wanted.Reason)
	blocked.Incident = wanted.Incident
	return book.SaveAdmission(ctx, Event(Revalidation), blocked)
}

// mayConfirm returns nil when a person may end a revalidation: the responsible person of the entry, with
// the run that K08 has reported as passed.
func (r *Registry) mayConfirm(ctx context.Context, by Person, blocked Admission, run wire.ID) error {
	if err := r.allowed(ctx, Manage, blocked.About, blocked.Area); err != nil {
		return err
	}
	switch {
	case by.ID != blocked.About.Responsible:
		return refuse(Denied, "the responsible person of the entry has to confirm")
	case blocked.Revalidation == nil || blocked.Revalidation.Result != passed:
		return refuse(StillBlocked, "K08 has not passed the agent since the incident")
	case blocked.Revalidation.Run != run:
		return refuse(StillBlocked, "revalidation_run: this is not the run that K08 has passed")
	}
	return nil
}

// Incidents does what other components ask for because of incidents. No person is behind that, so every
// step is a run of its own.
type Incidents struct {
	changes Changes
	log     *slog.Logger
}

// NewIncidents returns the steps for incidents.
func NewIncidents(changes Changes, log *slog.Logger) *Incidents {
	return &Incidents{changes: changes, log: log}
}

// Block has the agent of an entry tested again. When there is nothing to block, only the log says so. K21
// learns from the check that an agent is not admitted or runs outside the platform; for any other one it
// waits for the event of the block, and makes an incident of it when none comes (K21 LLD 2.2).
func (i *Incidents) Block(ctx context.Context, entry, incident wire.ID) error {
	return i.change(ctx, entry, incident, func(ctx context.Context, book Book, found Admission) error {
		_, err := block(ctx, book, found, StateChange{Reason: "an incident asks for new tests", Incident: incident})
		return err
	})
}

// Reported keeps what K08 has found about an agent, as long as the same incident blocks it.
func (i *Incidents) Reported(ctx context.Context, report Report) error {
	return i.change(ctx, report.Entry, report.Incident, func(
		ctx context.Context, book Book, found Admission,
	) error {
		if found.State != Revalidation || found.Number != report.Number || found.Incident != report.Incident {
			return refuse(WrongState, "nobody waits for these tests")
		}
		return book.SaveRevalidation(ctx, found.ID, found.Incident, report.Found)
	})
}

// change does something with the admission in force of an entry. What the rules refuse is over with that:
// the event would come again without end otherwise.
func (i *Incidents) change(
	ctx context.Context, entry, incident wire.ID,
	step func(ctx context.Context, book Book, found Admission) error,
) error {
	ctx, end := callctx.With(ctx, callctx.NewCall(purpose))
	defer end()
	return i.changes.Change(ctx, func(book Book) error {
		found, err := inForce(ctx, book, entry)
		if err == nil {
			err = step(ctx, book, found)
		}
		var refusal *Refusal
		if errors.As(err, &refusal) {
			i.log.Warn("an incident changes nothing here", "entry", string(entry), "incident", string(incident),
				"reason", refusal.Detail)
			return nil
		}
		return err
	})
}

// inForce returns the admission in force of an agent. There is one at most, because an agent belongs to
// one area.
func inForce(ctx context.Context, book Book, id wire.ID) (Admission, error) {
	entry, err := book.Entry(ctx, id)
	if err != nil {
		return Admission{}, err
	}
	if entry == nil {
		return Admission{}, unknown()
	}
	open, err := book.Open(ctx, id)
	if err != nil {
		return Admission{}, err
	}
	for _, found := range open {
		if found.inForce() {
			return found, nil
		}
	}
	return Admission{}, refuse(WrongState, "nothing is admitted")
}
