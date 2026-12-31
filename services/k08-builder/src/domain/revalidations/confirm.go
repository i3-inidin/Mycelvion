// Naming the cases of an incident, with which the tests begin.

package revalidations

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// Book is the revalidations inside of one change.
type Book interface {
	runs.Book
	// Revalidation returns one that nobody else can change before this change has ended, or nil.
	Revalidation(ctx context.Context, id wire.ID) (*Revalidation, error)
	// Earlier reports whether one that began before for the same admission still needs cases.
	Earlier(ctx context.Context, than Revalidation) (bool, error)
	// SaveIncidentCases replaces the cases of the incident.
	SaveIncidentCases(ctx context.Context, of Revalidation, cases []suites.Case) error
	// SaveTests keeps which run tests the agent for a revalidation.
	SaveTests(ctx context.Context, id, run wire.ID) error
}

// waits says why a revalidation does not wait for cases.
var waits = map[State]string{
	Running: "the tests have begun already",
	Passed:  "the agent has passed its tests",
	Failed:  "the agent has failed its tests; only a new version helps",
	Ended:   "the registry does not wait for the tests any more",
}

// Confirm keeps the cases that the responsible person has made of the incident, and tests the version with them.
// When the first test does not begin, nothing of this takes effect.
func (r *Revalidations) Confirm(
	ctx context.Context, book Book, by entries.Person, id wire.ID, named []suites.Case,
) (Revalidation, error) {
	found, err := book.Revalidation(ctx, id)
	if err != nil {
		return Revalidation{}, err
	}
	if found == nil {
		return Revalidation{}, refusal.Unknown()
	}
	entry, err := r.gate.Answered(ctx, found.Entry, by)
	if err != nil {
		return Revalidation{}, err
	}
	if err := next(ctx, book, *found); err != nil {
		return Revalidation{}, err
	}
	cases, err := suites.OfIncident(named, found.Incident)
	if err != nil {
		return Revalidation{}, err
	}
	if err := book.SaveIncidentCases(ctx, *found, cases); err != nil {
		return Revalidation{}, err
	}
	run, err := r.tests.Retest(ctx, book, by, entry, runs.Incident{
		ID: found.Incident, Revalidation: found.ID, Version: found.Version,
	})
	if err != nil {
		return Revalidation{}, err
	}
	found.State, found.Run = Running, run.ID
	return *found, book.SaveTests(ctx, found.ID, run.ID)
}

// next refuses a revalidation that does not wait for cases, or not yet. K04 waits for the tests after the last
// incident only, and those have to include the cases of every incident before.
func next(ctx context.Context, book Book, found Revalidation) error {
	if found.State != CasesPending {
		return refusal.New(refusal.WrongState, waits[found.State])
	}
	earlier, err := book.Earlier(ctx, found)
	if err != nil {
		return err
	}
	if earlier {
		return refusal.New(refusal.WrongState, "an earlier incident of the agent needs its cases first")
	}
	return nil
}
