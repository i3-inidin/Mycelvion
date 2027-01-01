// What K11 would say about an action (K11 LLD 3.6). A dry run asks K04, the rules and the adapter of the tool, but
// neither K03 nor K16 nor K19, and leaves nothing behind. It is no permission.

package declaration

import (
	"context"
	"encoding/json/jsontext"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/detect"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// Trial is an action that somebody wants to know about.
type Trial struct {
	Action string
	// Tool is the name of the tool with its version.
	Tool   string
	Target string
	// Parameters are missing as long as nobody knows them.
	Parameters jsontext.Value
	// DataClass is empty as long as nobody knows what goes into the action.
	DataClass string

	// Run is the one in which the action would be declared, and the others say for whom.
	Run       wire.ID
	Principal wire.Pseudonym
	Acting    Actor
	Area      wire.Area
	Purpose   string
}

// Preview is what K11 would say.
type Preview struct {
	Result rulebook.Result
	// Step is the step that denies the action, empty for every other result, and Reason says why at
	// StepValidation.
	Step   Step
	Reason Reason
	// Complete says that the rules were asked. The rest is there only then.
	Complete bool
	Rules    []string
	Rulebook string
	// Unchecked is what the dry run did not know although it counts. Deny holds whatever it turns out to be,
	// and with every other result the declaration can still be denied for it, or referred to a person.
	Unchecked []rulebook.Member
	// Parameters are in their normal form, and Params is their hash.
	Parameters jsontext.Value
	Params     wire.Hash
	Facts      detect.Facts
}

// Preview tries an action. Like a declaration it gets an error when its parameters do not fit.
func (d *Desk) Preview(ctx context.Context, trial Trial) (Preview, error) {
	ctx, cancel := inTime(ctx)
	defer cancel()
	made, err := d.try(ctx, trial)
	if err != nil {
		return Preview{}, late(ctx, err)
	}
	return made, nil
}

// try does what Preview says, as long as there is time.
func (d *Desk) try(ctx context.Context, trial Trial) (Preview, error) {
	now := d.Now()
	q := &inquiry{Desk: d, acting: trial.Acting, class: trial.DataClass, declaration: Declaration{
		ID: wire.NewID(), Created: now, Run: trial.Run, Area: trial.Area, Purpose: trial.Purpose,
		Principal: trial.Principal, Acting: trial.Acting.Agent,
		Action: trial.Action, Tool: trial.Tool, Target: trial.Target,
	}}
	if trial.DataClass == "" {
		q.missing = append(q.missing, rulebook.MemberDataClass)
	}
	if err := q.recognise(trial.Parameters); err != nil {
		return Preview{}, err
	}
	reason, err := q.flaw(ctx)
	switch {
	case err != nil:
		return Preview{}, err
	case reason != "":
		return Preview{Result: rulebook.Deny, Step: StepValidation, Reason: reason}, nil
	case trial.Parameters == nil:
		return Preview{Result: rulebook.Allow}, nil
	}
	return q.foresee(ctx)
}

// recognise finds the type of the action, and the normal form of its parameters if they are known. What no
// declaration of the type can pass is refused in both cases.
func (q *inquiry) recognise(parameters jsontext.Value) error {
	if parameters != nil {
		return q.understand(parameters)
	}
	kind, known := q.Types.Type(q.declaration.Action)
	if !known {
		return nil
	}
	q.kind = kind
	return isBuilt(kind)
}

// foresee asks the rules. What a person has confirmed before does not count here, so the result says whether
// the rules want somebody to look at the action.
func (q *inquiry) foresee(ctx context.Context) (Preview, error) {
	book, err := q.Books.InForce(ctx, q.declaration.Area)
	if err != nil {
		return Preview{}, err
	}
	earlier, err := q.Records.Earlier(ctx, q.declaration)
	if err != nil {
		return Preview{}, err
	}
	// The action is declared at another time, perhaps on another day.
	q.missing = append(q.missing, rulebook.MemberAccess, rulebook.MemberTime)
	if q.acting.Open {
		q.missing = append(q.missing, rulebook.MemberAutonomy)
	}
	if q.acting.Tested {
		q.missing = append(q.missing, rulebook.MemberAgent)
	}
	if err := q.judge(ctx, book, earlier, nil); err != nil {
		return Preview{}, err
	}
	if err := q.verdict.TooLate(); err != nil {
		return Preview{}, err
	}
	if err := q.verdict.Unanswered(); err != nil {
		q.Log.WarnContext(ctx, "rules without an answer in a dry run", "run", q.declaration.Run, "error", err)
	}
	made := Preview{
		Result: q.verdict.Result, Complete: true, Rules: q.verdict.Rules, Rulebook: book.Version,
		Parameters: q.parameters.JSON(), Params: q.parameters.Hash(), Facts: q.facts,
		Unchecked: q.verdict.Open,
	}
	if made.Result == rulebook.Deny {
		made.Step = StepRules
		return made, nil
	}
	if err := q.canBeSent(ctx); err != nil {
		return Preview{}, err
	}
	return made, nil
}
