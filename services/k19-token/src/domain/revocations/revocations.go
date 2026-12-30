// Package revocations says what ends action tokens before their time (K19 LLD 5): something they depend
// on is over, or somebody has stopped them.
package revocations

import (
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Scope says what the tokens have in common that a revocation ends.
type Scope string

// Purpose is that of the runs in which K19 revokes on its own account (k03.catalogues.v1).
const Purpose = "system.revocations"

// The scopes of the evidence type h.token.revoked. A task is a run, as in k14.halt.v1.
const (
	Token        Scope = "token"
	Installation Scope = "installation"
	Area         Scope = "area"
	Principal    Scope = "principal"
	Agent        Scope = "agent"
	Runtime      Scope = "runtime"
	Delegation   Scope = "delegation"
	Plan         Scope = "plan"
	Task         Scope = "task"
	ActionType   Scope = "action_type"
	Tool         Scope = "tool"
	Key          Scope = "key"
)

// Reason says why a token is invalid.
type Reason string

// The reasons of k19.action-token.v1.
const (
	Withdrawn         Reason = "withdrawn"
	Halt              Reason = "halt"
	DelegationRevoked Reason = "delegation_revoked"
	RuntimeStopped    Reason = "runtime_stopped"
	PlanClosed        Reason = "plan_closed"
	IdentityRevoked   Reason = "identity_revoked"
	KeyLocked         Reason = "key_locked"
	Restore           Reason = "restore"
	Replaced          Reason = "replaced"
)

// Reach names tokens by one thing they have in common. The installation has no target.
type Reach struct {
	Scope  Scope
	Target string
}

// String is the form in which the ledger finds the tokens, e.g. area:finance.
func (r Reach) String() string { return string(r.Scope) + ":" + r.Target }

// ParseReach reads the form of String.
func ParseReach(text string) Reach {
	scope, target, _ := strings.Cut(text, ":")
	return Reach{Scope: Scope(scope), Target: target}
}

// Forever is the cut-off for something that never comes back, such as a closed plan: every access token
// that names it is from before.
var Forever = time.Date(9999, time.January, 1, 0, 0, 0, 0, time.UTC)

// Revocation ends tokens.
type Revocation struct {
	Reach
	Reason Reason
	// Before is the cut-off of K02: tokens count whose access token is older, or whose person signed in
	// earlier. Without one, those count that were asked for before the revocation.
	Before time.Time
	// Event is the event it comes from, if any. The same event has no effect a second time.
	Event wire.ID
	// Number is its place in the order of all revocations; the ledger gives it.
	Number int64
	// Epoch is the one that begins with it, if it ends all tokens because the ledger was restored.
	Epoch int64
}

// Basis is what counts for a revocation about a token.
type Basis struct {
	// Seen is the number of the last revocation when the token was asked for.
	Seen int64
	// Authorized is when the access token behind the token was issued.
	Authorized time.Time
	// SignedIn is when the person behind it signed in.
	SignedIn time.Time
}

// Ends reports whether the revocation ends a token that it reaches.
func (r Revocation) Ends(token Basis) bool {
	switch {
	case r.Before.IsZero():
		return r.Number > token.Seen
	case r.Scope == Principal:
		return token.SignedIn.Before(r.Before)
	default:
		return token.Authorized.Before(r.Before)
	}
}
