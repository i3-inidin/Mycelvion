// Refusals of the domain as errors of the contract.

package api

import (
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/actiontype"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// refusals has the code of the contract for what the domain refuses. The cause is in the log; the caller
// learns the class.
var refusals = []struct {
	cause error
	code  string
}{
	{declaration.ErrStep, "forbidden.step"},
	{declaration.ErrStepUsed, "conflict.step_used"},
	{declaration.ErrBusy, "conflict.declaration_state"},
	{declaration.ErrOvertaken, "conflict.declaration_state"},
	{declaration.ErrState, "conflict.declaration_state"},
	{declaration.ErrOtherRequest, "conflict.idempotency"},
	{declaration.ErrUnknown, "invalid.not_found"},
	{declaration.ErrNotBuilt, "unavailable.not_built"},
	{declaration.ErrLate, "unavailable.deadline"},
	{declaration.ErrDenied, "forbidden.denied"},
	{execution.ErrToken, "forbidden.action_token"},
	{execution.ErrSending, "conflict.execution_running"},
	{rulebook.ErrNotAllowed, "forbidden.denied"},
	{rulebook.ErrNoDocument, "invalid.not_found"},
}

// refusal returns the error of the contract for an error of the domain, and any other as it is. When the
// domain refuses because another component did, that one stays the origin (ADR-0042).
func refusal(err error) error {
	if fault, found := errors.AsType[*actiontype.Fault](err); found {
		return invalid("invalid.parameters", fault)
	}
	if errors.Is(err, rulebook.ErrTooLong) {
		return Catalogue.New("unavailable.rule_time", problem.WithDetail(err.Error()), problem.WithCause(err))
	}
	for _, each := range refusals {
		if !errors.Is(err, each.cause) {
			continue
		}
		refused := Catalogue.New(each.code, problem.WithCause(err))
		if passedOn, found := problem.As(err); found {
			refused.Origin, refused.Hops = passedOn.Origin, passedOn.Hops
		}
		return refused
	}
	return err
}

// invalid returns an error that tells the caller what is wrong with its request.
func invalid(code string, why error) error {
	return Catalogue.New(code, problem.WithDetail(why.Error()), problem.WithCause(why))
}
