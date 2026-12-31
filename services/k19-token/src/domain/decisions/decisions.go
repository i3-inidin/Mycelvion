// Package decisions checks what K11 has decided (K11 LLD 3.3; contract k11.decision.v1). K19 takes a
// decision only when K11 has signed it a moment ago, and when it says about person, agent and plan step
// what the access token of the call says (K19 LLD 3.1).
package decisions

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

//go:embed generated/k11.decision.v1.json
var formText []byte

// form is the contract of a signed decision.
var form = contract.MustLoad(formText)

const (
	// Purpose is the purpose of K18 under which K11 signs decisions.
	Purpose = "k11.decision"
	// kind is the type of a decision in its header.
	kind = "mycelvion-decision+jwt"
	// longest is how long a decision may be used.
	longest = 60 * time.Second
	// skew is how far the clock of K11 may be ahead.
	skew = 30 * time.Second
	// targetType is the entity type of a target in the policies of K03.
	targetType = "Target"
)

// ErrRefused is wrapped when a decision is not valid, or not one about this call.
var ErrRefused = errors.New("the decision of k11 does not count for this call")

// Decision is what K11 has decided about a declaration. K11 signs only what is allowed.
type Decision struct {
	ID          wire.ID        `json:"jti"`
	IssuedAt    int64          `json:"iat"`
	Expires     int64          `json:"exp"`
	Declaration wire.ID        `json:"declaration"`
	Subject     wire.Pseudonym `json:"sub"`
	// Acting is who declared for the subject: an agent, or the component that runs a workflow step.
	Acting     wire.Pseudonym `json:"act,omitzero"`
	Delegation wire.ID        `json:"del,omitzero"`
	Area       wire.Area      `json:"area"`
	Purpose    string         `json:"purpose"`
	Step       callctx.Step   `json:"stp"`
	Action     string         `json:"action"`
	Tool       string         `json:"tool"`
	Target     string         `json:"target"`
	Mode       string         `json:"mode"`
	Parameters wire.Hash      `json:"params"`
	// Lifetime is the longest life of a token for the action, in seconds.
	Lifetime int64 `json:"lifetime_s"`
	// Access is the decision of K03, Reservation that of K16, Approval the referral a person confirmed.
	Access      wire.ID `json:"k03"`
	Reservation wire.ID `json:"k16"`
	Approval    wire.ID `json:"approval,omitzero"`
	Policy      string  `json:"policy"`
	Rulebook    string  `json:"rulebook"`
}

// Read returns the decision in a signed text, if K11 has signed it and it is still valid. The keys are those of
// Purpose; without them the error is jose.ErrNoKeys and no refusal.
func Read(ctx context.Context, signed string, keys jose.Keys, now time.Time) (Decision, error) {
	message, err := keys.VerifyCompact(ctx, signed, Purpose, jose.Expectation{
		Type: kind, Algorithms: []jose.Algorithm{jose.MLDSA65},
	})
	if errors.Is(err, jose.ErrNoKeys) {
		return Decision{}, err
	}
	if err != nil {
		return Decision{}, refuse(err)
	}
	if err := form.CheckDocument(message.Payload); err != nil {
		return Decision{}, refuse(err)
	}
	var read Decision
	if err := json.Unmarshal(message.Payload, &read); err != nil {
		return Decision{}, refuse(err)
	}
	return read, read.checkAge(now)
}

// checkAge refuses a decision that is over, not made yet, or valid for longer than K11 may say.
func (d Decision) checkAge(now time.Time) error {
	issued, expires := time.Unix(d.IssuedAt, 0), time.Unix(d.Expires, 0)
	switch {
	case !now.Before(expires):
		return refuse(fmt.Errorf("it ended at %s", expires.UTC().Format(time.RFC3339)))
	case issued.After(now.Add(skew)):
		return refuse(fmt.Errorf("it is from the future: %s", issued.UTC().Format(time.RFC3339)))
	case expires.Sub(issued) > longest:
		return refuse(fmt.Errorf("it is valid for %s", expires.Sub(issued)))
	}
	return nil
}

// CheckCall compares the decision with the call: K11 must have decided about this person, this agent and
// this step, and for this purpose.
func (d Decision) CheckCall(call callctx.Call) error {
	token := call.Token
	if token == nil || token.Step == nil {
		return refuse(errors.New("the access token names no plan step"))
	}
	return firstDifference(
		differs("person", d.Subject, token.Subject),
		differs("agent", d.Acting, token.Acting()),
		differs("delegation", d.Delegation, token.Delegation),
		differs("area", d.Area, token.Area),
		differs("purpose", d.Purpose, call.Purpose),
		differs("plan step", d.Step, *token.Step),
		differs("target", d.Target, token.Step.Target),
	)
}

// CheckQuestion makes sure that a question to K03 is about the action that K11 has decided about: its
// type, or for the type of a package the action of its access mode.
func (d Decision) CheckQuestion(question decision.Question) error {
	wanted, packaged := d.Action, ""
	if question.ActionType != "" {
		wanted, packaged = "package."+d.Mode, d.Action
	}
	return firstDifference(
		differs("action in the question", question.Action, wanted),
		differs("action type in the question", question.ActionType, packaged),
		differs("kind of resource in the question", question.Resource.Type, targetType),
		differs("target in the question", question.Resource.ID, d.Target),
	)
}

// differs returns an error when two values that have to be the same are not. The values are pseudonyms
// and names, no content.
func differs[T comparable](what string, one, other T) error {
	if one == other {
		return nil
	}
	return refuse(fmt.Errorf("%s: %v instead of %v", what, one, other))
}

// firstDifference returns the first error of a list, or nil.
func firstDifference(found ...error) error {
	for _, each := range found {
		if each != nil {
			return each
		}
	}
	return nil
}

// refuse wraps a reason into ErrRefused.
func refuse(reason error) error { return fmt.Errorf("%w: %w", ErrRefused, reason) }
