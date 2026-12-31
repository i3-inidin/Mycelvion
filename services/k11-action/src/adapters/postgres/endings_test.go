package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
)

// over is an attempt that has ended without a call, with the declaration that is told of it.
type over struct {
	last  wire.ID
	ended declaration.End
}

// Undecided implements postgres.Journal.
func (s *stage) Undecided(_ context.Context, _ pgx.Tx, about referral.Referral) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.undecided = append(s.undecided, about.ID)
	return s.broken
}

// Ended implements postgres.Journal.
func (s *stage) Ended(
	_ context.Context, _ pgx.Tx, last declaration.Declaration, ended declaration.End,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.over = append(s.over, over{last.ID, ended})
	return s.broken
}

// expire lets both instances look at once for what is over.
func (s *stage) expire() {
	s.t.Helper()
	together(len(s.instances), func(index int) {
		if err := s.instances[index].Expire(s.t.Context()); err != nil {
			s.t.Error(err)
		}
	})
}

// find returns a declaration as the second instance sees it.
func (s *stage) find(id wire.ID) declaration.Declaration {
	s.t.Helper()
	found, err := s.instances[1].Declaration(s.t.Context(), id)
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

// withdraw takes a declaration back as it is now.
func (s *stage) withdraw(id wire.ID) {
	s.t.Helper()
	if err := s.instances[0].Withdraw(s.t.Context(), s.find(id)); err != nil {
		s.t.Fatal(err)
	}
}

func TestAReferralEndsWithTheLastWhoWaitsForIt(t *testing.T) {
	made := open(t)
	opened := made.ask("one")
	other := joined(made.begin(made.wish(wire.NewID(), "two")), opened.ID)
	made.end(other, nil)
	made.withdraw(other.ID)
	if found := made.referrals(opened.Bound); len(found) != 1 || len(made.undecided) != 0 {
		t.Fatalf("one of two has left, and there are %+v", found)
	}
	made.withdraw(opened.Declaration)
	if found := made.referrals(opened.Bound); len(found) != 0 {
		t.Errorf("nobody waits any more for %+v", found)
	}
	if !slices.Equal(made.undecided, []wire.ID{opened.ID}) || made.changed[1].State != referral.Expired {
		t.Errorf("told of %v and %+v", made.undecided, made.changed)
	}
	for _, id := range []wire.ID{opened.Declaration, other.ID} {
		if state := made.find(id).State; state != declaration.Withdrawn {
			t.Errorf("%s is %s", id, state)
		}
	}
}

func TestWhatHasChangedIsNotWithdrawn(t *testing.T) {
	made := open(t)
	opened := made.ask("one")
	seen := made.find(opened.Declaration)
	made.execute("UPDATE declaration SET state = 'confirmed'")
	made.execute("UPDATE referral SET state = 'confirmed'")
	if err := made.instances[0].Withdraw(t.Context(), seen); !errors.Is(err, declaration.ErrOvertaken) {
		t.Errorf("%v", err)
	}
	// A confirmation that nobody waits for is worth nothing either. A person has decided it, so there is no
	// second entry about that.
	made.withdraw(opened.Declaration)
	if found := made.referrals(opened.Bound); len(found) != 0 || len(made.undecided) != 0 || len(made.changed) != 2 {
		t.Errorf("%+v, told of %v and %+v", found, made.undecided, made.changed)
	}
}

func TestAnAttemptEndsWithItsStepToken(t *testing.T) {
	made, plan := open(t), wire.NewID()
	first := made.begin(made.wish(plan, "one"))
	made.end(made.allowed(first), nil)
	made.wait(3*time.Minute - time.Second)
	made.expire()
	if len(made.over) != 0 {
		t.Fatalf("ended too early: %+v", made.over)
	}
	made.wait(time.Second)
	made.expire()
	made.expire()
	ended := declaration.End{Result: declaration.Failed, Reason: declaration.TokenExpired}
	if !slices.Equal(made.over, []over{{first.ID, ended}}) {
		t.Fatalf("%+v", made.over)
	}

	second := made.wish(plan, "two")
	second.Attempt.Number, second.StepToken, second.RetryOf = 2, wire.NewID(), entry(9)
	if _, err := made.instances[0].Begin(t.Context(), second); !errors.Is(err, declaration.ErrStep) {
		t.Errorf("before the end is proven: %v", err)
	}
	err := made.database.Write(t.Context(), func(tx pgx.Tx) error {
		return postgres.Notes{}.End(t.Context(), tx, first.Attempt, entry(9))
	})
	if err != nil {
		t.Fatal(err)
	}
	made.begin(second)
	if found := made.find(first.ID); found.Decision.StepEvidence != entry(9) {
		t.Errorf("the declaration names %+v", found.Decision.StepEvidence)
	}
}

func TestWhatIsUnderWayDoesNotEnd(t *testing.T) {
	made := open(t)
	deciding := made.wish(wire.NewID(), "deciding")
	deciding.Until = made.now().Add(4 * time.Minute)
	deciding = made.begin(deciding)
	executing := made.begin(made.wish(wire.NewID(), "executing"))
	made.end(made.allowed(executing), nil)
	made.execute("UPDATE declaration SET state = 'executed' WHERE id = $1", string(executing.ID))
	made.wait(3 * time.Minute)
	made.expire()
	if len(made.over) != 0 {
		t.Fatalf("%+v", made.over)
	}
	made.wait(time.Minute)
	made.expire()
	if len(made.over) != 1 || made.over[0].last != deciding.ID {
		t.Errorf("%+v", made.over)
	}
	// An instance whose clock is behind still decides. It is too late.
	made.wait(-time.Minute)
	err := made.instances[0].End(t.Context(), made.allowed(deciding), nil)
	if !errors.Is(err, declaration.ErrOvertaken) {
		t.Errorf("%v", err)
	}
}

func TestReferralsEndWithTheirTime(t *testing.T) {
	made := open(t)
	waiting, confirmed, used := made.ask("waiting"), made.ask("confirmed"), made.ask("used")
	soon := made.now().Add(referral.Standard)
	for _, each := range []*referral.Referral{confirmed, used} {
		made.execute("UPDATE referral SET state = 'confirmed', expires = $2 WHERE id = $1", string(each.ID), soon)
		made.execute("UPDATE declaration SET state = 'confirmed' WHERE referral = $1", string(each.ID))
	}
	made.execute("UPDATE referral SET used = true WHERE id = $1", string(used.ID))
	made.wait(referral.Standard)
	made.expire()
	if len(made.undecided) != 0 {
		t.Errorf("without a decision: %v", made.undecided)
	}
	made.wait(referral.Patience - referral.Standard)
	made.expire()
	if !slices.Equal(made.undecided, []wire.ID{waiting.ID}) {
		t.Errorf("without a decision: %v", made.undecided)
	}
	for asked, wanted := range map[*referral.Referral]declaration.State{
		waiting: declaration.Expired, confirmed: declaration.Expired, used: declaration.Confirmed,
	} {
		if state := made.find(asked.Declaration).State; state != wanted {
			t.Errorf("%s instead of %s", state, wanted)
		}
	}
}

func TestOnlyWhatHasEndedLongAgoIsDeleted(t *testing.T) {
	made := open(t)
	rows := func(when string, declarations, attempts, referrals int) {
		t.Helper()
		together(len(made.instances), func(index int) {
			if err := made.instances[index].Clean(t.Context()); err != nil {
				t.Error(err)
			}
		})
		for table, wanted := range map[string]int{
			"declaration": declarations, "attempt": attempts, "referral": referrals,
		} {
			if count := made.count("SELECT count(*) FROM " + table); count != wanted {
				t.Errorf("%s: %d rows in %s instead of %d", when, count, table, wanted)
			}
		}
	}
	made.ask("one")
	unresolved := made.begin(made.wish(wire.NewID(), "two"))
	made.wait(24 * time.Hour)
	made.expire()
	made.execute(`UPDATE attempt SET ending = '{"result": "unresolved"}' WHERE plan = $1`,
		string(unresolved.Attempt.Plan))
	made.wait(29 * 24 * time.Hour)
	rows("after 30 days", 2, 2, 1)
	made.wait(24*time.Hour + time.Second)
	rows("a day later", 1, 1, 0)
	made.execute(`UPDATE attempt SET ending = '{"result": "done"}'`)
	rows("as soon as the outcome is known", 0, 0, 0)
}

func TestManyEndAndAreDeleted(t *testing.T) {
	made := open(t)
	made.begin(made.wish(wire.NewID(), "one"))
	made.execute(`WITH copy AS (SELECT uuidv7() AS id FROM generate_series(1, 450)),
made AS (INSERT INTO attempt SELECT copy.id, step, number, token, expires FROM attempt, copy RETURNING plan)
INSERT INTO declaration (id, plan, step, number, caller, request, run, created, state, round, until, record)
SELECT made.plan, made.plan, step, number, caller, made.plan::text, run, created, state, round, until, record
FROM declaration, made`)
	made.wait(4 * time.Minute)
	made.expire()
	if len(made.over) != 451 {
		t.Errorf("%d attempts have ended", len(made.over))
	}
	made.wait(31 * 24 * time.Hour)
	if err := made.instances[0].Clean(t.Context()); err != nil {
		t.Fatal(err)
	}
	if count := made.count("SELECT count(*) FROM attempt"); count != 0 {
		t.Errorf("%d attempts are left", count)
	}
}
