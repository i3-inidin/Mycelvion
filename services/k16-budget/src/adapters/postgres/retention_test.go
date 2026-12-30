package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
)

// nightly is a service account.
const nightly wire.Pseudonym = "sa-nightly"

// left counts usage records, reservations and counters of somebody.
func (s *stage) left(principal wire.Pseudonym) string {
	s.t.Helper()
	var usage, reserved, counted int
	s.query(`SELECT (SELECT count(*) FROM usage WHERE principal = $1),
  (SELECT count(*) FROM reservation WHERE principal = $1), (SELECT count(*) FROM counter WHERE person = $1)`,
		[]any{string(principal)}, &usage, &reserved, &counted)
	return fmt.Sprintf("%d %d %d", usage, reserved, counted)
}

// Reservations go after a week, counters a little later than their period and usage after 13 months.
// Nobody is asked about a person of whom nothing is too old.
func TestWhatIsTooOldGoes(t *testing.T) {
	s := open(t)
	s.budget(budgets.Area, "sales", 1000)
	s.budget(budgets.User, string(anna), 1000)
	s.uses(anna, 4)
	s.uses(nightly, 4)
	s.reserves(anna, 1)
	for _, step := range []struct {
		moment                  string
		person, service, nobody string
		asked                   []wire.Pseudonym
	}{
		{"2026-01-21 22:59", "1 2 1", "1 1 0", "0 0 1", nil},
		{"2026-01-21 23:00", "1 1 1", "1 0 0", "0 0 1", []wire.Pseudonym{anna}},
		{"2026-02-09 22:59", "1 1 1", "1 0 0", "0 0 1", nil},
		{"2026-02-09 23:00", "1 1 0", "1 0 0", "0 0 0", []wire.Pseudonym{anna}},
		{"2027-02-14 22:59", "1 1 0", "1 0 0", "0 0 0", nil},
		{"2027-02-14 23:00", "0 1 0", "0 0 0", "0 0 0", []wire.Pseudonym{anna}},
	} {
		s.set(at(t, step.moment))
		s.questions = nil
		if err := s.Forget(t.Context()); err != nil {
			t.Fatal(err)
		}
		found, wanted := []string{s.left(anna), s.left(nightly), s.left("")},
			[]string{step.person, step.service, step.nobody}
		if !slices.Equal(found, wanted) || !slices.Equal(s.questions, step.asked) {
			t.Errorf("%s: %q are left, K17 was asked about %q", step.moment, found, s.questions)
		}
	}
}

// What a legal hold keeps stays however old it is. Without an answer about holds nothing of a person
// goes, but everything else does.
func TestALegalHoldKeepsWhatIsTooOld(t *testing.T) {
	s := open(t)
	for _, principal := range []wire.Pseudonym{anna, ben, nightly} {
		s.uses(principal, 4)
	}
	s.set(at(t, "2027-03-01 12:00"))
	s.held, s.failure = []wire.Pseudonym{ben}, errors.New("K17 does not answer")
	if err := s.Forget(t.Context()); !errors.Is(err, s.failure) {
		t.Errorf("without K17: %v", err)
	}
	if s.left(anna) != "1 1 0" || s.left(ben) != "1 1 0" || s.left(nightly) != "0 0 0" {
		t.Errorf("without K17 are left %s, %s and %s", s.left(anna), s.left(ben), s.left(nightly))
	}
	s.failure = nil
	if err := s.Forget(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.left(anna) != "0 0 0" || s.left(ben) != "1 1 0" {
		t.Errorf("with K17 are left %s and %s", s.left(anna), s.left(ben))
	}
}

// Instances do not wait for each other: a record on which somebody works is left to them.
func TestForgettingWaitsForNobody(t *testing.T) {
	s := open(t)
	s.uses(nightly, 4)
	s.set(at(t, "2027-03-01 12:00"))
	err := s.database.Write(t.Context(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SELECT FROM usage FOR UPDATE"); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		return s.Forget(ctx)
	})
	if err != nil || s.left(nightly) != "1 0 0" {
		t.Errorf("while somebody works on the record, %s are left: %v", s.left(nightly), err)
	}
	if err := s.Forget(t.Context()); err != nil || s.left(nightly) != "0 0 0" {
		t.Errorf("after that, %s are left: %v", s.left(nightly), err)
	}
}
