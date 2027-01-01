// Who acts, and whether a tool can be used by them, with what K04 says about it and the way that the operator has
// given it. K11 asks when it decides about an action, and once more right before it carries the action out.

package declaration

import (
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// opensTicket is the action type that everybody may use, because the ticket is opened in their own name (K03
// LLD 3.2). K11 cannot tell a tool yet who that is. Without the name it would be an action that K03 has not
// allowed, so there is no ticket until the tool learns it.
const opensTicket = "ticket.create"

// Actor is the agent that acts for a person, and how far it goes alone. A person who acts without one has none.
type Actor struct {
	Agent    wire.Pseudonym
	Autonomy installation.Autonomy
	// Open says that nobody knows the autonomy yet. Only a dry run goes on without it.
	Open bool
	// Tested says that an agent acts that has no pseudonym, because it is only tested.
	Tested bool
}

// isAgent reports whether an agent acts, and not the person alone.
func (a Actor) isAgent() bool { return a.Agent != "" || a.Tested }

// ActorOf returns who acts with a token.
func ActorOf(token *callctx.Token) Actor {
	agent, _ := token.Agent()
	return Actor{Agent: agent, Autonomy: installation.Autonomy(token.Autonomy)}
}

// Requester names who makes a request, so that nobody gets the answer to a key of somebody else.
func Requester(call callctx.Call) string {
	return strings.Join([]string{call.Caller, string(call.Token.Subject), string(call.Token.Acting())}, " ")
}

// Unusable returns why somebody cannot use a tool for an action, or an empty text. K03 allows an action on a target
// of the principal's own because it is theirs. An adapter that does not learn who that is could only guess.
func Unusable(
	admission installation.Admission, tool installation.Tool, target installation.Target, action string, by Actor,
) Reason {
	switch manifest := admission.Manifest; {
	case !admission.Admitted:
		return ToolNotAdmitted
	case !slices.Contains(admission.ActionTypes, action) || !manifest.Offers(action):
		return ActionNotAdmitted
	case by.isAgent() && !by.Open && !admission.Autonomy.Reaches(by.Autonomy):
		return AutonomyTooHigh
	case manifest.Guarded != (tool.Guardian != nil):
		return GuardianUnknown
	case action == opensTicket:
		return RequesterUnknown
	case target.Own() && !tool.LearnsPerson:
		return OwnerUnknown
	}
	return ""
}
