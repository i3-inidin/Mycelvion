// Administration of budgets (K16 LLD 4 and 4.1; operations listBudgets, createBudget, changeBudget and
// deleteBudget).

package api

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
)

const (
	hard = "hard"
	// currency is the only one of an installation (K16 LLD 2.1).
	currency = "EUR"
)

// provenBudget proves a change of a budget and answers the request. A change that cannot be proven does
// not take place.
type provenBudget = func(ctx context.Context, changed budgets.Budget) (*server.Answer, error)

// BudgetBook keeps the budgets of the areas; postgres.Ledger does.
type BudgetBook interface {
	BudgetsIn(ctx context.Context, area wire.Area) ([]budgets.State, error)
	// BudgetsOf returns the budgets that apply to somebody, with what that one alone has used.
	BudgetsOf(ctx context.Context, somebody budgets.Attribution) ([]budgets.State, error)
	CreateBudget(
		ctx context.Context, request *server.Request, wanted budgets.Budget, prove provenBudget,
	) (*server.Answer, error)
	ChangeBudget(
		ctx context.Context, request *server.Request, change budgets.Change, prove provenBudget,
	) (*server.Answer, error)
	DeleteBudget(
		ctx context.Context, request *server.Request, area wire.Area, id wire.ID, prove provenBudget,
	) (*server.Answer, error)
}

// Budgets returns the handlers of the administration of budgets. Amounts of groups and agents are shown
// when at least so many people are behind them.
func Budgets(book BudgetBook, rights Rights, proofs Proofs, least people.Least) server.Handlers {
	answers := &budgetAnswers{book, rights, proofs, least}
	return server.Handlers{
		"listBudgets": answers.list, "createBudget": answers.create,
		"changeBudget": answers.change, "deleteBudget": answers.remove,
	}
}

// budgetAnswers answers the operations on budgets.
type budgetAnswers struct {
	book   BudgetBook
	rights Rights
	proofs Proofs
	least  people.Least
}

// budget is Budget of the contract. What is used, reserved and exhausted is there only in a list.
type budget struct {
	ID         wire.ID        `json:"id,omitzero"`
	Area       wire.Area      `json:"area"`
	Scope      budgets.Scope  `json:"scope"`
	Subject    string         `json:"subject"`
	Amount     money.Amount   `json:"amount_cents"`
	Currency   string         `json:"currency"`
	Period     periods.Length `json:"period"`
	Kind       string         `json:"kind"`
	Thresholds []int          `json:"thresholds"`
	Used       *money.Amount  `json:"used_cents,omitzero"`
	Reserved   *money.Amount  `json:"reserved_cents,omitzero"`
	Exhausted  *bool          `json:"exhausted,omitzero"`
}

// define returns a budget as the contract has it, without its state.
func define(found budgets.Budget) budget {
	return budget{
		ID: found.ID, Area: found.Area, Scope: found.Scope, Subject: found.Subject, Amount: found.Amount,
		Currency: currency, Period: found.Period, Kind: found.Kind(), Thresholds: found.Thresholds,
	}
}

// list answers listBudgets. Everybody may see how much they have used themselves; what an area, a group
// or an agent has used needs the right to read costs.
func (a *budgetAnswers) list(ctx context.Context, request *server.Request) (*server.Answer, error) {
	token := request.Call.Token
	if request.Query.Get("mine") == "true" {
		own, err := a.book.BudgetsOf(ctx, budgets.Attribution{Area: token.Area, Principal: token.Subject})
		if err != nil {
			return nil, err
		}
		return listed(own, func(budgets.State) (bool, bool) { return true, true }), nil
	}
	if err := require(ctx, a.rights, readCosts, token.Area); err != nil {
		return nil, err
	}
	all, err := a.book.BudgetsIn(ctx, token.Area)
	if err != nil {
		return nil, err
	}
	return listed(all, func(state budgets.State) (bool, bool) {
		return state.Shows(state.Count, a.least), state.Scope != budgets.User
	}), nil
}

// listed answers with budgets in a fixed order. The caller says of each whether its amounts are shown,
// and whether it is shown that it is exhausted.
func listed(states []budgets.State, shows func(state budgets.State) (amounts, exhausted bool)) *server.Answer {
	slices.SortFunc(states, func(a, b budgets.State) int {
		return cmp.Or(cmp.Compare(a.Scope, b.Scope), cmp.Compare(a.Subject, b.Subject),
			cmp.Compare(a.Period, b.Period), cmp.Compare(a.Kind(), b.Kind()))
	})
	list := make([]budget, len(states))
	for index, state := range states {
		list[index] = define(state.Budget)
		amounts, exhausted := shows(state)
		if amounts {
			list[index].Used, list[index].Reserved = &state.Count.Used, &state.Count.Reserved
		}
		if exhausted {
			is := state.IsExhausted(state.Count)
			list[index].Exhausted = &is
		}
	}
	return server.JSON(http.StatusOK, list)
}

// create answers createBudget.
func (a *budgetAnswers) create(ctx context.Context, request *server.Request) (*server.Answer, error) {
	wanted := budget{Area: request.Call.Token.Area, Thresholds: []int{80, 100}}
	if err := read(request, &wanted); err != nil {
		return nil, err
	}
	if err := require(ctx, a.rights, manageCosts, wanted.Area); err != nil {
		return nil, err
	}
	made := budgets.Budget{
		ID: wire.NewID(), Area: wanted.Area, Scope: wanted.Scope, Subject: wanted.Subject, Amount: wanted.Amount,
		Period: wanted.Period, Hard: wanted.Kind == hard, Thresholds: slices.Sorted(slices.Values(wanted.Thresholds)),
	}
	if err := made.Check(); err != nil {
		return nil, refusal(err)
	}
	answer, err := a.book.CreateBudget(ctx, request, made, a.proving("created", http.StatusCreated))
	return answer, refusal(err)
}

// change answers changeBudget.
func (a *budgetAnswers) change(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted struct {
		Amount     *money.Amount `json:"amount_cents"`
		Kind       string        `json:"kind"`
		Thresholds []int         `json:"thresholds"`
	}
	if err := read(request, &wanted); err != nil {
		return nil, err
	}
	area := request.Call.Token.Area
	if err := require(ctx, a.rights, manageCosts, area); err != nil {
		return nil, err
	}
	change := budgets.Change{Area: area, ID: wire.ID(request.Path["budget"]), Amount: wanted.Amount}
	if wanted.Kind != "" {
		refuses := wanted.Kind == hard
		change.Hard = &refuses
	}
	if wanted.Thresholds != nil {
		change.Thresholds = append([]int{}, slices.Sorted(slices.Values(wanted.Thresholds))...)
	}
	answer, err := a.book.ChangeBudget(ctx, request, change, a.proving("changed", http.StatusOK))
	return answer, refusal(err)
}

// remove answers deleteBudget.
func (a *budgetAnswers) remove(ctx context.Context, request *server.Request) (*server.Answer, error) {
	area := request.Call.Token.Area
	if err := require(ctx, a.rights, manageCosts, area); err != nil {
		return nil, err
	}
	id := wire.ID(request.Path["budget"])
	answer, err := a.book.DeleteBudget(ctx, request, area, id, a.proving("deleted", http.StatusNoContent))
	return answer, refusal(err)
}

// proving returns what proves a change of a budget and answers with a status.
func (a *budgetAnswers) proving(change string, status int) provenBudget {
	return func(ctx context.Context, changed budgets.Budget) (*server.Answer, error) {
		if err := prove(ctx, a.proofs, "k16.budget", changed.Proof(change)); err != nil {
			return nil, err
		}
		if status == http.StatusNoContent {
			return server.Empty(status), nil
		}
		return server.JSON(status, define(changed)), nil
	}
}
