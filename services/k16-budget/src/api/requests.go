// What the operations have in common: who is behind a request, reading it, the rights of an
// administrator, and refusing.

package api

import (
	"context"
	"errors"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/limits"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reports"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reservations"
)

// The actions of K03 on the costs of an area.
const (
	readCosts   = "cost.read"
	manageCosts = "cost.manage"
)

// Rights asks K03 about the person behind the call; decision.Client does.
type Rights interface {
	// Require returns an error when K03 denies the action.
	Require(ctx context.Context, question decision.Question) error
}

// Proofs writes into the evidence chain; evidence.Writer does.
type Proofs interface {
	Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error)
}

// refusals has the errors of the contract for what the domain refuses. A caller learns why only where
// the request itself is wrong; everything else is in the log.
var refusals = []struct {
	cause error
	code  string
	told  bool
}{
	{budgets.ErrNoRoom, "forbidden.budget", false},
	{budgets.ErrUnknown, "invalid.not_found", false},
	{budgets.ErrExists, "conflict.exists", false},
	{budgets.ErrSubject, "invalid.request", true},
	{limits.ErrUnknown, "invalid.not_found", false},
	{limits.ErrExists, "conflict.exists", false},
	{limits.ErrKey, "invalid.request", true},
	{limits.ErrIncomplete, "invalid.request", true},
	{limits.ErrTooMany, "invalid.request", true},
	{reports.ErrRange, "invalid.request", true},
	{reservations.ErrUnknown, "forbidden.reservation", false},
	{reservations.ErrContradiction, "conflict.state", false},
	{reservations.ErrUnfit, "invalid.request", true},
}

// refusal returns the error of the contract for an error of the domain, and any other as it is.
func refusal(err error) error {
	for _, each := range refusals {
		if !errors.Is(err, each.cause) {
			continue
		}
		if each.told {
			return Catalogue.New(each.code, problem.WithDetail(err.Error()), problem.WithCause(err))
		}
		return Catalogue.New(each.code, problem.WithCause(err))
	}
	return err
}

// read reads a body. The contract calls 30.0 a whole number; here it is one that cannot be read.
func read(request *server.Request, into any) error {
	if err := request.Decode(into); err != nil {
		return Catalogue.New("invalid.request",
			problem.WithDetail("a value in the body cannot be read"), problem.WithCause(err))
	}
	return nil
}

// component returns the component that calls, e.g. k10 for each of its units.
func component(request *server.Request) string {
	number, _, _ := strings.Cut(request.Call.Caller, "-")
	return number
}

// attribution returns to whom the token of a call assigns its cost.
func attribution(request *server.Request) budgets.Attribution {
	token := request.Call.Token
	costs := budgets.Attribution{Area: token.Area, Principal: token.Subject}
	if agent, acts := token.Agent(); acts {
		costs.Agent = agent
	}
	return costs
}

// require returns an error unless K03 allows an action on the costs of an area.
func require(ctx context.Context, rights Rights, action string, area wire.Area) error {
	return rights.Require(ctx, decision.Question{Action: action, Resource: decision.Resource{
		Type: "CostScope", ID: string(area), Attributes: map[string]any{"area": area},
	}})
}

// prove writes an entry of its own about a change.
func prove(ctx context.Context, proofs Proofs, kind string, fields map[string]any) error {
	_, err := proofs.Write(ctx, evidence.Entry{Type: kind, Key: string(wire.NewID()), Fields: fields})
	return err
}
