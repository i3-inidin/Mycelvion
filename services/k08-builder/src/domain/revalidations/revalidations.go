// Following K04, and reading what waits for whom.

package revalidations

import (
	"context"
	"log/slog"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// What K04 says about admissions, as far as it counts here (k04.events.v1).
const (
	// agent is the only kind of entry that K08 tests.
	agent = "agent"
	// blocked is the state of an admission until its agent has been tested again.
	blocked = "revalidation"
)

// Admission is one of K04 after a change.
type Admission struct {
	ID       wire.ID `json:"admission"`
	Entry    wire.ID `json:"entry"`
	Kind     string  `json:"kind"`
	Version  string  `json:"version"`
	State    string  `json:"state"`
	Incident wire.ID `json:"incident"`
}

// Incidents is K21, asked by K08 on its own account.
type Incidents interface {
	// Signals returns what components have noticed in an incident: nothing if K21 does not know the incident.
	Signals(ctx context.Context, incident wire.ID) ([]Signal, error)
}

// Filter says which revalidations somebody wants to see.
type Filter struct {
	// State is empty for every one.
	State State
	After wire.ID
	Limit int
}

// Records are the revalidations of the installation.
type Records interface {
	// Begin adds a revalidation, unless its incident has led to one for the same admission already.
	Begin(ctx context.Context, begun Revalidation) error
	// End ends what still waits for the tests of an admission, and the tests themselves.
	End(ctx context.Context, admission wire.ID) error
	// Revalidation returns nil when there is no such revalidation.
	Revalidation(ctx context.Context, id wire.ID) (*Revalidation, error)
	// Revalidations returns those of some entries, in the order of their beginning.
	Revalidations(ctx context.Context, of []wire.ID, wanted Filter) ([]Revalidation, error)
	// IncidentCases returns the cases that people have made of the incidents of an entry.
	IncidentCases(ctx context.Context, entry wire.ID) ([]suites.Case, error)
}

// Revalidations applies the rules.
type Revalidations struct {
	gate      *entries.Gate
	records   Records
	incidents Incidents
	tests     *runs.Runs
	log       *slog.Logger
}

// New returns the revalidations of an installation.
func New(
	gate *entries.Gate, records Records, incidents Incidents, tests *runs.Runs, log *slog.Logger,
) *Revalidations {
	return &Revalidations{gate: gate, records: records, incidents: incidents, tests: tests, log: log}
}

// Changed follows K04: a block begins a revalidation, and every other change of the admission ends what still waits
// for tests. No person is behind that.
func (r *Revalidations) Changed(ctx context.Context, now Admission) error {
	switch {
	case now.Kind != agent:
		return nil
	case now.State != blocked:
		return r.records.End(ctx, now.ID)
	case now.Incident == "":
		// The event would come again without end, and without an incident there is nothing to make a case of.
		r.log.Error("an agent is blocked without an incident, so nobody can test it again", "id", now.ID)
		return nil
	}
	return r.records.Begin(ctx, Revalidation{
		ID: wire.NewID(), Admission: now.ID, Entry: now.Entry, Version: now.Version, Incident: now.Incident,
		State: CasesPending, Begun: wire.Now(),
	})
}

// List returns a page of the revalidations of the agents that the person may read, of one agent or of all.
func (r *Revalidations) List(ctx context.Context, entry wire.ID, wanted Filter) ([]Revalidation, error) {
	agents, err := r.gate.Agents(ctx, entry)
	if err != nil {
		return nil, err
	}
	if len(agents) == 0 {
		return []Revalidation{}, nil
	}
	return r.records.Revalidations(ctx, agents, wanted)
}

// Detail returns a revalidation to a person who may read its agent. As long as it needs cases, K21 says what the
// incident was about.
func (r *Revalidations) Detail(ctx context.Context, id wire.ID) (Detail, error) {
	found, err := r.records.Revalidation(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	if found == nil {
		return Detail{}, refusal.Unknown()
	}
	if _, err := r.gate.Readable(ctx, found.Entry); err != nil {
		return Detail{}, err
	}
	cases, err := r.records.IncidentCases(ctx, found.Entry)
	if err != nil {
		return Detail{}, err
	}
	cases = slices.DeleteFunc(cases, func(each suites.Case) bool { return each.Incident != found.Incident })
	var signals []Signal
	if found.State == CasesPending {
		if signals, err = r.incidents.Signals(ctx, found.Incident); err != nil {
			return Detail{}, err
		}
	}
	return Detail{Revalidation: *found, Proposals: propose(signals), Cases: cases}, nil
}
