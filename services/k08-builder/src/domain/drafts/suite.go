// The test set of a draft (K08 LLD 3).

package drafts

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// SuiteState is a test set with the cases that K08 adds, and with what a complete one still lacks
// (SuiteState in the contract).
type SuiteState struct {
	Revision int           `json:"revision"`
	Suite    suites.Suite  `json:"suite"`
	Added    []suites.Case `json:"added"`
	Hidden   int           `json:"hidden"`
	Missing  []suites.Gap  `json:"missing"`
	Warnings []suites.Gap  `json:"warnings"`
}

// Suite returns the test set of a draft to a person who may read its entry.
func (d *Drafts) Suite(ctx context.Context, id wire.ID) (SuiteState, error) {
	draft, err := d.readable(ctx, id)
	if err != nil {
		return SuiteState{}, err
	}
	return d.stateOf(ctx, draft)
}

// ChangeSuite replaces the test set of a draft.
func (d *Drafts) ChangeSuite(
	ctx context.Context, book Book, id wire.ID, revision int, suite suites.Suite,
) (SuiteState, error) {
	draft, err := d.changeable(ctx, book, id, revision)
	if err != nil {
		return SuiteState{}, err
	}
	incidents, err := d.records.IncidentCases(ctx, draft.Entry)
	if err != nil {
		return SuiteState{}, err
	}
	// The definition can still change, so the cases of every agent count here.
	added := suites.Baseline(definition.Definition{PeopleRelated: true})
	if err := suites.Verify(slices.Concat(added, incidents, suite.Cases)); err != nil {
		return SuiteState{}, err
	}
	changed, err := draft.with(draft.Manifest, suite)
	if err != nil {
		return SuiteState{}, err
	}
	if err := book.SaveDraft(ctx, changed); err != nil {
		return SuiteState{}, err
	}
	return d.stateOf(ctx, changed)
}

// Ready is a draft that can be tested, with everything that a test run needs to know about it.
type Ready struct {
	Draft
	Definition definition.Definition
	// Purpose is that of the entry, under which the agent works.
	Purpose string
	// Added are the cases of K08 and those of the incidents of the agent.
	Added    []suites.Case
	Coverage suites.Coverage
}

// Ready returns a draft for a test run, as it is now. K04 has to take its definition.
func (d *Drafts) Ready(ctx context.Context, book Book, id wire.ID) (Ready, error) {
	draft, entry, err := d.unpublished(ctx, book, id)
	if err != nil {
		return Ready{}, err
	}
	return d.ready(ctx, book, draft, entry.Purpose)
}

// Version returns a version of an agent for new tests, with the test set that it was tested with. It is like a draft
// that nobody has begun.
func (d *Drafts) Version(ctx context.Context, book Book, entry entries.Entry, number string) (Ready, error) {
	manifest, tests, err := d.ofVersion(ctx, entry.ID, number)
	if err != nil {
		return Ready{}, err
	}
	made, err := newDraft(entry, tests.Template).with(manifest, tests.Suite)
	if err != nil {
		return Ready{}, err
	}
	return d.ready(ctx, book, made, entry.Purpose)
}

// ready returns a draft for a test run. An incident can have a case since that has the same ID as one of the author.
func (d *Drafts) ready(ctx context.Context, book Book, draft Draft, purpose string) (Ready, error) {
	defined, err := definition.Read(draft.Manifest)
	if err != nil {
		return Ready{}, err
	}
	curated, err := d.registry.Curated(ctx, draft.Area, defined.KnowledgeSpaces)
	if err != nil {
		return Ready{}, err
	}
	incidents, err := book.IncidentCases(ctx, draft.Entry)
	if err != nil {
		return Ready{}, err
	}
	added := slices.Concat(suites.Baseline(defined), incidents)
	if err := suites.Verify(slices.Concat(added, draft.Suite.Cases)); err != nil {
		return Ready{}, err
	}
	return Ready{
		Draft: draft, Definition: defined, Purpose: purpose, Added: added,
		Coverage: suites.Cover(defined, slices.Concat(draft.Suite.Cases, incidents), curated),
	}, nil
}

// stateOf says what the test set of a draft has and lacks.
func (d *Drafts) stateOf(ctx context.Context, draft Draft) (SuiteState, error) {
	defined := definition.Known(draft.Manifest)
	curated, err := d.registry.Curated(ctx, draft.Area, defined.KnowledgeSpaces)
	if err != nil {
		return SuiteState{}, err
	}
	incidents, err := d.records.IncidentCases(ctx, draft.Entry)
	if err != nil {
		return SuiteState{}, err
	}
	covered := suites.Cover(defined, slices.Concat(draft.Suite.Cases, incidents), curated)
	return SuiteState{
		Revision: draft.Revision, Suite: draft.Suite, Added: slices.Concat(suites.Baseline(defined), incidents),
		Missing: covered.Missing, Warnings: covered.Warnings,
	}, nil
}
