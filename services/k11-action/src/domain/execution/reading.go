// Who sees an execution, and what (K11 LLD 4).

package execution

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
)

// Find returns an execution to its principal and to the agent that has asked for it. For everybody else there is
// none. As long as the action is on its way, its outcome is one that nobody knows, and no entry proves it.
func (e *Executor) Find(ctx context.Context, id wire.ID, token *callctx.Token) (Execution, error) {
	found, err := e.Records.Execution(ctx, id)
	if err != nil {
		return Execution{}, err
	}
	if !found.isFor(token) {
		return Execution{}, declaration.ErrUnknown
	}
	if found.State == Sending {
		// Whether anything was sent is not known either, so there is no receipt.
		found.State, found.Receipt = Unresolved, Receipt{}
		return found, nil
	}
	if found, err = e.proven(ctx, found); err != nil {
		return Execution{}, err
	}
	if found.State == Unresolved && IsPerson(token) {
		// They may have to find out at the tool what became of exactly this action.
		if found.Parameters, err = e.Records.Parameters(ctx, id); err != nil {
			return Execution{}, err
		}
	}
	return found, nil
}

// isFor reports whether a token is one of the principal or of the agent.
func (e Execution) isFor(token *callctx.Token) bool {
	if token == nil || token.Subject != e.Declared.Principal || token.Area != e.Declared.Area {
		return false
	}
	return IsPerson(token) || token.Acting() == e.Declared.Acting
}

// IsPerson reports whether a token is that of a person who acts without an agent.
func IsPerson(token *callctx.Token) bool {
	if token == nil || token.Step != nil || !token.Subject.IsPerson() {
		return false
	}
	_, acts := token.Agent()
	return !acts
}
