package postgres_test

import (
	"context"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/api"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage has the records in an empty database and keeps what the others would hear.
type stage struct {
	*postgres.Records

	t        *testing.T
	database *store.Store
	heard    []judging.Regression
	// failure is what comes of telling somebody.
	failure error
}

// open returns a stage.
func open(t *testing.T) *stage {
	t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	made := &stage{t: t, database: storetest.Open(t, servicetest.New(t), steps)}
	made.Records = postgres.New(made.database, made, api.Catalogue)
	return made
}

// Worse implements postgres.Teller.
func (s *stage) Worse(_ context.Context, _ pgx.Tx, _ running.Run, found judging.Regression) error {
	s.heard = append(s.heard, found)
	return s.failure
}

// newRun returns a run of a test set that begins now, by the clock of the database.
func newRun(testSet string) running.Run {
	return running.Run{
		ID: wire.NewID(), TestSet: testSet, Version: "3", Area: "company", Platform: "1.4.0",
		Reason: running.Nightly, State: running.Running, Questions: 2,
		Started: time.Now().Truncate(time.Microsecond), Results: []judging.Result{},
	}
}

// begin keeps a new run.
func (s *stage) begin(testSet string) running.Run {
	s.t.Helper()
	run := newRun(testSet)
	if err := s.Begin(s.t.Context(), run); err != nil {
		s.t.Fatal(err)
	}
	return run
}

// about returns a verdict about a case, as short as it can be.
func about(name string) []judging.Verdict {
	return []judging.Verdict{{Case: name, Content: wire.SHA256([]byte(name)), Run: wire.NewID()}}
}

// complete keeps a run with a verdict about a case.
func (s *stage) complete(testSet, name string) {
	s.t.Helper()
	run := s.begin(testSet)
	run.State, run.Ended = running.Completed, run.Started.Add(time.Minute)
	if err := s.Complete(s.t.Context(), run, about(name), nil); err != nil {
		s.t.Fatal(err)
	}
}

// execute changes the database beside the records.
func (s *stage) execute(statement string, arguments ...any) {
	s.t.Helper()
	err := s.database.Write(s.t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(s.t.Context(), statement, arguments...)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

// tidy looks after the runs.
func (s *stage) tidy() {
	s.t.Helper()
	if err := s.Tidy(s.t.Context()); err != nil {
		s.t.Fatal(err)
	}
}

// expect compares the last run of a test set with the one that is wanted.
func (s *stage) expect(want running.Run) {
	s.t.Helper()
	found, err := s.Last(s.t.Context(), want.TestSet)
	if err != nil || found == nil {
		s.t.Fatalf("the last run is %v, %v", found, err)
	}
	if !found.Started.Equal(want.Started) || !found.Ended.Equal(want.Ended) {
		s.t.Errorf("the run took place from %s to %s", found.Started, found.Ended)
	}
	found.Started, found.Ended = want.Started, want.Ended
	if !reflect.DeepEqual(*found, want) {
		s.t.Errorf("the run is %+v instead of %+v", *found, want)
	}
}

// cases returns the names of the cases about which the last completed run of a test set has verdicts.
func (s *stage) cases(testSet string) []string {
	s.t.Helper()
	verdicts, err := s.Verdicts(s.t.Context(), testSet)
	if err != nil {
		s.t.Fatal(err)
	}
	names := make([]string, len(verdicts))
	for index, verdict := range verdicts {
		names[index] = verdict.Case
	}
	return names
}

func TestARunComesBackWithWhatCameOfIt(t *testing.T) {
	s := open(t)
	if found, err := s.Last(t.Context(), "handbook"); found != nil || err != nil {
		t.Errorf("before the first one the last run is %+v, %v", found, err)
	}
	run := s.begin("handbook")
	s.expect(run)
	run.State, run.Ended = running.Completed, run.Started.Add(time.Minute)
	run.Results = []judging.Result{
		{Metric: judging.CorrectAnswers, Value: 200.0 / 3, Cases: 3, Target: 80},
		{Metric: judging.FirstClaimTime, Class: testsets.Simple, Value: 2250, Cases: 1, Target: 3000, Met: true},
	}
	verdicts := []judging.Verdict{{
		Case: "vacation", Person: "employee", Content: wire.SHA256([]byte("vacation")), Class: testsets.Simple,
		Kind: judging.WantsAnswer, Outcome: judging.Answered, Reasons: []judging.Reason{},
		FirstClaim: 2250 * time.Millisecond, Complete: 3 * time.Second, Run: wire.NewID(),
	}, {
		Case: "vacation", Person: "guest", Content: wire.SHA256([]byte("vacation")), Class: testsets.Complex,
		Kind: judging.WantsNothing, Outcome: judging.Unavailable,
		Reasons:  []judging.Reason{judging.Unanswered, judging.EvidenceGap},
		Complete: time.Second, Run: wire.NewID(),
	}}
	worse := []judging.Regression{{Metric: judging.CorrectAnswers, Before: 100, After: 200.0 / 3}}
	if err := s.Complete(t.Context(), run, verdicts, worse); err != nil {
		t.Fatal(err)
	}
	s.expect(run)
	found, err := s.Verdicts(t.Context(), "handbook")
	if err != nil || !reflect.DeepEqual(found, verdicts) || !slices.Equal(s.heard, worse) {
		t.Errorf("the verdicts are %+v, %v, and others heard %+v", found, err, s.heard)
	}
}

func TestOnlyOneRunTakesPlaceAtATime(t *testing.T) {
	s := open(t)
	run := s.begin("handbook")
	if err := s.Begin(t.Context(), newRun("products")); !errors.Is(err, running.ErrRunning) {
		t.Errorf("a second run: %v", err)
	}
	run.State, run.Ended, run.Error = running.Failed, run.Started.Add(time.Minute), "k05.halted.halt"
	if err := s.Fail(t.Context(), run); err != nil {
		t.Fatal(err)
	}
	s.expect(run)
	s.expect(s.begin("products"))
}

func TestAFailedRunDoesNotHideTheVerdictsBefore(t *testing.T) {
	s := open(t)
	s.complete("handbook", "vacation")
	run := s.begin("handbook")
	run.State, run.Ended, run.Error = running.Failed, run.Started.Add(time.Minute), "k05.halted.halt"
	if err := s.Fail(t.Context(), run); err != nil {
		t.Fatal(err)
	}
	s.expect(run)
	if names := s.cases("handbook"); !slices.Equal(names, []string{"vacation"}) {
		t.Errorf("there are verdicts about %q", names)
	}
}

func TestARunWithoutASignOfLifeIsInterrupted(t *testing.T) {
	s := open(t)
	run := s.begin("handbook")
	silent := "UPDATE quality_run SET seen = now() - make_interval(mins => $1)"
	s.execute(silent, 9)
	s.tidy()
	if err := s.Alive(t.Context(), run.ID); err != nil {
		t.Errorf("after nine minutes: %v", err)
	}
	s.tidy()
	s.expect(run)
	s.execute(silent, 11)
	s.tidy()
	found, err := s.Last(t.Context(), "handbook")
	if err != nil || found.State != running.Failed || found.Error != "k15.unavailable.interrupted" ||
		found.Ended.IsZero() {
		t.Errorf("after eleven minutes the run is %+v, %v", found, err)
	}
	run.State, run.Ended = running.Completed, time.Now()
	worse := []judging.Regression{{Metric: judging.CorrectAnswers, Before: 100}}
	for what, err := range map[string]error{
		"a sign of life": s.Alive(t.Context(), run.ID),
		"a failure":      s.Fail(t.Context(), run),
		"a result":       s.Complete(t.Context(), run, about("vacation"), worse),
	} {
		if !errors.Is(err, running.ErrEnded) {
			t.Errorf("%s after its end: %v", what, err)
		}
	}
	if names := s.cases("handbook"); len(names) > 0 || len(s.heard) > 0 {
		t.Errorf("there are verdicts about %q, and others heard %+v", names, s.heard)
	}
}

func TestARunIsNotCompleteWithoutTellingTheOthers(t *testing.T) {
	s := open(t)
	s.failure = errors.New("no room")
	run := s.begin("handbook")
	completed := run
	completed.State, completed.Ended = running.Completed, run.Started.Add(time.Minute)
	worse := []judging.Regression{{Metric: judging.CorrectAnswers, Before: 100}}
	if err := s.Complete(t.Context(), completed, about("vacation"), worse); !errors.Is(err, s.failure) {
		t.Errorf("the error is %v", err)
	}
	s.expect(run)
	if names := s.cases("handbook"); len(names) > 0 {
		t.Errorf("there are verdicts about %q", names)
	}
}

func TestARunGoesAfterThirteenMonths(t *testing.T) {
	s := open(t)
	age := "UPDATE quality_run SET started = now() - make_interval(months => 13) + make_interval(hours => $1)"
	s.complete("products", "warranty")
	s.execute(age, 1)
	s.complete("handbook", "vacation")
	s.execute(age+" WHERE test_set = 'handbook'", -1)
	s.tidy()
	if found, err := s.Last(t.Context(), "handbook"); found != nil || err != nil {
		t.Errorf("the old run is %+v, %v", found, err)
	}
	if names := s.cases("products"); !slices.Equal(names, []string{"warranty"}) {
		t.Errorf("of the other test set there are verdicts about %q", names)
	}
}
