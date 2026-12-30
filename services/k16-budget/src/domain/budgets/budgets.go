// Package budgets decides in which budgets a cost counts, whether it still fits, and what others
// have to hear about a budget (K16 LLD 3.1 and 3.4).
package budgets

import (
	"errors"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
)

// ErrNoRoom says that a cost does not fit into one of the hard budgets it belongs to.
var ErrNoRoom = errors.New("the amount does not fit into a budget")

// Scope says for whom a budget is.
type Scope string

// The scopes of k16.budget.v1.
const (
	Area  Scope = "area"
	Group Scope = "group"
	User  Scope = "user"
	Agent Scope = "agent"
)

// members begins the subject of a user budget that every member of a group has for themselves.
const members = "group:"

// Budget is an amount for a period.
type Budget struct {
	ID         wire.ID
	Area       wire.Area
	Scope      Scope
	Subject    string
	Amount     money.Amount
	Period     periods.Length
	Hard       bool
	Thresholds []int
}

// Attribution says to whom a cost belongs.
type Attribution struct {
	Area      wire.Area
	Principal wire.Pseudonym
	// Agent is empty when no agent acts.
	Agent wire.Pseudonym
	// Groups are those of a person.
	Groups []string
}

// OfGroup returns the group whose members a budget is for, all together or each for themselves.
func (b Budget) OfGroup() (string, bool) {
	switch b.Scope {
	case Group:
		return b.Subject, true
	case User:
		return strings.CutPrefix(b.Subject, members)
	default:
		return "", false
	}
}

// GroupsOf returns the groups that budgets are for, in the order of their names.
func GroupsOf(all []Budget) []string {
	var found []string
	for _, each := range all {
		if group, ofGroup := each.OfGroup(); ofGroup && !slices.Contains(found, group) {
			found = append(found, group)
		}
	}
	slices.Sort(found)
	return found
}

// Counts reports whether the costs of somebody count in the budget, and in whose counter. In a user
// budget that is the principal's own; the others have one counter, whose name is empty.
func (b Budget) Counts(costs Attribution) (member string, applies bool) {
	if b.Area != costs.Area {
		return "", false
	}
	group, ofGroup := b.OfGroup()
	inGroup := ofGroup && slices.Contains(costs.Groups, group)
	switch b.Scope {
	case Area:
		return "", true
	case Group:
		return "", inGroup
	case User:
		return string(costs.Principal), inGroup || b.Subject == string(costs.Principal)
	default:
		return "", costs.Agent != "" && b.Subject == string(costs.Agent)
	}
}

// NeedsPeople reports whether it depends on the people behind the amount who may know it. That is so
// for groups and agents.
func (b Budget) NeedsPeople() bool { return b.Scope == Group || b.Scope == Agent }

// Shows reports whether others may know how much is used: never in a budget of people, and in one of
// a group or an agent when enough people are behind the amount (K16 LLD 4).
func (b Budget) Shows(count Count, least people.Least) bool {
	if b.NeedsPeople() {
		return least.Shows(len(count.People))
	}
	return b.Scope == Area
}

// Fits reports whether an amount still fits into the budget. A soft one refuses nothing.
func (b Budget) Fits(count Count, amount money.Amount) bool {
	return !b.Hard || count.Used+count.Reserved+amount <= b.Amount
}

// Reached returns the thresholds that the used amount has reached and that are not announced yet.
func (b Budget) Reached(count Count) []int {
	return slices.DeleteFunc(slices.Clone(b.Thresholds), func(percent int) bool {
		return !b.hasUsed(count, percent) || slices.Contains(count.Announced, percent)
	})
}

// IsExhausted reports whether a hard budget has refused something in the period or is used up.
func (b Budget) IsExhausted(count Count) bool {
	return b.Hard && (count.Exhausted || count.Used >= b.Amount)
}

// Adjust returns a count after the budget was changed: what was announced under the old amount and
// is no longer true will be announced again.
func (b Budget) Adjust(count Count) Count {
	count.Announced = slices.DeleteFunc(slices.Clone(count.Announced), func(percent int) bool {
		return !b.hasUsed(count, percent) || !slices.Contains(b.Thresholds, percent)
	})
	count.Exhausted = count.Exhausted && b.Hard && count.Used >= b.Amount
	return count
}

// hasUsed reports whether so many percent of the budget are used.
func (b Budget) hasUsed(count Count, percent int) bool {
	return count.Used > 0 && count.Used*100 >= b.Amount*money.Amount(percent)
}

// Count is what counts in a budget in one period.
type Count struct {
	Used     money.Amount
	Reserved money.Amount
	// Announced are the thresholds that others know to be reached.
	Announced []int
	// Exhausted says that others know that the budget refuses.
	Exhausted bool
	// People are the first people whose costs are in it, as many as a figure needs, if the budget
	// needs them.
	People []string
}
