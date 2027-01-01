// What follows from the steps: a denial, a question to a person, or an action token (K11 LLD 3.1, 3.3 and
// 3.4).

package declaration

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// deny ends the attempt: the same action would get the same answer.
func (q *inquiry) deny(ctx context.Context, step Step) error {
	decided := &q.declaration.Decision
	decided.Result, decided.Step, decided.Referral = rulebook.Deny, step, ""
	q.declaration.State = Denied
	return q.end(ctx, nil)
}

// refer asks a person. Somebody may have been asked about the same action already.
func (q *inquiry) refer(ctx context.Context) error {
	now, bound := q.Now(), q.declaration.Bound()
	var rules, reasons []string
	validity := referral.Patience
	for _, rule := range q.verdict.Deciding {
		rules, reasons = append(rules, rule.Name()), append(reasons, rule.Title)
		validity = min(validity, cmp.Or(time.Duration(rule.ApprovalMinutes)*time.Minute, referral.Standard))
	}
	facts, err := wire.Canonical(q.facts)
	if err != nil {
		return fmt.Errorf("write the facts for a person: %w", err)
	}
	opened := &referral.Referral{
		ID: wire.NewID(), Declaration: q.declaration.ID, Run: q.declaration.Run, Bound: bound,
		Rules: rules, Reasons: reasons, Parameters: q.parameters.JSON(), Facts: facts, Validity: validity,
		State: referral.Pending, Created: now, Expires: now.Add(referral.Patience),
	}
	decided := &q.declaration.Decision
	decided.Result, decided.Step, decided.Referral = rulebook.Refer, StepRules, opened.ID
	for _, each := range q.referrals {
		if each.Asks(bound, rules, now) {
			decided.Referral, opened = each.ID, nil
			break
		}
	}
	q.declaration.State = Referred
	return q.end(ctx, opened)
}

// end proves and stores a decision after which nothing is done. K16 gets its room back: a declaration
// after a referral asks again. What is proven is stored even when the time for the decision is over by then.
func (q *inquiry) end(ctx context.Context, opened *referral.Referral) error {
	if err := q.prove(ctx); err != nil {
		return err
	}
	ctx, cancel := storing(ctx)
	defer cancel()
	held := q.declaration.Reservation
	q.declaration.Reservation = ""
	if err := q.Records.End(ctx, q.declaration, opened); err != nil {
		q.declaration.Reservation = held
		return err
	}
	if held != "" {
		q.Limits.Release(ctx, held)
	}
	return nil
}

// allow gets the action token. The decision is in the evidence chain before, and the token leaves K11
// only when it is stored with the declaration.
func (q *inquiry) allow(ctx context.Context) error {
	q.declaration.Decision.Result = rulebook.Allow
	if err := q.prove(ctx); err != nil {
		return err
	}
	token, err := q.Tokens.Issue(ctx, Order{
		Call: q.call, Declaration: q.declaration, Mode: q.kind.Mode, Lifetime: q.kind.Lifetime,
		Question: q.question, Access: q.access,
	})
	if errors.Is(err, ErrDenied) {
		// The decision rests on what K03 has told K19. Which of its rules says no by now is only in that entry.
		q.declaration.Decision.Rules, q.declaration.Decision.Access = nil, wire.EvidenceRef{}
		if refused, named := errors.AsType[*DeniedError](err); named {
			q.declaration.Decision.Access = refused.Access
		}
		return q.deny(ctx, StepAccess)
	}
	if err != nil {
		return err
	}
	q.declaration.State, q.declaration.Token = Allowed, token
	// K19 gives no second token for the attempt, so this one is stored whether or not there still is time.
	still, cancel := storing(ctx)
	defer cancel()
	if err := q.Records.End(still, q.declaration, nil); err != nil {
		q.discard(ctx, token.ID)
		return err
	}
	return nil
}

// discard ends a token that nobody will get.
func (q *inquiry) discard(ctx context.Context, token wire.ID) {
	ctx, cancel := afterwards(ctx)
	defer cancel()
	if _, err := q.Tokens.Revoke(ctx, token); err != nil {
		q.Log.WarnContext(ctx, "an action token that nobody has got lives until its end", "run", q.declaration.Run,
			"error", err)
	}
}

// prove writes the decision into the evidence chain.
func (q *inquiry) prove(ctx context.Context) error {
	decided := &q.declaration.Decision
	var err error
	decided.Evidence, decided.StepEvidence, err = q.Proofs.Decided(ctx, q.declaration)
	return err
}
