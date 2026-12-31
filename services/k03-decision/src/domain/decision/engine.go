// The steps of a decision in their fixed order (K03 LLD 3.1).

package decision

import (
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/catalogue"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// active is the only state in which K02 lets a principal, an agent or a delegation do anything.
const active = "active"

// ErrOutdated is a halt: this instance does not have the rules in force, or cannot be sure of it.
var ErrOutdated = errors.New("this instance may not have the rules in force")

// Rules knows the rules in force.
type Rules interface {
	// InForce returns those of an area. The error is ErrOutdated.
	InForce(area wire.Area) (*policy.Combination, error)
	// Shipped returns those of an area without any set of its own, as far as they belong to no feature.
	Shipped() (*policy.Combination, error)
}

// Facts knows people and services. An error is a halt.
type Facts interface {
	About(ctx context.Context, ids ...wire.Pseudonym) (facts.Answer, error)
}

// Agents knows agents and what their tokens claim. An error is a halt.
type Agents interface {
	Acting(ctx context.Context, named facts.Instance, claims facts.Claims) (facts.Acting, error)
}

// Admissions knows what K04 has admitted. An error is a halt.
type Admissions interface {
	Of(ctx context.Context, things ...facts.Registered) (map[facts.Registered]facts.Admission, error)
}

// Halts knows the halt state. An error is the halt that covers the call or one of the action types.
type Halts interface {
	Check(call callctx.Call, actionTypes ...string) error
}

// Evidence writes a decision into the evidence chain. An error is a halt: the decision must not leave.
type Evidence interface {
	Record(ctx context.Context, decision Decision) (wire.EvidenceRef, error)
}

// Alarm hears of rules that could not be evaluated, once per question and rule.
type Alarm func(ctx context.Context, fault policy.Fault, policyVersion string)

// Engine decides questions. All its fields are needed.
type Engine struct {
	Schema     *policy.Schema
	Catalogues *catalogue.Catalogues
	Rules      Rules
	Facts      Facts
	Agents     Agents
	Admissions Admissions
	Halts      Halts
	Evidence   Evidence
	Alarm      Alarm
	Comparer   *Comparer
}

// Decide answers a question and writes the evidence before it returns. The call has a verified token:
// its subject is the principal. An error is a halt, or a Misunderstood for a question that K03 does
// not understand; it is never a denial.
func (e *Engine) Decide(ctx context.Context, call callctx.Call, question Question) (Decision, error) {
	rules, err := e.rulesAbout(question.Action, call.Token.Area)
	if err != nil {
		return Decision{}, err
	}
	t := newTrial(call, question, rules)
	byAgent := ByAgent(call.Token.Subject, call.Token.Acting())
	for _, step := range []struct {
		Step
		check func(context.Context, *trial) error
	}{
		{StepContext, e.checkContext}, {StepHalt, e.checkHalts}, {StepPrincipal, e.checkPrincipal},
		{StepDelegation, e.checkDelegation}, {StepAdmission, e.checkAdmission}, {StepPolicies, e.askPolicies},
	} {
		if !step.Applies(question.Action, byAgent) {
			continue
		}
		if err := step.check(ctx, t); err != nil {
			return Decision{}, err
		}
		if len(t.open()) == 0 {
			break
		}
	}
	decision := t.decision()
	decision.Evidence, err = e.Evidence.Record(ctx, decision)
	if err != nil {
		return Decision{}, err
	}
	if !policy.IsFixed(question.Action) {
		e.Comparer.take(t)
	}
	return decision, nil
}

// rulesAbout returns the rules that decide about an action in an area. About a fixed one these are the
// shipped rules everywhere and at any time, so whoever has to put an area right can do it while its own rules
// are not known (LLD 5.1).
func (e *Engine) rulesAbout(action string, area wire.Area) (*policy.Combination, error) {
	if policy.IsFixed(action) {
		return e.Rules.Shipped()
	}
	return e.Rules.InForce(area)
}

// checkContext is step 1: purpose and action are known, the action exists for this kind of principal
// and resource, and K03 understands everything that is said about the resource.
func (e *Engine) checkContext(_ context.Context, t *trial) error {
	purpose, known := e.Catalogues.Purpose(t.call.Purpose)
	if !known {
		t.deny(StepContext, PurposeUnknown)
		return nil
	}
	if !e.Schema.HasAction(t.question.Action) {
		t.deny(StepContext, ActionUnknown)
		return nil
	}
	for index, resource := range t.question.Resources {
		if !e.Schema.Applies(t.question.Action, kindOf(t.call.Token.Subject), resource.Type) {
			t.findings[index] = Finding{Step: StepContext, Reason: ActionNotApplicable}
			continue
		}
		entity, err := e.Schema.Resource(resource.Type, resource.ID, resource.Attributes)
		if err != nil {
			return &Misunderstood{index, err.Error()}
		}
		if !resource.agrees() {
			return &Misunderstood{index, "the ID says something else than the attributes"}
		}
		t.resources[index] = entity
	}
	t.setPurpose(purpose)
	return nil
}

// checkHalts is step 2: no halt covers the call or what it is about.
func (e *Engine) checkHalts(_ context.Context, t *trial) error {
	types := []string{t.question.Action}
	if t.question.ActionType != "" {
		types = append(types, t.question.ActionType)
	}
	return e.Halts.Check(t.call, types...)
}

// checkPrincipal is step 3: K02 knows the principal, they are active, and nothing they signed in
// with was revoked since. The token was checked against the list of revocations before; the facts
// can be newer. Whether the person who instructs a service account may do that is for the rules.
func (e *Engine) checkPrincipal(ctx context.Context, t *trial) error {
	token := t.call.Token
	involved := []wire.Pseudonym{token.Subject}
	if token.Instructor != "" {
		involved = append(involved, token.Instructor)
	}
	if err := t.learn(ctx, e.Facts, involved...); err != nil {
		return err
	}
	principal := t.people[token.Subject]
	switch {
	case principal == nil:
		t.deny(StepPrincipal, PrincipalUnknown)
	case principal.State != active:
		t.deny(StepPrincipal, PrincipalInactive)
	case signedIn(token).Before(principal.RevokedBefore):
		t.deny(StepPrincipal, PrincipalRevoked)
	case token.Requester != "" && !principal.Account.External:
		t.deny(StepPrincipal, RequesterNotFront)
	}
	return nil
}

// signedIn returns the time that must not be before a cut-off: for people the sign-in counts, for
// everything else the issue of the token (K02 LLD 6.4).
func signedIn(token *callctx.Token) time.Time {
	since := token.IssuedAt
	if token.AuthTime != 0 {
		since = min(since, token.AuthTime)
	}
	return time.Unix(since, 0)
}
