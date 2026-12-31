// What K02 knows about agents, and about what they do for others (K03 LLD 3.1, step 4).

package facts

import (
	"context"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Instance names an agent and the running instance of it that acts.
type Instance struct {
	Agent   wire.Pseudonym
	Runtime wire.ID
}

// Agent is what K02 knows about an agent and one instance of it.
type Agent struct {
	ID    wire.Pseudonym
	State string
	Areas []string
	// Ceiling is the highest autonomy the agent may have.
	Ceiling string
	// Blocked says why the agent may not act although it is active; empty if nothing is in its way.
	Blocked []string
	// Entry is its entry in the registry; empty when it has none.
	Entry string
	// Account is the service account under which an organisational agent acts.
	Account wire.Pseudonym
	// RevokedBefore is zero when nothing was revoked.
	RevokedBefore time.Time
	// Runtime is nil when no such instance of the agent runs.
	Runtime *Runtime
}

// Runtime is a running instance of an agent.
type Runtime struct {
	// Manifest is the hash of the manifest it runs with.
	Manifest wire.Hash `json:"manifest_hash"`
	// Person is the only one for whom a personal instance acts.
	Person wire.Pseudonym `json:"person"`
}

// Claims are what a token says an agent does for a principal.
type Claims struct {
	Principal  wire.Pseudonym
	Delegation wire.ID
	// Step is a step of a task plan, <plan>/<number>; empty when none exists yet.
	Step string
	// Requester is the pseudonym of somebody outside who talks to the agent.
	Requester string
}

// Delegated is what of the claims holds. A part that does not belong to the principal is nil.
type Delegated struct {
	Delegation *Delegation
	Step       *Step
	Requester  *Requester
}

// Delegation is what a principal has allowed an agent to do.
type Delegation struct {
	ID       wire.ID        `json:"id"`
	Agent    wire.Pseudonym `json:"agent"`
	Area     wire.Area      `json:"area"`
	Scopes   []string       `json:"scopes"`
	Mode     string         `json:"mode"`
	Autonomy string         `json:"autonomy"`
	State    string         `json:"state"`
}

// Step is a step of a signed task plan.
type Step struct {
	// Open is false as soon as the plan or the step has ended.
	Open   bool   `json:"-"`
	Kind   string `json:"kind"`
	Action string `json:"action"`
	Target string `json:"target"`
}

// Requester is somebody outside who talks to the agent of a service account (ADR-0027).
type Requester struct {
	ID        string `json:"pseudonym"`
	Level     string `json:"level"`
	Channel   string `json:"channel"`
	Reference string `json:"reference"`
	Domain    string `json:"domain"`
}

// Acting is who acts for a principal, and what of its claims holds.
type Acting struct {
	// Agent is nil when K02 does not know it.
	Agent *Agent
	Delegated
	// Asked is when the older of the two answers was asked for.
	Asked time.Time
}

// AgentSource asks K02 about agents.
type AgentSource interface {
	// Agent returns nil when K02 does not know the agent.
	Agent(ctx context.Context, named Instance) (*Agent, error)
	// Delegated returns what of the claims holds.
	Delegated(ctx context.Context, claims Claims) (Delegated, error)
}

// Agents is an AgentSource with a memory.
type Agents struct {
	instances *memory[Instance, *Agent]
	claims    *memory[Claims, Delegated]
}

// NewAgents returns an empty memory above a source.
func NewAgents(source AgentSource) *Agents {
	return &Agents{
		instances: newMemory(MaxAge, func(ctx context.Context, named Instance) (*Agent, time.Duration, error) {
			found, err := source.Agent(ctx, named)
			return found, MaxAge, err
		}),
		claims: newMemory(MaxAge, func(ctx context.Context, claims Claims) (Delegated, time.Duration, error) {
			found, err := source.Delegated(ctx, claims)
			return found, MaxAge, err
		}),
	}
}

// Acting returns what K02 knows about an agent and about its claims. Both are asked for at the same time.
// When K02 cannot answer one of them, that is an error.
func (a *Agents) Acting(ctx context.Context, named Instance, claims Claims) (Acting, error) {
	var (
		held   map[Claims]Delegated
		since  time.Time
		failed error
		asking sync.WaitGroup
	)
	asking.Go(func() { held, since, failed = a.claims.about(ctx, []Claims{claims}) })
	agents, asked, err := a.instances.about(ctx, []Instance{named})
	asking.Wait()
	if err == nil {
		err = failed
	}
	if err != nil {
		return Acting{}, err
	}
	if since.Before(asked) {
		asked = since
	}
	return Acting{Agent: agents[named], Delegated: held[claims], Asked: asked}, nil
}

// Age returns the age of the oldest answer that may still be used, or zero without any.
func (a *Agents) Age() time.Duration {
	return max(a.instances.age(), a.claims.age())
}

// Forget drops what is known about something that K02 has cut off. The kinds are those of its events.
func (a *Agents) Forget(kind, id string) {
	a.instances.forgetIf(func(named Instance) bool {
		return kind == "agent" && string(named.Agent) == id || kind == "runtime" && string(named.Runtime) == id
	})
	a.claims.forgetIf(func(claims Claims) bool {
		return kind == "principal" && string(claims.Principal) == id ||
			kind == "delegation" && string(claims.Delegation) == id
	})
}

// ForgetAll drops everything.
func (a *Agents) ForgetAll() {
	a.instances.forgetAll()
	a.claims.forgetAll()
}
