// Reservations for calls and actions (K16 LLD 3.1; operations reserve, getReservation, commit and
// release).

package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/limits"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reservations"
)

// standardLease is the lease of a reservation in seconds when the request does not name one.
const standardLease = 300

// Ledger keeps reservations and what counts in budgets; postgres.Ledger does.
type Ledger interface {
	// Reserve takes room for a call and answers the request with the reply, a repeat of it with the
	// same answer.
	Reserve(
		ctx context.Context, request *server.Request, wish reservations.Reservation,
		reply func(made reservations.Reservation) *server.Answer,
	) (*server.Answer, error)
	Find(ctx context.Context, id wire.ID) (reservations.Reservation, error)
	Commit(
		ctx context.Context, component string, id wire.ID, actual reservations.Actual,
	) (reservations.Reservation, error)
	Release(ctx context.Context, component string, id wire.ID) (reservations.Reservation, error)
}

// Reservations returns the handlers of the operations on reservations. The clock is that of the
// ledger.
func Reservations(kept Ledger, now func() time.Time) server.Handlers {
	answers := &reservationAnswers{kept, now}
	return server.Handlers{
		"reserve": answers.reserve, "getReservation": answers.find,
		"commit": answers.commit, "release": answers.release,
	}
}

// reservationAnswers answers the operations on reservations.
type reservationAnswers struct {
	ledger Ledger
	now    func() time.Time
}

// reservation is Reservation of the contract.
type reservation struct {
	ID      wire.ID            `json:"id"`
	State   reservations.State `json:"state"`
	Amount  *money.Amount      `json:"amount_cents,omitzero"`
	Expires wire.Timestamp     `json:"expires"`
}

// describe returns what others see of a reservation at a moment.
func describe(found reservations.Reservation, now time.Time) reservation {
	seen := reservation{ID: found.ID, State: found.StateAt(now), Expires: wire.At(found.Expires)}
	if found.IsOfAmount() {
		seen.Amount = &found.Amount
	}
	return seen
}

// reserve answers reserve. Person, agent and area are those of the token.
func (a *reservationAnswers) reserve(ctx context.Context, request *server.Request) (*server.Answer, error) {
	wanted := struct {
		Amount money.Amount `json:"amount_cents"`
		Task   string       `json:"task"`
		Model  string       `json:"model"`
		Lease  int64        `json:"lease_seconds"`
	}{Lease: standardLease}
	if err := read(request, &wanted); err != nil {
		return nil, err
	}
	now := a.now()
	wish := reservations.Reservation{
		ID: wire.NewID(), Component: component(request), Costs: attribution(request),
		Task: wanted.Task, Model: wanted.Model, Run: request.Call.Run, Amount: wanted.Amount,
		State: reservations.Open, Created: now, Expires: now.Add(time.Duration(wanted.Lease) * time.Second),
	}
	answer, err := a.ledger.Reserve(ctx, request, wish, func(made reservations.Reservation) *server.Answer {
		return server.JSON(http.StatusCreated, describe(made, now))
	})
	return answer, refusal(err)
}

// find answers getReservation. A reservation of somebody else, or in another area, is unknown.
func (a *reservationAnswers) find(ctx context.Context, request *server.Request) (*server.Answer, error) {
	found, err := a.ledger.Find(ctx, wire.ID(request.Path["reservation"]))
	token := request.Call.Token
	if err == nil && (found.Costs.Principal != token.Subject || found.Costs.Area != token.Area) {
		err = reservations.ErrUnknown
	}
	return a.settled(found, err)
}

// commit answers commit.
func (a *reservationAnswers) commit(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var actual reservations.Actual
	if err := read(request, &actual); err != nil {
		return nil, err
	}
	return a.settled(a.ledger.Commit(ctx, component(request), wire.ID(request.Path["reservation"]), actual))
}

// release answers release.
func (a *reservationAnswers) release(ctx context.Context, request *server.Request) (*server.Answer, error) {
	return a.settled(a.ledger.Release(ctx, component(request), wire.ID(request.Path["reservation"])))
}

// settled answers with a reservation, or with why there is none.
func (a *reservationAnswers) settled(found reservations.Reservation, err error) (*server.Answer, error) {
	if err != nil {
		return nil, refusal(err)
	}
	return server.JSON(http.StatusOK, describe(found, a.now())), nil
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

// read reads a body. The contract calls 30.0 a whole number; here it is one that cannot be read.
func read(request *server.Request, into any) error {
	if err := request.Decode(into); err != nil {
		return Catalogue.New("invalid.request",
			problem.WithDetail("a value in the body cannot be read"), problem.WithCause(err))
	}
	return nil
}

// refusal returns the error of the contract for what the domain refuses. The caller learns the class
// only; which budget it was is in the log.
func refusal(err error) error {
	switch {
	case errors.Is(err, budgets.ErrNoRoom):
		return Catalogue.New("forbidden.budget", problem.WithCause(err))
	case errors.Is(err, reservations.ErrUnknown):
		return Catalogue.New("forbidden.reservation", problem.WithCause(err))
	case errors.Is(err, reservations.ErrContradiction):
		return Catalogue.New("conflict.state", problem.WithCause(err))
	case errors.Is(err, reservations.ErrUnfit), errors.Is(err, limits.ErrIncomplete),
		errors.Is(err, limits.ErrTooMany):
		return Catalogue.New("invalid.request", problem.WithDetail(err.Error()), problem.WithCause(err))
	default:
		return err
	}
}
