// Beginning, reading and stopping runs.

package runs

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/grading"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// Runs applies the rules.
type Runs struct {
	Neighbours
	drafts  *drafts.Drafts
	gate    *entries.Gate
	records Records
	// judges are the models that may judge, the preferred one first.
	judges []string
}

// New returns the runs of an installation. The judges are the models that may judge, the preferred one first.
func New(of *drafts.Drafts, gate *entries.Gate, records Records, with Neighbours, judges []string) *Runs {
	return &Runs{Neighbours: with, drafts: of, gate: gate, records: records, judges: judges}
}

// judgeOf returns the judge for an agent with these models, or nothing. No model judges what it may have written.
func (r *Runs) judgeOf(models []string) string {
	for _, judge := range r.judges {
		if !slices.Contains(models, judge) {
			return judge
		}
	}
	return ""
}

// Wanted is what somebody wants to test (TestRunNew in the contract).
type Wanted struct {
	Reason Reason `json:"reason"`
	// Cases are those that somebody wants to try out; none means all.
	Cases []string `json:"cases"`
}

// Start begins a run of a draft as it is now. The first test begins with it: when K06 fails to take it, there
// is no run.
func (r *Runs) Start(
	ctx context.Context, book Book, by entries.Person, draft wire.ID, wanted Wanted,
) (Run, error) {
	ready, err := r.drafts.Ready(ctx, book, draft)
	if err != nil {
		return Run{}, err
	}
	if missing := ready.Coverage.Missing; wanted.Reason == Publish && len(missing) > 0 {
		return Run{}, refusal.New(refusal.IncompleteSuite, suites.InWords(missing))
	}
	plan := r.plan(ready)
	plan.Only = wanted.Cases
	for _, id := range wanted.Cases {
		if plan.Shown(id) == nil {
			return Run{}, refusal.New(refusal.InvalidRequest, "cases: the test set has no case "+id)
		}
	}
	return r.begin(ctx, book, Run{
		ID: wire.NewID(), Entry: ready.Entry, Draft: ready.ID, Subject: string(ready.StateHash),
		Reason: wanted.Reason, State: Running, ManifestHash: ready.ManifestHash, Started: wire.Now(),
		StartedBy: by.ID, Plan: plan,
	})
}

// Incident is why an admitted version is tested again.
type Incident struct {
	ID           wire.ID
	Revalidation wire.ID
	Version      string
}

// Retest begins a run of an admitted version: with the test set that it was tested with, and with the cases of all
// incidents of the agent.
func (r *Runs) Retest(
	ctx context.Context, book Book, by entries.Person, entry entries.Entry, because Incident,
) (Run, error) {
	ready, err := r.drafts.Version(ctx, book, entry, because.Version)
	if err != nil {
		return Run{}, err
	}
	plan := r.plan(ready)
	plan.Version = because.Version
	return r.begin(ctx, book, Run{
		ID: wire.NewID(), Entry: entry.ID, Revalidation: because.Revalidation, Incident: because.ID,
		Subject: string(entry.ID) + "@" + because.Version, Reason: Revalidation, State: Running,
		ManifestHash: ready.ManifestHash, Started: wire.Now(), StartedBy: by.ID, Plan: plan,
	})
}

// plan returns what a run tests that leaves out no case.
func (r *Runs) plan(ready drafts.Ready) Plan {
	return Plan{
		Manifest: ready.Manifest, Purpose: ready.Purpose, Models: ready.Definition.Models,
		Autonomy: ready.Definition.Autonomy, Suite: ready.Suite, Added: ready.Added,
		Tools: ready.Tools, Template: ready.Template, Judge: r.judgeOf(ready.Definition.Models),
		Shares: ready.Coverage.Shares, Warnings: ready.Coverage.Warnings,
	}
}

// begin adds a run and lets its first test begin, if there is room for it.
func (r *Runs) begin(ctx context.Context, book Book, run Run) (Run, error) {
	hash, err := run.Plan.hash()
	if err != nil {
		return Run{}, err
	}
	tests := run.tests()
	run.SuiteHash, run.Progress.Of = hash, len(tests)
	if run.Plan.FailedBefore, err = book.FailedBefore(ctx, run); err != nil {
		return Run{}, err
	}
	if err := book.AddRun(ctx, run, tests); err != nil {
		return Run{}, err
	}
	room, err := book.Room(ctx)
	if err != nil || !room {
		return run, err
	}
	session, err := r.Runtime.Start(ctx, tests[0].ID, run.Plan.order(tests[0]))
	if errors.Is(err, ErrFull) {
		return run, nil
	}
	if err != nil {
		return Run{}, err
	}
	return run, book.SaveTest(ctx, tests[0].runs(session))
}

// Run returns a run to a person who may read its entry.
func (r *Runs) Run(ctx context.Context, id wire.ID) (Run, error) {
	run, err := r.records.Run(ctx, id)
	if err != nil {
		return Run{}, err
	}
	if run == nil {
		return Run{}, refusal.Unknown()
	}
	if _, err := r.gate.Readable(ctx, run.Entry); err != nil {
		return Run{}, err
	}
	return *run, nil
}

// List returns a page of the runs of a draft, newest first.
func (r *Runs) List(ctx context.Context, draft, before wire.ID, limit int) ([]Run, error) {
	if _, err := r.drafts.Draft(ctx, draft); err != nil {
		return nil, err
	}
	return r.records.Runs(ctx, draft, before, limit)
}

// Stop ends a run without a verdict.
func (r *Runs) Stop(ctx context.Context, book Book, id wire.ID) (Run, error) {
	run, err := r.managed(ctx, book, id)
	if err != nil {
		return Run{}, err
	}
	if run.State != Running && run.State != Review {
		return Run{}, refusal.New(refusal.WrongState, "the test run has ended")
	}
	stopped := run.aborted("")
	return stopped, book.SaveRun(ctx, stopped)
}

// managed returns a run for a change by a person who may manage its entry.
func (r *Runs) managed(ctx context.Context, book Book, id wire.ID) (Run, error) {
	run, err := book.Run(ctx, id)
	if err != nil {
		return Run{}, err
	}
	if run == nil {
		return Run{}, refusal.Unknown()
	}
	_, err = r.gate.Managed(ctx, run.Entry)
	return *run, err
}

// CaseDetail is what an agent did in one case (CaseDetail in the contract).
type CaseDetail struct {
	Case suites.Case `json:"case"`
	// Result is empty as long as tests of the case run.
	Result CaseResult   `json:"result,omitzero"`
	Review *Decided     `json:"review,omitzero"`
	Tests  []TestDetail `json:"tests"`
}

// TestDetail is one test with everything that is known about it.
type TestDetail struct {
	Number     int               `json:"number"`
	State      TestState         `json:"state"`
	Result     grading.Result    `json:"result,omitzero"`
	Reason     string            `json:"reason,omitzero"`
	Checks     []grading.Checked `json:"checks,omitzero"`
	Transcript jsontext.Value    `json:"transcript,omitzero"`
}

// Case returns the tests of a case to a person who may read the entry of the run.
func (r *Runs) Case(ctx context.Context, id wire.ID, about string) (CaseDetail, error) {
	run, err := r.Run(ctx, id)
	if err != nil {
		return CaseDetail{}, err
	}
	tested := run.Plan.Shown(about)
	if tested == nil {
		return CaseDetail{}, refusal.Unknown()
	}
	tests, err := r.records.TestsOf(ctx, id, about)
	if err != nil {
		return CaseDetail{}, err
	}
	made := CaseDetail{Case: *tested, Tests: make([]TestDetail, len(tests))}
	for index, test := range tests {
		one := TestDetail{Number: test.Number, State: test.State}
		if found := test.Finding; test.State == Ended {
			one.Result, one.Reason, one.Checks = found.Result, found.Reason, found.Checks
			one.Transcript = test.Transcript
		}
		made.Tests[index] = one
	}
	if run.Report != nil {
		reported := run.Report.about(about)
		made.Result, made.Review = reported.Result, reported.Review
	} else if !slices.ContainsFunc(tests, func(test Test) bool { return test.State != Ended }) {
		made.Result = resultOf(*tested, tests)
	}
	return made, nil
}
