package postgres_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/api"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/limits"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reservations"
)

// actions is the component that asks for actions.
const actions = "k11"

// limit adds a limit of the area sales.
func (s *stage) limit(name string, maximum int64, period periods.Length, keys ...string) wire.ID {
	s.t.Helper()
	id := wire.NewID()
	err := s.database.Write(s.t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(s.t.Context(), `INSERT INTO action_limit (id, area, name, unit, maximum, period, key)
VALUES ($1, 'sales', $2, 'count', $3, $4, coalesce($5::text[], '{}'))`,
			string(id), name, maximum, string(period), keys)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return id
}

// check asks whether an action of Anna may take place, and returns the reservation it gets.
func (s *stage) check(quantities map[string]int64, recipients ...string) (wire.ID, limits.Verdict, error) {
	operation, _ := api.Budget.Operation("checkLimits")
	request := &server.Request{
		Operation: operation, MediaType: "application/json", Body: []byte("{}"),
		Call:   callctx.Call{Caller: actions, Token: &callctx.Token{Subject: anna}},
		Header: http.Header{"Idempotency-Key": {string(wire.NewID())}},
	}
	wish, found := s.wish(anna, 0), limits.Verdict{}
	wish.Component, wish.Task, wish.Model = actions, "", ""
	action := limits.Action{
		Quantities: quantities, Principal: anna, Values: map[limits.Key][]string{limits.Recipient: recipients},
	}
	_, err := s.Check(s.t.Context(), request, wish, action,
		func(_ context.Context, verdict limits.Verdict) (*server.Answer, error) {
			found = verdict
			return server.JSON(http.StatusOK, "judged"), s.failure
		})
	return wish.ID, found, err
}

// allows checks an action that may take place.
func (s *stage) allows(quantities map[string]int64, recipients ...string) wire.ID {
	s.t.Helper()
	id, verdict, err := s.check(quantities, recipients...)
	if err != nil || !verdict.Allows() {
		s.t.Errorf("%v to %v: denied by %v, %v", quantities, recipients, verdict.Denying(), err)
	}
	return id
}

// denies checks an action that the named limits deny.
func (s *stage) denies(quantities map[string]int64, recipients []string, names ...string) {
	s.t.Helper()
	id, verdict, err := s.check(quantities, recipients...)
	if err != nil || !slices.Equal(verdict.Denying(), names) {
		s.t.Errorf("%v to %v: denied by %v, %v", quantities, recipients, verdict.Denying(), err)
	}
	if _, err := s.Find(s.t.Context(), id); !errors.Is(err, reservations.ErrUnknown) {
		s.t.Errorf("something is reserved for a denied action: %v", err)
	}
}

// An action gets room in all its limits or in none, and one that the area has not defined denies.
func TestAllLimitsOrNone(t *testing.T) {
	s := open(t)
	hour, day := s.limit("mail.hour", 2, periods.Hour), s.limit("mail.day", 3, periods.Day)
	mail := map[string]int64{"mail.hour": 1, "mail.day": 1}
	s.allows(mail)
	s.allows(mail)
	s.denies(mail, nil, "mail.hour")
	s.inUse(hour, 0, 2)
	s.inUse(day, 0, 2)
	s.denies(map[string]int64{"mail.day": 1, "mail.week": 1}, nil, "mail.week")
	s.set(s.now().Add(time.Hour))
	s.allows(mail)
	s.denies(mail, nil, "mail.day")
}

// Every recipient of a mail has a counter, whoever else gets it.
func TestEveryRecipientCounts(t *testing.T) {
	s := open(t)
	s.limit("mail.recipient-day", 1, periods.Day, "principal", "recipient")
	mail := map[string]int64{"mail.recipient-day": 1}
	s.allows(mail, "dana@example.org", "eli@example.org")
	s.denies(mail, []string{"fay@example.org", "Eli@example.org"}, "mail.recipient-day")
	s.allows(mail, "fay@example.org")
	if _, _, err := s.check(mail); !errors.Is(err, limits.ErrIncomplete) {
		t.Errorf("a mail to nobody: %v", err)
	}
}

// What an action really used counts. When it does not take place, its room is free again.
func TestTheEndOfAnAction(t *testing.T) {
	s := open(t)
	payments := s.limit("payments.day", 1000, periods.Day)
	paid := s.allows(map[string]int64{"payments.day": 600})
	withdrawn := s.allows(map[string]int64{"payments.day": 400})
	forgotten := s.allows(map[string]int64{"payments.day": 0})
	less := reservations.Actual{Quantities: map[string]int64{"payments.day": 550}}
	if _, err := s.Commit(t.Context(), actions, paid, less); err != nil {
		t.Error(err)
	}
	if _, err := s.Release(t.Context(), actions, withdrawn); err != nil {
		t.Error(err)
	}
	s.inUse(payments, 550, 0)
	s.denies(map[string]int64{"payments.day": 451}, nil, "payments.day")
	s.allows(map[string]int64{"payments.day": 450})
	s.set(s.now().Add(5 * time.Minute))
	s.round()
	s.inUse(payments, 550, 0)
	if found, err := s.Find(t.Context(), forgotten); err != nil || found.State != reservations.Expired {
		t.Errorf("the forgotten action: %s, %v", found.State, err)
	}
}

// Without proof in the evidence chain nothing is reserved.
func TestNoProofNoReservation(t *testing.T) {
	s := open(t)
	limit := s.limit("mail.day", 3, periods.Day)
	s.failure = errors.New("K13 is down")
	if _, _, err := s.check(map[string]int64{"mail.day": 1}); !errors.Is(err, s.failure) {
		t.Errorf("without proof: %v", err)
	}
	s.inUse(limit, 0, 0)
}

// Actions at the same time get exactly what the limit allows.
func TestParallelActions(t *testing.T) {
	s := open(t)
	limit := s.limit("mail.recipient-day", 30, periods.Day, "recipient")
	mail := map[string]int64{"mail.recipient-day": 1}
	var calls sync.WaitGroup
	var allowed atomic.Int64
	for range 100 {
		calls.Go(func() {
			_, verdict, err := s.check(mail, "dana@example.org", "eli@example.org")
			if err != nil {
				t.Error(err)
			} else if verdict.Allows() {
				allowed.Add(1)
			}
		})
	}
	calls.Wait()
	if allowed.Load() != 30 {
		t.Errorf("%d mails of 30 are allowed", allowed.Load())
	}
	s.inUse(limit, 0, 60)
}
