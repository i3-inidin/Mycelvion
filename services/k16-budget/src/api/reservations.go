// Reservations for calls and actions (K16 LLD 3.1; operations reserve, getReservation, commit and
// release).

package api

import (
	"context"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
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
