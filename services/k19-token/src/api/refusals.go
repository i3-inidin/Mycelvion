// Refusals of the domain as errors of the contract.

package api

import (
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/decisions"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/issuing"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/tokens"
)

// refusals has the code of the contract for what the domain refuses. The cause is in the log; the
// caller learns the class.
var refusals = []struct {
	cause error
	code  string
}{
	{decisions.ErrRefused, "forbidden.decision"},
	{issuing.ErrReservation, "forbidden.reservation"},
	{tokens.ErrTooLate, "forbidden.too_late"},
	{issuing.ErrRetry, "invalid.request"},
	{ledger.ErrOtherRequest, "conflict.idempotency"},
	{ledger.ErrStepTaken, "conflict.step_taken"},
	{ledger.ErrUnresolved, "conflict.outcome_unresolved"},
	{ledger.ErrOver, "conflict.token_state"},
	{ledger.ErrExpired, "conflict.token_state"},
	{ledger.ErrUnknown, "invalid.not_found"},
}

// decode reads the body of a request. The contract allows a hash of any length, so a body can match it and
// still name one that cannot be. That is a fault of the caller.
func decode(request *server.Request, into any) error {
	if err := request.Decode(into); err != nil {
		return Catalogue.New("invalid.request", problem.WithCause(err))
	}
	return nil
}

// refusal returns the error of the contract for an error of the domain, and any other as it is. When the
// domain refuses because another component did, that one stays the origin (ADR-0042).
func refusal(err error) error {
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
