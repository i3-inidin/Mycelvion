// Operations that see and end tokens (K19 LLD 5): getTokenState, revoke, listRevocations and revokeBulk.
// They need only the database, and they answer during a halt too, because they are part of it.

package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

// DuringHalt names the operations that a halt does not stop.
var DuringHalt = []string{"getTokenState", "revoke", "listRevocations", "revokeBulk"}

// reasons says which component gives which reason, so that no entry says that K14 has halted what K11
// has withdrawn.
var reasons = map[string]revocations.Reason{"k11": revocations.Withdrawn, "k14": revocations.Halt}

// Ledger keeps the tokens; postgres.Ledger does.
type Ledger interface {
	Find(ctx context.Context, id wire.ID) (ledger.Token, error)
	// Revoke ends the open tokens a revocation is about and returns how many.
	Revoke(ctx context.Context, taken revocations.Revocation) (int, error)
	// Revoked returns the epoch and the revoked tokens that have not expired yet.
	Revoked(ctx context.Context) (epoch int64, revoked []wire.ID, err error)
}

// Stopping returns the handlers of the operations that see and end tokens. The clock is that of the
// ledger.
func Stopping(kept Ledger, now func() time.Time) server.Handlers {
	answers := &stopping{kept, now}
	return server.Handlers{
		"getTokenState": answers.state, "revoke": answers.revoke,
		"listRevocations": answers.list, "revokeBulk": answers.revokeBulk,
	}
}

// stopping answers the operations that see and end tokens.
type stopping struct {
	ledger Ledger
	now    func() time.Time
}

// tokenState is TokenState of the contract.
type tokenState struct {
	ID      wire.ID            `json:"jti"`
	State   ledger.State       `json:"state"`
	Reason  revocations.Reason `json:"reason,omitzero"`
	Epoch   int64              `json:"epoch"`
	Expires wire.Timestamp     `json:"expires"`
}

// describe returns what others see of a token at a moment.
func describe(found ledger.Token, now time.Time) tokenState {
	return tokenState{
		ID: found.Claims.ID, State: found.StateAt(now), Reason: found.Reason,
		Epoch: found.Claims.Epoch, Expires: wire.At(found.Claims.End()),
	}
}

// state answers getTokenState.
func (s *stopping) state(ctx context.Context, request *server.Request) (*server.Answer, error) {
	found, err := s.ledger.Find(ctx, wire.ID(request.Path["jti"]))
	if err != nil {
		return nil, refusal(err)
	}
	return server.JSON(http.StatusOK, describe(found, s.now())), nil
}

// revoke answers revoke.
func (s *stopping) revoke(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var order struct {
		Reason revocations.Reason `json:"reason"`
	}
	if err := request.Decode(&order); err != nil {
		return nil, err
	}
	component, _, _ := strings.Cut(request.Call.Caller, "-")
	if order.Reason != reasons[component] {
		return nil, Catalogue.New("invalid.request",
			problem.WithDetail(component+" does not revoke with the reason "+string(order.Reason)))
	}
	if _, err := s.ledger.Revoke(ctx, revocations.Revocation{
		Reach:  revocations.Reach{Scope: revocations.Token, Target: request.Path["jti"]},
		Reason: order.Reason,
	}); err != nil {
		return nil, err
	}
	return s.state(ctx, request)
}

// revokeBulk answers revokeBulk.
func (s *stopping) revokeBulk(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var order struct {
		Scope  revocations.Scope  `json:"scope"`
		Target string             `json:"target"`
		Reason revocations.Reason `json:"reason"`
	}
	if err := request.Decode(&order); err != nil {
		return nil, err
	}
	count, err := s.ledger.Revoke(ctx, revocations.Revocation{
		Reach: revocations.Reach{Scope: order.Scope, Target: order.Target}, Reason: order.Reason,
	})
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, map[string]int{"revoked": count}), nil
}

// list answers listRevocations.
func (s *stopping) list(ctx context.Context, _ *server.Request) (*server.Answer, error) {
	read := s.now()
	epoch, revoked, err := s.ledger.Revoked(ctx)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, struct {
		Epoch   int64          `json:"epoch"`
		Revoked []wire.ID      `json:"revoked"`
		AsOf    wire.Timestamp `json:"as_of"`
	}{epoch, revoked, wire.At(read)}), nil
}
