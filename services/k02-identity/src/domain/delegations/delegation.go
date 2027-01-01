// Package delegations has the rules for what people let agents do for them (K02 LLD part 5, 2). Only people
// delegate, for themselves and to one agent (I-06). A delegation gives nobody a right: K03 decides whether
// an action happens, and every task needs a mandate of its own. The package reads and writes nothing itself;
// Records and Book do that.
package delegations

import (
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
)

// Mode says when the agent works for the person.
type Mode string

// The modes (contract k02.identity.v1).
const (
	Once        Mode = "once"
	Interactive Mode = "interactive"
	Standing    Mode = "standing"
)

// State says whether a delegation permits anything.
type State string

// The states. Only an active delegation permits something.
const (
	Pending       State = "pending"
	Active        State = "active"
	ReviewOverdue State = "review_overdue"
	Expired       State = "expired"
	Revoked       State = "revoked"
)

// Class is what the IDM of a person can tell K02 (K02 LLD 6.3).
type Class string

// The classes: a Telling IDM says who has left; a Silent one says only at a sign-in who somebody is.
const (
	Telling Class = "A"
	Silent  Class = "B"
)

// End is why a delegation has ended before its time.
type End string

// The reasons: the first three are the roles in which people end it, the others are those of K02.
const (
	ByDelegator   End = "delegator"
	ByResponsible End = "responsible"
	ByAdmin       End = "admin"
	Deprovisioned End = "deprovisioned"
	Erasure       End = "erasure"
	AreaChange    End = "area_change"
	AgentRetired  End = "agent_retired"
)

// Reason is why a person delegates. The code is in the evidence chain; the text only they see.
type Reason struct {
	Code string `json:"code"`
	Text string `json:"text,omitzero"`
}

// Terms are what a person decides (DelegationNew in the contract).
type Terms struct {
	Agent    wire.Pseudonym  `json:"agent"`
	Scopes   []string        `json:"scopes"`
	Reason   Reason          `json:"reason"`
	Task     string          `json:"task_ref,omitzero"`
	Mode     Mode            `json:"mode"`
	Autonomy agents.Autonomy `json:"autonomy"`
	// From is zero when it begins at once.
	From    wire.Timestamp `json:"valid_from,omitzero"`
	Expires wire.Timestamp `json:"expires"`
}

// SignIn is the fresh sign-in at the IDM behind a delegation.
type SignIn struct {
	Assertion wire.Hash      `json:"assertion_hash"`
	Time      wire.Timestamp `json:"auth_time"`
	Class     string         `json:"acr,omitzero"`
	Methods   []string       `json:"amr,omitzero"`
}

// Delegation is what a person lets an agent do (Delegation in the contract).
type Delegation struct {
	ID        wire.ID        `json:"id"`
	Delegator wire.Pseudonym `json:"delegator"`
	Area      wire.Area      `json:"area"`
	Terms
	// State is that of the moment at which somebody has read the delegation.
	State State `json:"state"`
	// Withheld says that the person has given words for the reason that nobody can read now.
	Withheld bool   `json:"words_withheld,omitzero"`
	SignIn   SignIn `json:"sign_in"`
	IDM      Class  `json:"idm_class"`
	// ReviewDue is zero when nobody has to confirm it.
	ReviewDue     wire.Timestamp `json:"review_due,omitzero"`
	RevokedAt     wire.Timestamp `json:"revoked_at,omitzero"`
	RevokedReason End            `json:"revoked_reason,omitzero"`
	// Evidence is the entry of the last change that a person has made.
	Evidence wire.EvidenceRef `json:"evidence"`
}

// StateAt returns the state at a time.
func (d Delegation) StateAt(now time.Time) State {
	switch {
	case d.RevokedReason != "":
		return Revoked
	case !now.Before(d.Expires.Time):
		return Expired
	case now.Before(d.From.Time):
		return Pending
	case !d.ReviewDue.IsZero() && !now.Before(d.ReviewDue.Time):
		return ReviewOverdue
	}
	return Active
}

// Ended reports whether nothing brings the delegation back.
func (d Delegation) Ended() bool { return d.State == Expired || d.State == Revoked }

// covers reports whether a scope is among those that an agent is allowed. One for the knowledge of the area
// covers the same mode for each of its spaces; K02 knows nothing else about what a resource contains.
func covers(allowed []string, wanted string) bool {
	mode, resource, _ := strings.Cut(wanted, ":")
	for _, scope := range allowed {
		if scope == wanted || scope == mode+":knowledge" && strings.HasPrefix(resource, "space/") {
			return true
		}
	}
	return false
}
