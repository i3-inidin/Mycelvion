// Package entries says who may see and change what belongs to an agent. K08 has no rights of its own: every
// draft belongs to an entry of K04. Whoever may read the entry may read the draft, and whoever may manage it
// may change the draft (K08 LLD 2).
package entries

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
)

const (
	// agent is the only kind of entry that K08 builds and tests.
	agent = "agent"
	// retired is the state of an entry that gets no new version.
	retired = "retired"
)

// Entry is what K04 says about an agent (Entry in k04.registry.v1).
type Entry struct {
	ID          wire.ID        `json:"id"`
	Kind        string         `json:"kind"`
	Area        wire.Area      `json:"area"`
	Owner       wire.Pseudonym `json:"owner"`
	Responsible wire.Pseudonym `json:"responsible"`
	Purpose     string         `json:"purpose"`
	Risk        string         `json:"risk_class"`
	State       string         `json:"state"`
}

// Person is who is behind a request, in the area for which they signed in.
type Person struct {
	ID   wire.Pseudonym
	Area wire.Area
}

// Registry is K04, asked for the person behind the call.
type Registry interface {
	// Entry returns nil when there is no such entry, or the person may not read it.
	Entry(ctx context.Context, id wire.ID) (*Entry, error)
	// Agents returns all agents that the person may read.
	Agents(ctx context.Context) ([]wire.ID, error)
}

// Access is K03, asked for the person behind the call.
type Access interface {
	// Manage returns nil when the person may manage an entry, otherwise a refusal.Denial.
	Manage(ctx context.Context, entry Entry) error
}

// Gate lets people to what belongs to an entry.
type Gate struct {
	registry Registry
	access   Access
}

// NewGate returns the gate of an installation.
func NewGate(registry Registry, access Access) *Gate {
	return &Gate{registry: registry, access: access}
}

// Readable returns an entry that the person may read. For everybody else there is none.
func (g *Gate) Readable(ctx context.Context, id wire.ID) (Entry, error) {
	entry, err := g.registry.Entry(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	if entry == nil {
		return Entry{}, refusal.Unknown()
	}
	return *entry, nil
}

// Agents returns the agents that the person may read: the one that a list is about, or all without a wish.
func (g *Gate) Agents(ctx context.Context, wanted wire.ID) ([]wire.ID, error) {
	if wanted == "" {
		return g.registry.Agents(ctx)
	}
	entry, err := g.Readable(ctx, wanted)
	if _, unknown := errors.AsType[*refusal.Refusal](err); unknown {
		return nil, nil
	}
	return []wire.ID{entry.ID}, err
}

// Managed returns an entry that the person may manage, also one that is retired.
func (g *Gate) Managed(ctx context.Context, id wire.ID) (Entry, error) {
	entry, err := g.Readable(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	return entry, g.access.Manage(ctx, entry)
}

// Answered returns an entry that the person may manage and answers for.
func (g *Gate) Answered(ctx context.Context, id wire.ID, by Person) (Entry, error) {
	entry, err := g.Managed(ctx, id)
	if err == nil && entry.Responsible != by.ID {
		return Entry{}, refusal.New(refusal.Denied, "only the responsible person of the agent can do this")
	}
	return entry, err
}

// Buildable returns an agent that the person may manage and that can get another version.
func (g *Gate) Buildable(ctx context.Context, id wire.ID) (Entry, error) {
	entry, err := g.Managed(ctx, id)
	switch {
	case err != nil:
		return Entry{}, err
	case entry.Kind != agent:
		return Entry{}, refusal.New(refusal.InvalidRequest, "entry: only agents have drafts")
	case entry.State == retired:
		return Entry{}, refusal.New(refusal.WrongState, "the agent is retired in the registry")
	}
	return entry, nil
}
