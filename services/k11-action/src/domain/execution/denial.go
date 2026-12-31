// What happens when the rules forbid an action between the decision and its execution (K11 LLD 4).

package execution

import (
	"context"
	"fmt"

	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/detect"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// recant takes back that the action is allowed. It ends the attempt as a denial at once would have done,
// because the same action would get the same answer again. What it returns is always an error.
func (j *job) recant(
	ctx context.Context, book string, verdict rulebook.Verdict, facts detect.Facts,
) error {
	hash, err := facts.Hash()
	if err != nil {
		return err
	}
	denied := j.declared
	denied.State, denied.Reservation = declaration.Denied, ""
	denied.Decision = declaration.Decision{
		Result: rulebook.Deny, Step: declaration.StepRules, Rules: verdict.Rules, Rulebook: book, Facts: hash,
	}
	made := &denied.Decision
	if made.Evidence, made.StepEvidence, err = j.Decisions.Decided(ctx, denied); err != nil {
		return err
	}
	if err := j.Records.Recant(ctx, denied); err != nil {
		return err
	}
	j.endToken(ctx, j.declared)
	if j.declared.Reservation != "" {
		j.Limits.Release(ctx, j.declared.Reservation)
	}
	return fmt.Errorf("%w: rules forbid its content by now", declaration.ErrDenied)
}

// endToken ends an action token that nobody shall use any more. K11 does not use it either, so when K19
// does not answer, it only ends later.
func (e *Executor) endToken(ctx context.Context, of declaration.Declaration) {
	if _, err := e.Tokens.Spent(ctx, of.Token.ID); err != nil {
		e.Log.WarnContext(ctx, "an action token that nobody may use lives until its end", "run", of.Run, "error", err)
	}
}
