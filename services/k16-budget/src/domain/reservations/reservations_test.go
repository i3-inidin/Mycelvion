package reservations_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reservations"
)

var (
	begin = time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	late  = begin.Add(time.Hour)
)

// ofAmount is an open reservation of 100 steps in two budgets.
func ofAmount() *reservations.Reservation {
	return &reservations.Reservation{
		Task: "answer", Model: "small", Amount: 100, State: reservations.Open, Expires: begin.Add(time.Minute),
		Holds: []reservations.Hold{{Counter: 1, Reserved: 100}, {Counter: 2, Reserved: 100}},
	}
}

// ofQuantities is an open reservation of one mail to each of two recipients and of an amount.
func ofQuantities() *reservations.Reservation {
	return &reservations.Reservation{
		State: reservations.Open, Expires: begin.Add(time.Minute),
		Holds: []reservations.Hold{
			{Counter: 3, Limit: "mail.recipients", Reserved: 1}, {Counter: 4, Limit: "mail.recipients", Reserved: 1},
			{Counter: 5, Limit: "payments.day", Reserved: 700},
		},
	}
}

// cost is a commit of an amount.
func cost(amount money.Amount) reservations.Actual {
	return reservations.Actual{Amount: &amount, Usage: reservations.Tokens{Input: 10, Output: 5}}
}

// A commit gives back what was reserved and counts what was used, more or less, also after the lease.
func TestCommitCountsWhatWasUsed(t *testing.T) {
	expired := ofAmount()
	expired.State = reservations.Expired
	for name, test := range map[string]struct {
		reservation *reservations.Reservation
		actual      reservations.Actual
		changes     []reservations.Change
	}{
		"less than reserved": {ofAmount(), cost(60), []reservations.Change{{1, 60, -100}, {2, 60, -100}}},
		"more than reserved": {ofAmount(), cost(130), []reservations.Change{{1, 130, -100}, {2, 130, -100}}},
		"after the lease":    {expired, cost(60), []reservations.Change{{1, 60, 0}, {2, 60, 0}}},
		"quantities as reserved": {
			ofQuantities(), reservations.Actual{}, []reservations.Change{{3, 1, -1}, {4, 1, -1}, {5, 700, -700}},
		},
		"another quantity": {
			ofQuantities(), reservations.Actual{Quantities: map[string]int64{"payments.day": 650}},
			[]reservations.Change{{3, 1, -1}, {4, 1, -1}, {5, 650, -700}},
		},
	} {
		changes, err := test.reservation.Commit(test.actual)
		if err != nil || !slices.Equal(changes, test.changes) || test.reservation.State != reservations.Committed {
			t.Errorf("%s: %v, %v, %s", name, changes, err, test.reservation.State)
		}
	}
}

// A repeat is answered, a contradiction is not: otherwise a cost would be missing or count twice.
func TestAReservationEndsOnce(t *testing.T) {
	reservation := ofAmount()
	first := cost(60)
	first.Model = "large"
	if _, err := reservation.Commit(first); err != nil {
		t.Fatal(err)
	}
	if reservation.Amount != 60 || reservation.Model != "large" {
		t.Errorf("%s has cost %d", reservation.Model, reservation.Amount)
	}
	if changes, err := reservation.Commit(first); err != nil || changes != nil {
		t.Errorf("the same commit again: %v, %v", changes, err)
	}
	if _, err := reservation.Commit(cost(61)); !errors.Is(err, reservations.ErrContradiction) {
		t.Errorf("another commit: %v", err)
	}
	if _, err := reservation.Release(begin); !errors.Is(err, reservations.ErrContradiction) {
		t.Errorf("release after the commit: %v", err)
	}
	released := ofAmount()
	changes, err := released.Release(begin)
	if err != nil || !slices.Equal(changes, []reservations.Change{{1, 0, -100}, {2, 0, -100}}) {
		t.Errorf("release: %v, %v", changes, err)
	}
	if changes, err := released.Release(late); err != nil || changes != nil || released.State != reservations.Released {
		t.Errorf("release again: %v, %v, %s", changes, err, released.State)
	}
	if _, err := released.Commit(cost(60)); !errors.Is(err, reservations.ErrContradiction) {
		t.Errorf("commit after the release: %v", err)
	}
}

// When the lease is over, the reservation has expired for everybody, whether its counters know or not.
func TestLease(t *testing.T) {
	reservation := ofAmount()
	if reservation.StateAt(begin) != reservations.Open || reservation.StateAt(late) != reservations.Expired {
		t.Errorf("%s and later %s", reservation.StateAt(begin), reservation.StateAt(late))
	}
	changes, err := reservation.Release(late)
	if err != nil || len(changes) != 2 || changes[0].Reserved != -100 || reservation.State != reservations.Expired {
		t.Errorf("release after the lease: %v, %v, %s", changes, err, reservation.State)
	}
}

// A commit that misses something, or has something that nobody would count, changes nothing.
func TestCommitThatDoesNotFit(t *testing.T) {
	mixed := cost(60)
	mixed.Quantities = map[string]int64{"payments.day": 1}
	for name, test := range map[string]struct {
		reservation *reservations.Reservation
		actual      reservations.Actual
	}{
		"no amount":             {ofAmount(), reservations.Actual{Model: "small"}},
		"quantities for a call": {ofAmount(), mixed},
		"amount for an action":  {ofQuantities(), cost(60)},
		"unknown limit":         {ofQuantities(), reservations.Actual{Quantities: map[string]int64{"calls.day": 1}}},
	} {
		changes, err := test.reservation.Commit(test.actual)
		if !errors.Is(err, reservations.ErrUnfit) || changes != nil || test.reservation.State != reservations.Open {
			t.Errorf("%s: %v, %v, %s", name, changes, err, test.reservation.State)
		}
	}
}
