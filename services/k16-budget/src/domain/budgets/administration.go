// Budgets as administrators set and change them (K16 LLD 4.1).

package budgets

import (
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
)

// What can be wrong with what an administrator wants.
var (
	// ErrUnknown says that the area has no such budget.
	ErrUnknown = errors.New("the area has no such budget")
	// ErrExists says that a budget for the same subject, period and kind is there already.
	ErrExists = errors.New("the area has a budget for the same subject, period and kind already")
	// ErrSubject says that the subject is none of the scope, so nothing would ever count in the budget.
	ErrSubject = errors.New("the subject does not belong to the scope")
)

// Check returns an error when no cost could count in the budget. Whether a person, a group or an agent
// exists is not known here.
func (b Budget) Check() error {
	fits, wanted := true, ""
	switch subject := wire.Pseudonym(b.Subject); b.Scope {
	case Area:
		fits, wanted = b.Subject == string(b.Area), "the area itself"
	case User:
		group, everybody := b.OfGroup()
		_, malformed := wire.ParsePseudonym(b.Subject)
		single := malformed == nil && !subject.IsAgent()
		fits, wanted = everybody && group != "" || single, "a pseudonym that is not of an agent, or group:<id>"
	case Agent:
		_, malformed := wire.ParsePseudonym(b.Subject)
		fits, wanted = malformed == nil && subject.IsAgent(), "the pseudonym of an agent"
	}
	if !fits {
		return fmt.Errorf("%w: a budget with the scope %s needs %s", ErrSubject, b.Scope, wanted)
	}
	return nil
}

// Kind says in the word of the contract whether the budget refuses what does not fit.
func (b Budget) Kind() string {
	if b.Hard {
		return "hard"
	}
	return "soft"
}

// Proof returns what the evidence chain says about something that has happened to the budget (type
// k16.budget). It names the budget and never the subject, which can be a person.
func (b Budget) Proof(change string) map[string]any {
	return map[string]any{
		"budget": b.ID, "change": change, "scope": b.Scope, "kind": b.Kind(), "period": b.Period,
		"amount_cents": b.Amount,
	}
}

// Change is what becomes different in a budget of an area. What is nil stays as it is.
type Change struct {
	Area       wire.Area
	ID         wire.ID
	Amount     *money.Amount
	Hard       *bool
	Thresholds []int
}

// Apply returns the budget as it is after the change.
func (c Change) Apply(budget Budget) Budget {
	if c.Amount != nil {
		budget.Amount = *c.Amount
	}
	if c.Hard != nil {
		budget.Hard = *c.Hard
	}
	if c.Thresholds != nil {
		budget.Thresholds = c.Thresholds
	}
	return budget
}

// State is a budget with what counts in it in the running period.
type State struct {
	Budget

	Count Count
}

// Share returns which part of the amount is used. A budget of nothing is used up from the start.
func (s State) Share() float64 {
	if s.Amount == 0 {
		return 1
	}
	return float64(s.Count.Used) / float64(s.Amount)
}
