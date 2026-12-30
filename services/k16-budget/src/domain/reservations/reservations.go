// Package reservations says how a reservation ends, and what that changes in the counters it holds
// (K16 LLD 3.1 and 3.2).
package reservations

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
)

// State is the state of a reservation.
type State string

// The states of k16.budget.v1.
const (
	Open      State = "open"
	Committed State = "committed"
	Released  State = "released"
	Expired   State = "expired"
)

// What can be wrong with a request about a reservation.
var (
	// ErrUnknown says that there is no such reservation, or that it belongs to somebody else.
	ErrUnknown = errors.New("no such reservation of the caller")
	// ErrContradiction says that the reservation has already ended in another way.
	ErrContradiction = errors.New("the reservation has ended in another way")
	// ErrUnfit says that a commit misses what the reservation needs, or has what does not belong to it.
	ErrUnfit = errors.New("the commit does not fit the reservation")
)

// Hold is what a reservation holds in one counter: an amount of money, or a quantity of a limit.
type Hold struct {
	Counter int64
	// Limit is the name of the limit; it is empty when the counter belongs to a budget.
	Limit    string
	Reserved int64
}

// Reservation is room taken for a call or an action that is still to come.
type Reservation struct {
	ID wire.ID
	// Component made the reservation, e.g. k10. Nobody else can commit or release it.
	Component string
	Costs     budgets.Attribution
	// Task is the task type of a call. A reservation of quantities has none, and no model either.
	Task, Model string
	Run         wire.ID
	// Amount is what was reserved for a call, and after its commit what it cost.
	Amount           money.Amount
	State            State
	Created, Expires time.Time
	Holds            []Hold
	// Settled identifies the commit, so that a repeat of it is recognised.
	Settled string
	// Usage has the tokens that the commit has just named; a reservation does not keep them.
	Usage Tokens
}

// Actual is what a call or an action really used (operation commit).
type Actual struct {
	Amount *money.Amount `json:"amount_cents,omitzero"`
	Model  string        `json:"model,omitzero"`
	// Quantities has the names of limits; what is not named counts as it was reserved.
	Quantities map[string]int64 `json:"quantities,omitzero"`
	Usage      Tokens           `json:"usage,omitzero"`
}

// Tokens counts what went into a model and what came out of it.
type Tokens struct {
	Input  int64 `json:"input_tokens"`
	Output int64 `json:"output_tokens"`
}

// Change is what the end of a reservation changes in a counter.
type Change struct{ Counter, Used, Reserved int64 }

// IsOfAmount reports whether the reservation is for the cost of a call and not for quantities.
func (r *Reservation) IsOfAmount() bool { return r.Task != "" }

// StateAt returns the state that others see: when its lease is over, a reservation has expired, even
// if its counters do not know that yet.
func (r *Reservation) StateAt(now time.Time) State {
	if r.State == Open && !now.Before(r.Expires) {
		return Expired
	}
	return r.State
}

// Commit ends the reservation with what was really used. After the lease that counts all the same,
// because the cost has arisen. The same commit again changes nothing.
func (r *Reservation) Commit(actual Actual) ([]Change, error) {
	settled, err := actual.fingerprint()
	if err != nil {
		return nil, err
	}
	if r.State == Committed && r.Settled == settled {
		return nil, nil
	}
	if r.State == Committed || r.State == Released {
		return nil, fmt.Errorf("commit of a %s reservation: %w", r.State, ErrContradiction)
	}
	if err := r.fits(actual); err != nil {
		return nil, err
	}
	changes := r.free()
	for index, hold := range r.Holds {
		changes[index].Used = actual.of(hold)
	}
	r.State, r.Settled, r.Usage = Committed, settled, actual.Usage
	if r.IsOfAmount() {
		r.Amount = *actual.Amount
	}
	if actual.Model != "" {
		r.Model = actual.Model
	}
	return changes, nil
}

// Release ends the reservation without any use. When its lease is over, it has expired; whoever
// releases it then has nothing left to do.
func (r *Reservation) Release(now time.Time) ([]Change, error) {
	switch r.State {
	case Committed:
		return nil, fmt.Errorf("release of a committed reservation: %w", ErrContradiction)
	case Released, Expired:
		return nil, nil
	}
	changes := r.free()
	if r.State = r.StateAt(now); r.State == Open {
		r.State = Released
	}
	return changes, nil
}

// free returns the changes that give back what the counters still hold.
func (r *Reservation) free() []Change {
	changes := make([]Change, len(r.Holds))
	for index, hold := range r.Holds {
		changes[index].Counter = hold.Counter
		if r.State == Open {
			changes[index].Reserved = -hold.Reserved
		}
	}
	return changes
}

// fits checks that a commit says what the reservation needs and nothing else. What would be left out
// is an error, because it would be missing in a budget or a limit.
func (r *Reservation) fits(actual Actual) error {
	if r.IsOfAmount() {
		if actual.Amount == nil || len(actual.Quantities) > 0 {
			return fmt.Errorf("%w: it reserves an amount, so amount_cents is needed and no quantities", ErrUnfit)
		}
		return nil
	}
	if actual.Amount != nil || actual.Model != "" || actual.Usage != (Tokens{}) {
		return fmt.Errorf("%w: it reserves quantities, so only quantities can be committed", ErrUnfit)
	}
	for name := range actual.Quantities {
		if !slices.ContainsFunc(r.Holds, func(hold Hold) bool { return hold.Limit == name }) {
			return fmt.Errorf("%w: nothing is reserved for the limit %.64q", ErrUnfit, name)
		}
	}
	return nil
}

// of returns what was used of a hold.
func (a Actual) of(hold Hold) int64 {
	if hold.Limit == "" {
		return int64(*a.Amount)
	}
	if used, named := a.Quantities[hold.Limit]; named {
		return used
	}
	return hold.Reserved
}

// fingerprint returns a hash of everything a commit says.
func (a Actual) fingerprint() (string, error) {
	text, err := json.Marshal(a, json.Deterministic(true))
	if err != nil {
		return "", fmt.Errorf("compare a commit: %w", err)
	}
	return string(wire.SHA256(text)), nil
}
