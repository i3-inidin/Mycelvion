// Whether a tool can be used, with what K04 says about it and the way that the operator has given it. K11 asks
// when it decides about an action, and once more right before it carries the action out.

package declaration

import (
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// opensTicket is the action type that everybody may use, because the ticket is opened in their own name (K03
// LLD 3.2). K11 cannot tell a tool yet who that is. Without the name it would be an action that K03 has not
// allowed, so there is no ticket until the tool learns it.
const opensTicket = "ticket.create"

// Unusable returns why a tool cannot be used for an action by whoever acts with a token, or an empty text.
func Unusable(
	admission installation.Admission, tool installation.Tool, action string, token *callctx.Token,
) Reason {
	switch manifest := admission.Manifest; {
	case !admission.Admitted:
		return ToolNotAdmitted
	case !slices.Contains(admission.ActionTypes, action) || !manifest.Offers(action):
		return ActionNotAdmitted
	case !mayActAlone(admission.Autonomy, token):
		return AutonomyTooHigh
	case manifest.Guarded != (tool.Guardian != nil):
		return GuardianUnknown
	case action == opensTicket:
		return RequesterUnknown
	}
	return ""
}

// mayActAlone reports whether a tool can be used with the autonomy of the agent. A person who acts without
// an agent has none.
func mayActAlone(ceiling installation.Autonomy, token *callctx.Token) bool {
	if _, acts := token.Agent(); !acts {
		return true
	}
	return ceiling.Reaches(installation.Autonomy(token.Autonomy))
}
