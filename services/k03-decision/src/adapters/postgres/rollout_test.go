// Tests of the meeting of the instances in a real PostgreSQL server.

package postgres_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/rollout"
)

// enforce puts a version of the set sales into force or into shadow mode, after some more work in the
// same transaction.
func enforce(
	t *testing.T, sets *postgres.Policies, number int, change lifecycle.Change, before ...func(ctx context.Context),
) lifecycle.Version {
	t.Helper()
	var enforced lifecycle.Version
	err := sets.Change(t.Context(), "sales", func(
		ctx context.Context, known []lifecycle.Version,
	) (lifecycle.Step, error) {
		for _, work := range before {
			work(ctx)
		}
		enforced = known[len(known)-number]
		enforced.State, enforced.Signature = lifecycle.Active, jsontext.Value(`{"signatures":[]}`)
		if change == lifecycle.ToShadow {
			enforced.State, enforced.Signature = lifecycle.Shadow, nil
		}
		enforced.Changed, enforced.Evidence.Sequence = wire.Now(), enforced.Evidence.Sequence+1
		return lifecycle.Step{Change: change, Version: enforced}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return enforced
}

// proposed returns a store with versions of the set sales.
func proposed(t *testing.T, versions int) (*postgres.Policies, *surroundings) {
	t.Helper()
	sets, others := open(t)
	for range versions {
		if _, err := propose(t.Context(), sets, "sales"); err != nil {
			t.Fatal(err)
		}
	}
	return sets, others
}

// meet lets an instance say where it stands and returns the plan.
func meet(t *testing.T, sets *postgres.Policies, name string, generation int64, prepared string) rollout.Plan {
	t.Helper()
	plan, err := sets.Meet(t.Context(), rollout.Standing{Instance: name, Generation: generation, Prepared: prepared})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// sent returns the kinds of the messages that can leave, in their order.
func (s *surroundings) sent(t *testing.T) []string {
	t.Helper()
	var kinds []string
	err := s.database.Read(t.Context(), func(tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), "SELECT kind FROM outbox ORDER BY sequence")
		if err != nil {
			return err
		}
		kinds, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return kinds
}

func TestASwitchReplacesTheVersionInForce(t *testing.T) {
	sets, _ := proposed(t, 2)
	for index, step := range []struct {
		number int
		change lifecycle.Change
	}{{1, lifecycle.ToActivate}, {2, lifecycle.ToActivate}, {1, lifecycle.ToRollBack}} {
		enforced := enforce(t, sets, step.number, step.change)
		found, generation, err := sets.InForce(t.Context())
		if err != nil || len(found) != 1 || generation != int64(index+1) {
			t.Fatalf("in force are %+v in generation %d, %v", found, generation, err)
		}
		if found[0].Policies == "" {
			t.Error("the rules in force come without their content")
		}
		found[0].Content = enforced.Content
		if !reflect.DeepEqual(found[0], enforced) {
			t.Errorf("in force is %+v, expected %+v", found[0], enforced)
		}
		if index == 0 {
			continue
		}
		replaced, err := sets.Find(t.Context(), "sales", 3-step.number)
		if err != nil || replaced.State != lifecycle.Superseded || replaced.Evidence != enforced.Evidence ||
			!replaced.Changed.Equal(enforced.Changed.Time) {
			t.Errorf("replaced is %+v, %v", replaced, err)
		}
	}
}

func TestOthersHearOfNewRulesWhenEveryInstanceHasThem(t *testing.T) {
	sets, others := proposed(t, 1)
	heard := []string{string(lifecycle.ToPropose)}
	hears := func(when string, more ...string) {
		t.Helper()
		heard = append(heard, more...)
		if sent := others.sent(t); !slices.Equal(sent, heard) {
			t.Errorf("%s: %v instead of %v", when, sent, heard)
		}
	}
	active, back := string(lifecycle.ToActivate), string(lifecycle.ToRollBack)

	meet(t, sets, "first", 0, "")
	meet(t, sets, "second", 0, "")
	enforce(t, sets, 1, lifecycle.ToActivate)
	hears("after the switch")
	meet(t, sets, "first", 1, "")
	hears("one instance has followed")
	meet(t, sets, "second", 1, "")
	hears("both have followed", active)

	enforce(t, sets, 1, lifecycle.ToRollBack)
	meet(t, sets, "first", 2, "")
	if err := sets.Leave(t.Context(), "second"); err != nil {
		t.Fatal(err)
	}
	hears("the other one has just left")
	meet(t, sets, "first", 2, "")
	hears("nobody else is there", back)

	meet(t, sets, "second", 2, "")
	enforce(t, sets, 1, lifecycle.ToActivate)
	meet(t, sets, "first", 3, "")
	others.run(t, "UPDATE instance SET seen = seen - interval '4 minutes' WHERE id = 'second'")
	meet(t, sets, "first", 3, "")
	hears("the other one is silent")
	others.run(t, "UPDATE instance SET seen = seen - interval '1 minute' WHERE id = 'second'")
	meet(t, sets, "first", 3, "")
	hears("the other one is silent for too long", active)
}

func TestAnInstanceIsBehindUntilItSaysOtherwise(t *testing.T) {
	sets, _ := proposed(t, 1)
	behind := func(when string, expected bool) {
		t.Helper()
		if found, err := sets.Behind(t.Context()); err != nil || found != expected {
			t.Errorf("%s: %t, %v", when, found, err)
		}
	}
	behind("without an instance", false)
	meet(t, sets, "first", 0, "")
	meet(t, sets, "second", 0, "")
	behind("before a switch", false)
	enforce(t, sets, 1, lifecycle.ToActivate)
	meet(t, sets, "first", 1, "")
	behind("one instance has followed", true)
	meet(t, sets, "second", 1, "")
	behind("both have followed", false)
}

func TestInstancesPrepareOneVersionAtATime(t *testing.T) {
	sets, others := proposed(t, 1)
	missing := func(preparation string, expected error, instances ...string) {
		t.Helper()
		found, err := sets.Missing(t.Context(), preparation)
		if !errors.Is(err, expected) || !slices.Equal(found, instances) {
			t.Errorf("%s waits for %q, %v", preparation, found, err)
		}
	}
	begin := func(preparation string, expected error) {
		t.Helper()
		err := sets.Begin(t.Context(), rollout.Preparation{ID: preparation, Set: "sales", Number: 1})
		if !errors.Is(err, expected) {
			t.Errorf("%s: %v", preparation, err)
		}
	}
	meet(t, sets, "first", 0, "")
	meet(t, sets, "second", 0, "")
	begin("one", nil)
	begin("two", lifecycle.ErrState)
	wanted := rollout.Preparation{ID: "one", Set: "sales", Number: 1}
	if plan := meet(t, sets, "first", 0, ""); plan.Preparation != wanted {
		t.Errorf("the plan is %+v", plan)
	}
	missing("one", nil, "first", "second")
	meet(t, sets, "first", 0, "one")
	missing("one", nil, "second")
	missing("two", lifecycle.ErrInstances)

	if err := sets.End(t.Context(), "one"); err != nil {
		t.Fatal(err)
	}
	missing("one", lifecycle.ErrInstances)
	begin("two", nil)
	enforce(t, sets, 1, lifecycle.ToActivate)
	missing("two", lifecycle.ErrInstances)

	// A preparation that somebody has seen as over does not come back, whatever the clock says.
	begin("three", nil)
	others.run(t, "UPDATE rollout SET until = now() - interval '1 second'")
	if plan := meet(t, sets, "first", 1, "three"); plan.Preparation.ID != "" {
		t.Errorf("the plan is %+v", plan)
	}
	others.run(t, "UPDATE rollout SET until = now() + interval '1 minute'")
	missing("three", lifecycle.ErrInstances)
	begin("four", nil)
}

// An instance that joins while the rules change gets the new ones: it waits until the step is kept. So does
// whoever compares the rules in force with the evidence chain, where the entry of the step already stands.
func TestNobodySeesHalfASwitch(t *testing.T) {
	for name, ask := range map[string]func(sets *postgres.Policies) (int64, error){
		"an instance has joined": func(sets *postgres.Policies) (int64, error) {
			plan, err := sets.Meet(t.Context(), rollout.Standing{Instance: "late"})
			return plan.Generation, err
		},
		"somebody has the rules in force": func(sets *postgres.Policies) (int64, error) {
			found, generation, err := sets.InForce(t.Context())
			if len(found) != 1 || found[0].Number != 1 {
				t.Errorf("in force are %+v", found)
			}
			return generation, err
		},
	} {
		sets, _ := proposed(t, 1)
		if err := sets.Begin(t.Context(), rollout.Preparation{ID: "one", Set: "sales", Number: 1}); err != nil {
			t.Fatal(err)
		}
		answered := make(chan int64, 1)
		enforce(t, sets, 1, lifecycle.ToActivate, func(ctx context.Context) {
			if _, err := sets.Missing(ctx, "one"); err != nil {
				t.Error(err)
			}
			go func() {
				generation, err := ask(sets)
				if err != nil {
					t.Error(err)
				}
				answered <- generation
			}()
			select {
			case <-answered:
				t.Errorf("%s before the switch was kept", name)
			case <-time.After(200 * time.Millisecond):
			}
		})
		if generation := <-answered; generation != 1 {
			t.Errorf("%s of generation %d", name, generation)
		}
	}
}
