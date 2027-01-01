// The way of one declaration through the steps of the decision (K11 LLD 3.1).

package declaration

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/actiontype"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/detect"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// startsWorkflow is the action type whose inputs only the definition of a workflow describes.
const startsWorkflow = "workflow.start"

// targetType is the entity type of a target in the policies of K03.
const targetType = "Target"

// inquiry is a declaration on its way.
type inquiry struct {
	*Desk

	call        callctx.Call
	acting      Actor
	declaration Declaration
	// kind is nil when K11 does not know the action.
	kind       *actiontype.Type
	parameters actiontype.Parameters
	class      string
	target     installation.Target
	way        installation.Way
	question   decision.Question
	access     decision.Decision
	facts      detect.Facts
	// referrals are those about exactly this action.
	referrals []referral.Referral
	verdict   rulebook.Verdict
	// missing is what the rules cannot see in a dry run.
	missing []rulebook.Member
}

// begin checks what the declaration says by itself. What is wrong here is an error, and the attempt
// stays open.
func (d *Desk) begin(ctx context.Context, wish Wish) (*inquiry, error) {
	token := wish.Call.Token
	if err := wish.checkStep(); err != nil {
		return nil, err
	}
	if len(wish.Memory) > 0 {
		return nil, fmt.Errorf("%w: entries of the memory", ErrNotBuilt)
	}
	now := d.Now()
	begun := &inquiry{Desk: d, call: wish.Call, acting: ActorOf(token), class: wish.DataClass, declaration: Declaration{
		ID:        wire.NewID(),
		Attempt:   Attempt{Plan: token.Step.Plan, Step: token.Step.Number, Number: token.Step.Attempt},
		StepToken: token.ID, StepEnds: time.Unix(token.Expires, 0), RetryOf: wish.RetryOf,
		Caller: Requester(wish.Call), Key: wish.Key, Content: wish.Content,
		Round: 1, Until: until(ctx, now), Created: now,
		Run: wish.Call.Run, Area: token.Area, Purpose: wish.Call.Purpose,
		Principal: token.Subject, Acting: token.Acting(), Delegation: token.Delegation,
		Action: wish.Action, Tool: wish.Tool, Target: wish.Target, State: Open,
	}}
	begun.question.Session = wish.Session
	if err := begun.understand(wish.Parameters); err != nil {
		return nil, err
	}
	return begun, nil
}

// understand finds the type of the action and the normal form of its parameters. An action that K11 does not
// know has neither.
func (q *inquiry) understand(parameters jsontext.Value) error {
	kind, known := q.Types.Type(q.declaration.Action)
	if !known {
		return nil
	}
	normal, err := kind.Normalise(parameters, q.declaration.Target)
	if err != nil {
		return err
	}
	if err := isBuilt(kind); err != nil {
		return err
	}
	if normal.Attachments() > 0 {
		return fmt.Errorf("%w: attachments", ErrNotBuilt)
	}
	q.kind, q.parameters, q.declaration.Params = kind, normal, normal.Hash()
	return nil
}

// isBuilt returns an error for a type that K11 cannot check yet, whatever its parameters are.
func isBuilt(kind *actiontype.Type) error {
	if kind.Name == startsWorkflow {
		return fmt.Errorf("%w: the inputs of a workflow", ErrNotBuilt)
	}
	return nil
}

// checkStep compares the declaration with the plan step its token is for.
func (w Wish) checkStep() error {
	token := w.Call.Token
	if token == nil || token.Step == nil {
		return fmt.Errorf("%w: the token names none", ErrStep)
	}
	switch step := token.Step; {
	case step.Plan != w.Plan || step.Number != w.Step:
		return fmt.Errorf("%w: it names another step", ErrStep)
	case step.Target != w.Target:
		return fmt.Errorf("%w: it names another target", ErrStep)
	case (step.Attempt > 1) != (w.RetryOf != wire.EvidenceRef{}):
		return fmt.Errorf("%w: a second attempt cites the end of the first one, and only that does", ErrStep)
	}
	return nil
}

// until returns when a decision that begins now has ended at the latest.
func until(ctx context.Context, now time.Time) time.Time {
	latest := now.Add(longest)
	if end, limited := ctx.Deadline(); limited && end.Before(latest) {
		return end
	}
	return latest
}

// decide takes the declaration through the steps. An error means that there is no decision.
func (q *inquiry) decide(ctx context.Context) error {
	if err := q.Proofs.Declared(ctx, q.declaration); err != nil {
		return err
	}
	for _, step := range []struct {
		name   Step
		passes func(ctx context.Context) (bool, error)
	}{
		{StepValidation, q.isValid}, {StepAccess, q.mayDo}, {StepLimits, q.fits}, {StepRules, q.obeys},
	} {
		passes, err := step.passes(ctx)
		if err != nil {
			return err
		}
		if !passes {
			return q.deny(ctx, step.name)
		}
	}
	if err := q.canBeSent(ctx); err != nil {
		return err
	}
	if q.verdict.Result == rulebook.Refer {
		return q.refer(ctx)
	}
	return q.allow(ctx)
}

// isValid checks what the declaration names.
func (q *inquiry) isValid(ctx context.Context) (bool, error) {
	reason, err := q.flaw(ctx)
	q.declaration.Decision.Reason = reason
	return reason == "", err
}

// flaw returns what is wrong with what the declaration names, or an empty text.
func (q *inquiry) flaw(ctx context.Context) (Reason, error) {
	declared := q.declaration
	id, version, _ := strings.Cut(declared.Tool, "@")
	target, known := q.Installation.Target(declared.Target)
	switch {
	case q.kind == nil:
		return UnknownAction, nil
	case !known:
		return UnknownTarget, nil
	case target.Tool != id:
		return ToolNotOfTarget, nil
	}
	q.target = target
	if reason, err := q.classify(); reason != "" || err != nil {
		return reason, err
	}
	admission, err := q.Tools.Admission(ctx, id, version, declared.Area)
	if err != nil {
		return "", err
	}
	tool, _ := q.Installation.Tool(id)
	q.way = installation.WayTo(tool, version, admission.Manifest)
	return Unusable(admission, tool, target, declared.Action, q.acting), nil
}

// classify looks the purpose up and finds the data class of the action: that of what went into it or
// that of its target, whichever needs more protection.
func (q *inquiry) classify() (Reason, error) {
	current, err := q.Catalogues.Catalogue()
	if err != nil {
		return "", err
	}
	purpose, known := current.Purpose(q.declaration.Purpose)
	// No token gives an agent a purpose that is only for people. A test says its purpose itself.
	if !known || q.acting.Tested && !purpose.AgentsAllowed {
		return UnknownPurpose, nil
	}
	reached, known := current.Class(q.target.DataClass)
	used, declared := current.Class(q.class)
	switch {
	case !known || (!declared && q.class != ""):
		return UnknownDataClass, nil
	case !declared || used.Rank < reached.Rank:
		q.class = reached.ID
	}
	return "", nil
}

// mayDo asks K03. Only a person owns a target; what a service account may do is said by the rules of its area.
func (q *inquiry) mayDo(ctx context.Context) (bool, error) {
	area := q.target.Area
	attributes := map[string]any{"kind": q.target.Kind, "data_class": q.target.DataClass}
	if q.target.Own() {
		area = q.declaration.Area
		if q.declaration.Principal.IsPerson() {
			attributes["owner"] = q.declaration.Principal
		}
	}
	attributes["area"] = area
	q.question.Action, q.question.DataClass = q.kind.Name, q.class
	q.question.Resource = decision.Resource{Type: targetType, ID: q.target.Name, Attributes: attributes}
	q.question.AmountCents = q.parameters.AmountCents()
	decided, err := q.Rights.Decide(ctx, q.question)
	q.access, q.declaration.Decision.Access = decided, decided.Evidence
	if !decided.Allowed() {
		q.declaration.Decision.Rules = decided.Rules
	}
	return decided.Allowed(), err
}

// fits asks K16.
func (q *inquiry) fits(ctx context.Context) (bool, error) {
	room, err := q.Limits.Reserve(ctx, Needs{
		Quantities: q.parameters.Quantities(), Recipients: q.parameters.Recipients(),
		Target: q.target.Name, Tool: q.target.Tool,
	})
	q.declaration.Reservation = room.Reservation
	q.declaration.Decision.Rules, q.declaration.Decision.Limits = room.Short, room.Evidence
	return room.Reservation != "", err
}

// obeys asks the rules in force. A referral is no denial.
func (q *inquiry) obeys(ctx context.Context) (bool, error) {
	book, err := q.Books.InForce(ctx, q.declaration.Area)
	if err != nil {
		return false, err
	}
	earlier, err := q.Records.Earlier(ctx, q.declaration)
	if err != nil {
		return false, err
	}
	if q.referrals, err = q.Records.Referrals(ctx, q.declaration.Bound()); err != nil {
		return false, err
	}
	confirmed, covered := q.confirmed()
	if err := q.judge(ctx, book, earlier, covered); err != nil {
		return false, err
	}
	if err := q.verdict.Unanswered(); err != nil {
		q.Log.ErrorContext(ctx, "rules without an answer deny an action", "run", q.declaration.Run, "error", err)
	}
	decided := &q.declaration.Decision
	if slices.ContainsFunc(covered, func(rule string) bool { return slices.Contains(q.verdict.Rules, rule) }) {
		decided.Referral = confirmed
	}
	decided.Facts, err = q.facts.Hash()
	return q.verdict.Result != rulebook.Deny, err
}

// judge searches the content and asks the rules of a book.
func (q *inquiry) judge(
	ctx context.Context, book *rulebook.Book, earlier []rulebook.Past, confirmed []string,
) (err error) {
	q.facts = q.Detector.Facts(detect.Content{Recipients: q.parameters.Recipients(), Texts: q.parameters.Texts()})
	q.verdict, err = book.Decide(ctx, q.input(earlier), confirmed)
	if err != nil {
		return err
	}
	q.declaration.Decision.Rules, q.declaration.Decision.Rulebook = q.verdict.Rules, book.Version
	return nil
}

// input is what the rules see.
func (q *inquiry) input(earlier []rulebook.Past) rulebook.Input {
	declared := q.declaration
	return rulebook.Input{
		Action: rulebook.Action{
			Type: declared.Action, Mode: q.kind.Mode, Target: declared.Target,
			Parameters: q.parameters.JSON(), Facts: q.facts,
		},
		Time: wire.At(q.Now()), Tool: declared.Tool, Area: declared.Area, Purpose: declared.Purpose,
		DataClass: q.class, Principal: declared.Principal, Agent: q.acting.Agent, Autonomy: string(q.acting.Autonomy),
		Access:  rulebook.Access{PolicyVersion: q.access.PolicyVersion, Rules: q.access.Rules},
		History: earlier, Missing: q.missing,
	}
}

// confirmed returns the last referral that a person has confirmed for the action, with its rules.
func (q *inquiry) confirmed() (wire.ID, []string) {
	for _, each := range q.referrals {
		if rules := each.Covers(q.declaration.Bound(), q.Now()); len(rules) > 0 {
			return each.ID, rules
		}
	}
	return "", nil
}
