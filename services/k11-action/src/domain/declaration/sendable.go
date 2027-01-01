// Whether an action can be sent at all (K11 LLD 4.1). K11 asks its adapter before anybody gets a token for it or is
// asked about it: what no request to the tool can hold would otherwise show only at the execution, when the attempt
// has its token and takes no other parameters.

package declaration

import (
	"context"
	"encoding/json/jsontext"

	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// Planned is an action as its adapter is asked about it. Token and receipt are no part of it.
type Planned struct {
	Way    installation.Way
	Action string
	Target string
	// Resource is what the tool calls the target.
	Resource   string
	Parameters jsontext.Value
}

// Adapters reach the tools (K11 LLD 4.1).
type Adapters interface {
	// Check asks whether an action could be sent now, without any effect at the tool.
	Check(ctx context.Context, planned Planned) error
}

// canBeSent asks the adapter about an action that nobody has denied. An error is no denial: the attempt stays
// open, and the agent can declare something else, or the same again when the tool is there.
func (q *inquiry) canBeSent(ctx context.Context) error {
	return q.Adapters.Check(ctx, Planned{
		Way: q.way, Action: q.declaration.Action, Target: q.declaration.Target, Resource: q.target.Resource,
		Parameters: q.parameters.JSON(),
	})
}
