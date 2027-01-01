// Package sandbox is the port through which K06 gets the closed places in which agent programs run (K06
// LLD 1.1). What a sandbox has to give is here; how it is made is a matter of an adapter.
package sandbox

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// ErrNone says that there is no sandbox, or none that gives what it has to.
var ErrNone = errors.New("there is no sandbox for the session")

// Class says what a sandbox is for.
type Class string

// The classes.
const (
	ForSession    Class = "session"
	ForExtraction Class = "extraction"
	ForTest       Class = "test"
)

// Demand is something that every sandbox has to give.
type Demand string

// The demands, as the table in the LLD explains them.
const (
	// OwnKernel says that it shares no kernel with the programs of its host.
	OwnKernel Demand = "isolation"
	// OneProgram says that nothing but the agent program runs in it, named by the digest of its image.
	OneProgram Demand = "program"
	// NoRights says that the program is not root, has no capability and gets no new privileges.
	NoRights Demand = "rights"
	// NoFiles says that it sees no path of its host and can write only into a small memory.
	NoFiles Demand = "files"
	// OneWay says that it reaches the session proxy and nothing else, not even names.
	OneWay Demand = "network"
	// NothingGiven says that it gets no certificate, no token and no setting besides those of a Claim.
	NothingGiven Demand = "given"
	// Bounded says that processor, memory, processes and time have a limit.
	Bounded Demand = "limits"
	// OneLife says that it is deleted at the end of its session and never used again.
	OneLife Demand = "life"
)

// demands has all of them. There is no session with fewer.
var demands = []Demand{OwnKernel, OneProgram, NoRights, NoFiles, OneWay, NothingGiven, Bounded, OneLife}

// Assurance is what a runtime enforces for the sandboxes of a class.
type Assurance struct {
	// Isolation names how they are apart from their host, for the evidence chain, e.g. gvisor.
	Isolation string
	Enforced  []Demand
}

// Check returns an error that wraps ErrNone when something is missing. An adapter that cannot say whether
// it enforces a demand leaves it out.
func (a Assurance) Check() error {
	if a.Isolation == "" {
		return fmt.Errorf("%w: nobody says how it is apart from its host", ErrNone)
	}
	for _, demand := range demands {
		if !slices.Contains(a.Enforced, demand) {
			return fmt.Errorf("%w: the runtime does not enforce %s", ErrNone, demand)
		}
	}
	return nil
}

// Claim is what a sandbox is told about its session, and all that it gets.
type Claim struct {
	// Name is what the sandbox is called at the runtime; K06 takes the ID of the session.
	Name    string
	Class   Class
	Session wire.ID
	// Ticket opens the session at the session proxy, once.
	Ticket string
}

// Runtime makes and deletes sandboxes. What it reports about them is never the truth about a session; that
// is in the database of K06.
type Runtime interface {
	// Assures says what the runtime enforces for a class.
	Assures(ctx context.Context, class Class) (Assurance, error)
	// Claim lets the agent program begin in a sandbox of its own.
	Claim(ctx context.Context, claim Claim) error
	// End deletes a sandbox. That there is none with this name is no error.
	End(ctx context.Context, name string) error
	// List returns the names of all that exist.
	List(ctx context.Context) ([]string, error)
}
