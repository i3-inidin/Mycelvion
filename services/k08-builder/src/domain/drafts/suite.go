// The test set of a draft (K08 LLD 3).

package drafts

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/definition"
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
	// The definition can still change, so the cases of every agent count here.
	added := suites.Baseline(definition.Definition{PeopleRelated: true})
	if err := suites.Verify(slices.Concat(added, suite.Cases)); err != nil {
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
	// Added are the cases of K08.
	Added    []suites.Case
	Coverage suites.Coverage
}

// Ready returns a draft for a test run, as it is now. K04 has to take its definition.
func (d *Drafts) Ready(ctx context.Context, book Book, id wire.ID) (Ready, error) {
	draft, err := d.Unpublished(ctx, book, id)
	if err != nil {
		return Ready{}, err
	}
	defined, err := definition.Read(draft.Manifest)
	if err != nil {
		return Ready{}, err
	}
	curated, err := d.registry.Curated(ctx, draft.Area, defined.KnowledgeSpaces)
	if err != nil {
		return Ready{}, err
	}
	return Ready{
		Draft: draft, Definition: defined, Added: suites.Baseline(defined),
		Coverage: suites.Cover(defined, draft.Suite.Cases, curated),
	}, nil
}

// stateOf says what the test set of a draft has and lacks.
func (d *Drafts) stateOf(ctx context.Context, draft Draft) (SuiteState, error) {
	defined := definition.Known(draft.Manifest)
	curated, err := d.registry.Curated(ctx, draft.Area, defined.KnowledgeSpaces)
	if err != nil {
		return SuiteState{}, err
	}
	covered := suites.Cover(defined, draft.Suite.Cases, curated)
	return SuiteState{
		Revision: draft.Revision, Suite: draft.Suite, Added: suites.Baseline(defined),
		Missing: covered.Missing, Warnings: covered.Warnings,
	}, nil
}
