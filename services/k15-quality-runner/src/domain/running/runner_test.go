// Tests of the runner over time. They run in an artificial time, in which a day takes a moment.

package running_test

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

// during runs a runner, whose nights begin at 01:00, until the work of a test is done. The artificial time
// begins at midnight.
func during(
	t *testing.T, around *installation, work func(t *testing.T, runner *running.Runner), sets ...testsets.Set,
) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		runner := running.New(running.Settings{
			Sets:     sets,
			Schedule: running.Schedule{Nightly: time.Hour, Platform: "1.4.0", Begun: time.Now()},
		}, running.Parts{
			Assistant: around, Chain: around, Records: around, Catalogue: problem.Shared("k15"),
			Log: slog.New(slog.DiscardHandler),
		})
		ctx, end := context.WithCancel(t.Context())
		ended := make(chan error, 1)
		go func() { ended <- runner.Work(ctx) }()
		work(t, runner)
		end()
		if err := <-ended; err != nil {
			t.Errorf("the runner ended with %v", err)
		}
	})
}

// wait lets some time pass.
func wait(some time.Duration) func(*testing.T, *running.Runner) {
	return func(*testing.T, *running.Runner) { time.Sleep(some) }
}

func TestARunThatGoesWellMeetsItsTargets(t *testing.T) {
	around := &installation{}
	during(t, around, wait(20*time.Minute), handbook)
	runs := around.ended()
	if len(runs) != 1 || len(runs[0].Results) != 7 {
		t.Fatalf("the runs are %+v", runs)
	}
	for _, result := range runs[0].Results {
		if !result.Met {
			t.Errorf("%s is %g", result.Metric, result.Value)
		}
	}
	runs[0].Results = nil
	want := running.Run{
		TestSet: "handbook", Version: "3", Area: "company", Platform: "1.4.0", Reason: running.Update,
		State: running.Completed, Questions: 3,
	}
	if !reflect.DeepEqual(runs[0], want) || around.alive != 6 || len(around.worse) > 0 {
		t.Errorf("the run is %+v with %d signs of life, worse is %+v", runs[0], around.alive, around.worse)
	}
}

func TestEveryQuestionIsAskedOnceInARunOfItsOwn(t *testing.T) {
	around := &installation{}
	during(t, around, wait(20*time.Minute), handbook)
	var asked []string
	runs := map[wire.ID]bool{}
	for index, verdict := range around.verdicts {
		asked = append(asked, verdict.Case+" "+verdict.Person)
		call := around.calls[index]
		if call.Purpose != "answer-question" || call.Run != verdict.Run || call.Deadline.IsZero() {
			t.Errorf("%s was asked in the call %+v, and its verdict has the run %s", verdict.Case, call, verdict.Run)
		}
		if len(verdict.Reasons) > 0 || verdict.Content == "" {
			t.Errorf("the verdict is %+v", verdict)
		}
		runs[call.Run] = true
	}
	if !slices.Equal(asked, []string{"vacation employee", "vacation guest", "moon employee"}) || len(runs) != 3 {
		t.Errorf("asked were %q in %d runs", asked, len(runs))
	}
}

func TestEveryNightHasItsRuns(t *testing.T) {
	around, other := &installation{}, handbook
	other.Name = "products"
	during(t, around, wait(50*time.Hour), handbook, other)
	var all []string
	for _, run := range around.ended() {
		all = append(all, string(run.Reason)+" "+run.TestSet)
	}
	if !slices.Equal(all, []string{
		"update handbook", "update products", "nightly handbook", "nightly products", "nightly handbook",
		"nightly products", "nightly handbook", "nightly products",
	}) {
		t.Errorf("the runs are %q", all)
	}
}

func TestARunThatCannotAskFailsUntilTheNextNight(t *testing.T) {
	halted := problem.Shared("k05").New("halted.halt")
	around := &installation{ask: func(question testsets.Question) (*judging.Answer, error) {
		if question.Case.Name == "moon" {
			return nil, problem.Shared("k15").New("halted.provider", problem.Via("k05", "ask", halted))
		}
		return nil, nil
	}}
	during(t, around, wait(50*time.Minute), handbook)
	runs := around.ended()
	if len(runs) != 1 || runs[0].State != running.Failed || runs[0].Error != "k05.halted.halt" ||
		runs[0].Results != nil || around.verdicts != nil {
		t.Errorf("the runs are %+v", runs)
	}
}

func TestAnErrorWithoutACodeIsADefect(t *testing.T) {
	around := &installation{proving: errors.New("no idea")}
	during(t, around, wait(20*time.Minute), handbook)
	if runs := around.ended(); len(runs) != 1 || runs[0].Error != "k15.internal.unexpected" {
		t.Errorf("the runs are %+v", runs)
	}
}

func TestAGapInTheEvidenceChainIsAFault(t *testing.T) {
	around := &installation{missing: []wire.EvidenceRef{{Sequence: 3, Hash: wire.SHA256([]byte("moon"))}}}
	during(t, around, wait(20*time.Minute), handbook)
	runs := around.ended()
	gaps := slices.IndexFunc(runs[0].Results, func(each judging.Result) bool {
		return each.Metric == judging.EvidenceGaps
	})
	if result := runs[0].Results[gaps]; result.Value != 1 || result.Cases != 3 || result.Met {
		t.Errorf("the result is %+v", result)
	}
	if !around.verdicts[2].Is(judging.EvidenceGap) || around.verdicts[0].Is(judging.EvidenceGap) {
		t.Errorf("the verdicts are %+v", around.verdicts)
	}
}

func TestWhatHasGotWorseIsTold(t *testing.T) {
	unanswered := false
	around := &installation{ask: func(testsets.Question) (*judging.Answer, error) {
		if unanswered {
			return &judging.Answer{Outcome: judging.Unavailable}, nil
		}
		return nil, nil
	}}
	during(t, around, func(*testing.T, *running.Runner) {
		time.Sleep(50 * time.Minute)
		around.mu.Lock()
		unanswered = true
		around.mu.Unlock()
		time.Sleep(time.Hour)
	}, handbook)
	want := []judging.Regression{
		{Metric: judging.CorrectAbstentions, Before: 100}, {Metric: judging.CorrectAnswers, Before: 100},
	}
	if !slices.Equal(around.worse, want) {
		t.Errorf("worse is %+v", around.worse)
	}
}

func TestAPersonStartsARunWhenNoneTakesPlace(t *testing.T) {
	around := &installation{}
	during(t, around, func(t *testing.T, runner *running.Runner) {
		time.Sleep(time.Minute)
		run, err := runner.Start(t.Context(), handbook)
		if err != nil || run.State != running.Running || run.Reason != running.Manual || run.Questions != 3 {
			t.Errorf("started was %+v, %v", run, err)
		}
		if _, err := runner.Start(t.Context(), handbook); !errors.Is(err, running.ErrRunning) {
			t.Errorf("a second run: %v", err)
		}
		time.Sleep(time.Minute)
		if runs := around.ended(); len(runs) != 1 || runs[0].State != running.Completed {
			t.Errorf("the runs are %+v", runs)
		}
	}, handbook)
}

func TestARunThatCountsAsInterruptedIsLeftAlone(t *testing.T) {
	around := &installation{silent: true}
	during(t, around, wait(20*time.Minute), handbook)
	if runs := around.ended(); len(runs) != 1 || runs[0].Error != "" || around.verdicts != nil ||
		len(around.calls) != 1 {
		t.Errorf("the runs are %+v after %d questions", runs, len(around.calls))
	}
}

func TestARunThatTheUnitCutsOffIsNotJudged(t *testing.T) {
	around := &installation{}
	during(t, around, wait(10*time.Minute+time.Second), handbook)
	if runs := around.ended(); len(runs) != 1 || runs[0].State != running.Running || around.verdicts != nil {
		t.Errorf("the runs are %+v", runs)
	}
}
