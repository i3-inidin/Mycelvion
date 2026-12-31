// Who sees which agents, and what the rules work with.

package agents

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/refusal"
)

// Action is something K03 decides about (contract k03.policy-schema.v1).
type Action string

// The actions on the agents of an area.
const (
	Read   Action = "identity.read"
	Manage Action = "identity.manage"
)

// Person is who asks, in the area for which they have signed in.
type Person struct {
	ID   wire.Pseudonym
	Area wire.Area
}

// Access asks K03 about the person behind the call.
type Access interface {
	// Require returns nil when they may do something with the agents of an area, otherwise a
	// refusal.Denial.
	Require(ctx context.Context, action Action, area wire.Area) error
	// Scope says whether the resource of a scope follows a pattern of K03's catalogues.
	Scope(resource string) (known bool, err error)
}

// Admission is what the registry says about the version of an agent that is in force in an area.
type Admission struct {
	Admitted bool
	// Ceiling is how far the agent goes by itself at most. An empty one lets it do nothing.
	Ceiling Autonomy
	// MaxRuntime is zero when the registry leaves it open (K04 LLD 3).
	MaxRuntime wire.Duration
	// Organisational says that the agent acts under a service account and for no person.
	Organisational bool
}

// Admissions knows what the registry has admitted.
type Admissions interface {
	Of(ctx context.Context, entry wire.ID, area wire.Area) (Admission, error)
}

// Filter says which agents somebody wants to see.
type Filter struct {
	Area wire.Area
	// State is empty for agents in every state.
	State State
	// Reader sees what is active and what they answer for. An empty one sees everything.
	Reader wire.Pseudonym
	// After is the last agent of the page before.
	After wire.Pseudonym
	Limit int
}

// Records are the agents for reading.
type Records interface {
	// Agent returns nil when there is no such agent.
	Agent(ctx context.Context, id wire.Pseudonym) (*Standing, error)
	// Agents returns what a filter lets through, by pseudonym.
	Agents(ctx context.Context, filter Filter) ([]Definition, error)
	// Hidden says whether there are agents that the filter leaves out only because of its reader.
	Hidden(ctx context.Context, filter Filter) (bool, error)
}

// Book is the agents inside of one change. Everything a change writes takes effect together, and only
// when it is in the evidence chain.
type Book interface {
	// Agent returns an agent that nobody else can change before this change has ended, or nil.
	Agent(ctx context.Context, id wire.Pseudonym) (*Definition, error)
	// Active says whether somebody is active in an area; they stay so until this change has ended.
	Active(ctx context.Context, person wire.Pseudonym, area wire.Area) (bool, error)
	// Save keeps an agent, proves what has happened to it in this order, and announces it. It returns
	// the agent as it is kept, and the proofs.
	Save(ctx context.Context, agent Definition, happened ...Event) (Definition, []wire.EvidenceRef, error)
	// AddReview keeps a review.
	AddReview(ctx context.Context, review Review) error
}

// Agents applies the rules.
type Agents struct {
	access     Access
	admissions Admissions
	records    Records
	rules      AreaRules
}

// New returns the agents of an installation.
func New(access Access, admissions Admissions, records Records, rules AreaRules) *Agents {
	return &Agents{access: access, admissions: admissions, records: records, rules: rules}
}

// Agent returns an agent to a person who may see it, or to a component on its own account when there is
// nobody.
func (a *Agents) Agent(ctx context.Context, by *Person, id wire.Pseudonym) (*Definition, error) {
	found, err := a.records.Agent(ctx, id)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, refusal.Unknown()
	}
	if by != nil {
		if err := a.visible(ctx, *by, found.Definition); err != nil {
			return nil, err
		}
	}
	return &found.Definition, nil
}

// visible makes sure that somebody may see an agent. For everybody else it does not exist.
func (a *Agents) visible(ctx context.Context, by Person, agent Definition) error {
	if agent.Area != by.Area {
		return refusal.Unknown()
	}
	if agent.State == Active || agent.answeredBy(by.ID) {
		return nil
	}
	err := a.access.Require(ctx, Read, agent.Area)
	if refusal.IsDenial(err) {
		return refusal.Unknown()
	}
	return err
}

// List returns the agents of an area that a person may see. K03 is asked only when there is something
// that not everybody sees.
func (a *Agents) List(ctx context.Context, by Person, filter Filter) ([]Definition, error) {
	filter.Area, filter.Reader = by.Area, by.ID
	hidden, err := a.records.Hidden(ctx, filter)
	if err != nil {
		return nil, err
	}
	if hidden {
		err := a.access.Require(ctx, Read, by.Area)
		if err == nil {
			filter.Reader = ""
		} else if !refusal.IsDenial(err) {
			return nil, err
		}
	}
	return a.records.Agents(ctx, filter)
}

// Standing returns what a decision has to know about an agent, or nil when there is none.
func (a *Agents) Standing(ctx context.Context, id wire.Pseudonym) (*Standing, error) {
	found, err := a.records.Agent(ctx, id)
	if err != nil || found == nil {
		return nil, err
	}
	found.Ceiling = Lowest(found.Ceiling, a.rules.Of(found.Area).Ceiling)
	return found, nil
}
