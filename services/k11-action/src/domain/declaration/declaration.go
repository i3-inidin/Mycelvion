// Package declaration decides about the actions that agents declare (K11 LLD 3). The steps have a fixed
// order, and the first one that says no ends them. Whatever cannot be found out ends them too, but as
// an error and not as an answer: then nothing is decided, and nothing is allowed.
package declaration

import (
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// Why there is no answer to a declaration. What another component could not answer has an error of its
// own.
var (
	// ErrStep means that the declaration is not about the step of its token.
	ErrStep = errors.New("the declaration does not belong to the step of its token")
	// ErrStepUsed means that the attempt has ended, or that it had its action token already.
	ErrStepUsed = errors.New("the attempt of the plan step cannot be used any more")
	// ErrBusy means that a declaration of the same attempt is being decided.
	ErrBusy = errors.New("a declaration of the attempt is being decided")
	// ErrOtherRequest means that an idempotency key comes again with another request.
	ErrOtherRequest = errors.New("the idempotency key belongs to another request")
	// ErrOvertaken means that somebody else has gone on with the declaration in the meantime.
	ErrOvertaken = errors.New("somebody else has gone on with the declaration")
	// ErrState means that the state of the declaration does not allow this any more.
	ErrState = errors.New("the state of the declaration does not allow this")
	// ErrUnknown means that there is no such declaration for who asks.
	ErrUnknown = errors.New("no such declaration")
	// ErrNotBuilt means that K11 cannot check a part of the declaration yet.
	ErrNotBuilt = errors.New("this part of the action cannot be checked yet")
	// ErrDenied means that K03 does not allow the action any more, as K19 has found out.
	ErrDenied = errors.New("the action is not allowed any more")
)

// DeniedError is an ErrDenied with the entry in which K03 says so.
type DeniedError struct {
	Access wire.EvidenceRef
	Cause  error
}

// Error implements error.
func (d *DeniedError) Error() string { return ErrDenied.Error() + ": " + d.Cause.Error() }

// Unwrap returns the meaning and the cause.
func (d *DeniedError) Unwrap() []error { return []error{ErrDenied, d.Cause} }

// State is where a declaration is in its life.
type State string

// The states of k11.action.v1.
const (
	Open      State = "open"
	Allowed   State = "allowed"
	Denied    State = "denied"
	Referred  State = "referred"
	Confirmed State = "confirmed"
	Rejected  State = "rejected"
	Executed  State = "executed"
	Withdrawn State = "withdrawn"
	Expired   State = "expired"
)

// Step is a step of the decision.
type Step string

// The steps in their order. The token of K19 comes after them.
const (
	StepValidation Step = "validation"
	StepAccess     Step = "k03"
	StepLimits     Step = "k16"
	StepRules      Step = "rulebook"
)

// Reason says what is wrong with a declaration by itself (DenialReason in k11.action.v1). The agent never learns
// it.
type Reason string

// The reasons of a denial at StepValidation.
const (
	UnknownAction     Reason = "unknown_action"
	UnknownTarget     Reason = "unknown_target"
	UnknownPurpose    Reason = "unknown_purpose"
	UnknownDataClass  Reason = "unknown_data_class"
	ToolNotOfTarget   Reason = "tool_not_of_target"
	ToolNotAdmitted   Reason = "tool_not_admitted"
	ActionNotAdmitted Reason = "action_not_admitted"
	AutonomyTooHigh   Reason = "autonomy_too_high"
	GuardianUnknown   Reason = "guardian_unknown"
	RequesterUnknown  Reason = "requester_unknown"
	OwnerUnknown      Reason = "owner_unknown"
)

// Wish is what somebody declares.
type Wish struct {
	// Call says who declares, for whom, and for which step of which plan.
	Call callctx.Call
	// Session has the marks of an agent session, if the session proxy sent them.
	Session *decision.Session
	// Key tells a repeat of a request from a new one, and Content is the hash of what it says.
	Key     string
	Content wire.Hash

	// Plan and Step are those that the declaration names.
	Plan wire.ID
	Step int
	// RetryOf is the end of the first attempt, for a declaration of the second one.
	RetryOf wire.EvidenceRef

	Action     string
	Tool       string
	Target     string
	Parameters []byte
	DataClass  string
	// Memory are the entries of the personal memory that the tool shall get with the action.
	Memory []wire.ID
}

// Attempt names an attempt of a plan step.
type Attempt struct {
	Plan   wire.ID
	Step   int
	Number int
}

// Declaration is an action that somebody has declared, as K11 keeps it.
type Declaration struct {
	ID      wire.ID
	Attempt Attempt
	// StepToken is the step token of the attempt, and StepEnds is when it ends.
	StepToken wire.ID
	StepEnds  time.Time
	RetryOf   wire.EvidenceRef

	// Caller and Key name the request, and Content is the hash of what it says.
	Caller  string
	Key     string
	Content wire.Hash

	// Round counts how often somebody has begun to decide the declaration. Until says when whoever does
	// it now has stopped and stored the decision at the latest.
	Round   int
	Until   time.Time
	Created time.Time

	Run        wire.ID
	Area       wire.Area
	Purpose    string
	Principal  wire.Pseudonym
	Acting     wire.Pseudonym
	Delegation wire.ID

	Action string
	Tool   string
	Target string
	// Params is the hash of the parameters in their normal form, empty when K11 does not know the action.
	// K11 keeps the parameters themselves only where a person has to see them.
	Params wire.Hash

	State    State
	Decision Decision
	// Reservation is what K16 holds for the action.
	Reservation wire.ID
	Token       Token
	// Execution is the one that carries the action out, as soon as there is one.
	Execution wire.ID
}

// Decision is what K11 has decided, and on what it rests.
type Decision struct {
	// Result is empty as long as there is no decision.
	Result rulebook.Result
	// Step is the one that ended the decision; none has ended an Allow.
	Step   Step
	Reason Reason
	// Rules are those that had a say, as <id>@<version>, and Rulebook names all that were asked. After a
	// denial by K03 or K16 they are the rules or the limits that said no.
	Rules    []string
	Rulebook string
	Facts    wire.Hash
	// Access and Limits are the entries in which K03 and K16 say what they have answered. They go into the
	// entry of the decision, and K11 does not store them.
	Access wire.EvidenceRef
	Limits wire.EvidenceRef
	// Referral waits for a person after a Refer. After an Allow it is the one a person has confirmed.
	Referral wire.ID
	// Evidence is the entry of the decision, and StepEvidence the one that ends the attempt.
	Evidence     wire.EvidenceRef
	StepEvidence wire.EvidenceRef
}

// Token is the action token of K19. Text is there only for who has declared the action.
type Token struct {
	ID      wire.ID
	Text    string
	Expires time.Time
}

// Bound returns what a confirmation of the action is bound to.
func (d Declaration) Bound() referral.Bound {
	return referral.Bound{
		Params: d.Params, Action: d.Action, Tool: d.Tool, Target: d.Target,
		Area: d.Area, Purpose: d.Purpose, Principal: d.Principal, Agent: d.Acting,
	}
}

// beingDecided reports whether somebody is deciding the declaration at a time.
func (d Declaration) beingDecided(now time.Time) bool {
	return d.State == Open && now.Before(d.Until)
}

// At returns the declaration as it is at a time: an unused token does not last, and what nobody has decided
// ends with its attempt.
func (d Declaration) At(now time.Time) Declaration {
	switch {
	case d.State == Allowed && !now.Before(d.Token.Expires):
		d.State, d.Token.Text = Expired, ""
	case d.State == Open && !d.beingDecided(now) && !now.Before(d.StepEnds):
		d.State = Expired
	}
	return d
}

// Belongs reports whether a token is one of the principal and the agent of the declaration. Nobody else
// can read or withdraw it.
func (d Declaration) Belongs(token *callctx.Token) bool {
	return token != nil && token.Subject == d.Principal && token.Acting() == d.Acting && token.Area == d.Area
}
