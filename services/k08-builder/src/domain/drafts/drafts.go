// Beginning, reading, changing and deleting drafts.

package drafts

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// external is the origin of an AI client that runs outside the platform. Nobody can test it here.
const external = "external"

// nothing is the definition of a draft that begins empty.
var nothing = jsontext.Value("{}")

// Registry is K04, asked for the person behind the call.
type Registry interface {
	// Register adds the entry of a new agent. The same key is the same entry, also after a request that
	// broke off.
	Register(ctx context.Context, key string, wanted Agent) (entries.Entry, error)
	// Version returns nil when the entry has no such version.
	Version(ctx context.Context, entry wire.ID, number string) (*Version, error)
	// Curated returns those of the knowledge spaces of an area into which only chosen people write. K08 asks
	// that on its own account.
	Curated(ctx context.Context, area wire.Area, spaces []string) ([]string, error)
}

// Records are the drafts for reading.
type Records interface {
	// Draft returns nil when there is no such draft.
	Draft(ctx context.Context, id wire.ID) (*Draft, error)
	// Drafts returns drafts of some entries after one of them, in the order in which they were begun.
	Drafts(ctx context.Context, of []wire.ID, after wire.ID, limit int) ([]Summary, error)
	// Tested returns what a test run of an entry has tested, or nil when the entry has no such run.
	Tested(ctx context.Context, entry, run wire.ID) (*Tested, error)
	// IncidentCases returns the cases that people have made of the incidents of an entry.
	IncidentCases(ctx context.Context, entry wire.ID) ([]suites.Case, error)
}

// Book is the drafts inside of one change.
type Book interface {
	// Draft returns a draft that nobody else can change before this change has ended, or nil.
	Draft(ctx context.Context, id wire.ID) (*Draft, error)
	SaveDraft(ctx context.Context, draft Draft) error
	// InTest reports whether a test run of the draft has not ended.
	InTest(ctx context.Context, draft wire.ID) (bool, error)
	// DeleteDraft removes a draft with its test runs.
	DeleteDraft(ctx context.Context, id wire.ID) error
	// IncidentCases returns those of Records, with what this change has added.
	IncidentCases(ctx context.Context, entry wire.ID) ([]suites.Case, error)
}

// Drafts applies the rules.
type Drafts struct {
	gate     *entries.Gate
	registry Registry
	records  Records
}

// NewDrafts returns the drafts of an installation.
func NewDrafts(gate *entries.Gate, registry Registry, records Records) *Drafts {
	return &Drafts{gate: gate, registry: registry, records: records}
}

// Create begins a draft. The key is that of the request: when it comes again, a new agent is not registered
// a second time.
func (d *Drafts) Create(ctx context.Context, book Book, by entries.Person, key string, wanted New) (Shown, error) {
	if wanted.Template != "" {
		return Shown{}, refusal.New(refusal.NotBuilt, "there are no templates yet")
	}
	entry, err := d.entryFor(ctx, by, key, wanted)
	if err != nil {
		return Shown{}, err
	}
	manifest, tests, err := d.content(ctx, entry.ID, wanted)
	if err != nil {
		return Shown{}, err
	}
	draft, err := newDraft(entry, tests.Template).with(manifest, tests.Suite)
	if err != nil {
		return Shown{}, err
	}
	return draft.shown(), book.SaveDraft(ctx, draft)
}

// entryFor returns the entry of a new draft. That of a new agent is registered first.
func (d *Drafts) entryFor(ctx context.Context, by entries.Person, key string, wanted New) (entries.Entry, error) {
	if wanted.Agent == nil {
		return d.gate.Buildable(ctx, wanted.Entry)
	}
	if by.Area == "" {
		return entries.Entry{}, refusal.New(refusal.InvalidRequest, "agent: the person works in no area")
	}
	agent := *wanted.Agent
	agent.Owner, agent.Area = cmp.Or(agent.Owner, by.ID), by.Area
	return d.registry.Register(ctx, key, agent)
}

// content returns the definition and the tests with which a draft begins: those of a version, or empty ones.
func (d *Drafts) content(ctx context.Context, entry wire.ID, wanted New) (jsontext.Value, Tested, error) {
	untested := Tested{Template: wanted.Template, Suite: suites.Empty()}
	if wanted.Version == "" {
		return nothing, untested, nil
	}
	version, err := d.registry.Version(ctx, entry, wanted.Version)
	switch {
	case err != nil:
		return nil, Tested{}, err
	case version == nil:
		return nil, Tested{}, refusal.New(refusal.InvalidRequest, "version: the agent has none with this number")
	case version.Origin == external:
		return nil, Tested{}, refusal.New(refusal.InvalidRequest,
			"version: that of an AI client outside of the platform")
	case version.TestRun == "":
		return version.Manifest, untested, nil
	}
	tested, err := d.records.Tested(ctx, entry, version.TestRun)
	switch {
	case err != nil:
		return nil, Tested{}, err
	case tested == nil:
		// Without its tests the draft would look as if the version had none.
		return nil, Tested{}, refusal.New(refusal.InvalidRequest, "version: nobody knows its test run")
	}
	return version.Manifest, *tested, nil
}

// Draft returns a draft to a person who may read its entry.
func (d *Drafts) Draft(ctx context.Context, id wire.ID) (Shown, error) {
	draft, err := d.readable(ctx, id)
	if err != nil {
		return Shown{}, err
	}
	return draft.shown(), nil
}

// readable returns a draft that the person behind the call may read.
func (d *Drafts) readable(ctx context.Context, id wire.ID) (Draft, error) {
	draft, err := d.records.Draft(ctx, id)
	if err != nil {
		return Draft{}, err
	}
	if draft == nil {
		return Draft{}, refusal.Unknown()
	}
	_, err = d.gate.Readable(ctx, draft.Entry)
	return *draft, err
}

// List returns a page of the drafts whose entries the person may read, of one entry or of all.
func (d *Drafts) List(ctx context.Context, entry, after wire.ID, limit int) ([]Summary, error) {
	agents, err := d.gate.Agents(ctx, entry)
	if err != nil {
		return nil, err
	}
	if len(agents) == 0 {
		return []Summary{}, nil
	}
	return d.records.Drafts(ctx, agents, after, limit)
}

// Change replaces the definition of a draft.
func (d *Drafts) Change(
	ctx context.Context, book Book, id wire.ID, revision int, manifest jsontext.Value,
) (Shown, error) {
	draft, err := d.changeable(ctx, book, id, revision)
	if err != nil {
		return Shown{}, err
	}
	changed, err := draft.with(manifest, draft.Suite)
	if err != nil {
		return Shown{}, err
	}
	return changed.shown(), book.SaveDraft(ctx, changed)
}

// changeable returns a draft for a change that somebody has made based on a revision of it.
func (d *Drafts) changeable(ctx context.Context, book Book, id wire.ID, revision int) (Draft, error) {
	draft, err := d.Unpublished(ctx, book, id)
	if err == nil && draft.Revision != revision {
		return Draft{}, refusal.New(refusal.WrongRevision, fmt.Sprintf("the draft has revision %d", draft.Revision))
	}
	return draft, err
}

// Unpublished returns a draft on its way to a version to a person who may manage its entry.
func (d *Drafts) Unpublished(ctx context.Context, book Book, id wire.ID) (Draft, error) {
	draft, err := book.Draft(ctx, id)
	if err != nil {
		return Draft{}, err
	}
	if draft == nil {
		return Draft{}, refusal.Unknown()
	}
	if _, err := d.gate.Buildable(ctx, draft.Entry); err != nil {
		return Draft{}, err
	}
	if draft.Published != "" {
		return Draft{}, isPublished()
	}
	return *draft, nil
}

// Delete removes a draft that has not become a version.
func (d *Drafts) Delete(ctx context.Context, book Book, id wire.ID) error {
	draft, err := book.Draft(ctx, id)
	if err != nil {
		return err
	}
	if draft == nil {
		return refusal.Unknown()
	}
	if _, err := d.gate.Managed(ctx, draft.Entry); err != nil {
		return err
	}
	if draft.Published != "" {
		return isPublished()
	}
	tested, err := book.InTest(ctx, id)
	if err != nil {
		return err
	}
	if tested {
		return refusal.New(refusal.WrongState, "a test run of the draft has not ended")
	}
	return book.DeleteDraft(ctx, id)
}

// isPublished is the refusal to change what has become a version.
func isPublished() error {
	return refusal.New(refusal.WrongState, "the draft is published")
}
