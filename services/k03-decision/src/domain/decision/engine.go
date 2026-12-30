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

const (
	// active is the only state in which K02 lets a principal do anything.
	active = "active"
	// byPerson is the autonomy when no agent is involved.
	byPerson = "person"
	// modelUse is the action for which the resource itself needs an admission, and model is its kind in
	// the registry.
	modelUse, model = "model.use", "model"
)

// ErrOutdated is a halt: this instance does not have the rules in force, or cannot be sure of it.
var ErrOutdated = errors.New("this instance may not have the rules in force")

// Rules knows the rules in force. The error is ErrOutdated.
type Rules interface {
	InForce(area wire.Area) (*policy.Combination, error)
}

// Facts knows people and services. An error is a halt.
type Facts interface {
	About(ctx context.Context, ids ...wire.Pseudonym) (facts.Answer, error)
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
	rules, err := e.Rules.InForce(call.Token.Area)
	if err != nil {
		return Decision{}, err
	}
	t := newTrial(call, question, rules)
	for _, step := range []func(context.Context, *trial) error{
		e.checkContext, e.checkHalts, e.checkPrincipal, e.checkDelegation, e.checkAdmission, e.askPolicies,
	} {
		if err := step(ctx, t); err != nil {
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
	e.Comparer.take(t)
	return decision, nil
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

// checkHalts is step 2. Ordering a halt and ending one need no state: without this exception nobody
// could end a halt.
func (e *Engine) checkHalts(_ context.Context, t *trial) error {
	if t.question.Action == "halt.order" || t.question.Action == "halt.release" {
		return nil
	}
	types := []string{t.question.Action}
	if t.question.ActionType != "" {
		types = append(types, t.question.ActionType)
	}
	return e.Halts.Check(t.call, types...)
}

// checkPrincipal is step 3: K02 knows the principal, they are active, and nothing they signed in
// with was revoked since. The token was checked against the list of revocations before; the facts
// can be newer.
func (e *Engine) checkPrincipal(ctx context.Context, t *trial) error {
	token := t.call.Token
	if err := t.learn(ctx, e.Facts, token.Subject); err != nil {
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
	case token.Requester != "":
		// K02 does not say yet which service accounts are those of a front agent.
		t.deny(StepPrincipal, RequesterNotFront)
	}
	return nil
}

// checkDelegation is step 4. K02 does not offer the facts about agents and delegations yet, so
// everything with somebody between the person and the call is denied. A service account is always
// behind an agent.
func (e *Engine) checkDelegation(_ context.Context, t *trial) error {
	if t.call.Token.Actor != nil || t.call.Token.Subject.IsServiceAccount() {
		t.deny(StepDelegation, AgentsClosed)
	}
	return nil
}

// checkAdmission is step 5: K04 has admitted the model in the area of the question, for content of its
// data class. Agents, which need an admission too, do not get past step 4 yet.
func (e *Engine) checkAdmission(ctx context.Context, t *trial) error {
	if t.question.Action != modelUse {
		return nil
	}
	places := t.open()
	models := make([]facts.Registered, len(places))
	for number, index := range places {
		models[number] = facts.Registered{Kind: model, Subject: t.question.Resources[index].ID, Area: t.call.Token.Area}
	}
	admissions, err := e.Admissions.Of(ctx, models...)
	if err != nil {
		return err
	}
	for number, index := range places {
		if !admissions[models[number]].Covers(t.class(index)) {
			t.findings[index] = Finding{Step: StepAdmission, Reason: ModelNotAdmitted}
		}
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
