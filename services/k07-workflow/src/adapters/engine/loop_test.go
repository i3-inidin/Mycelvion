// Tests of the loop in the clock of the library, which jumps to the next event.

package engine

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"go.temporal.io/sdk/activity"
	sdklog "go.temporal.io/sdk/log"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"
)

// stage plays the engine for one run and notes when the run advances.
type stage struct {
	*testsuite.TestWorkflowEnvironment

	begin time.Time
	calls []time.Duration
}

// newStage prepares a run whose advances the test answers.
func newStage(t *testing.T, advance func(s *stage) (answer, error)) *stage {
	t.Helper()
	var suite testsuite.WorkflowTestSuite
	suite.SetLogger(sdklog.NewStructuredLogger(slog.New(slog.NewTextHandler(t.Output(), nil))))
	made := &stage{TestWorkflowEnvironment: suite.NewTestWorkflowEnvironment()}
	made.begin = made.Now()
	made.RegisterWorkflowWithOptions(keepGoing, workflow.RegisterOptions{Name: loopName})
	made.RegisterActivityWithOptions(func(context.Context, string) (answer, error) {
		made.calls = append(made.calls, made.Now().Sub(made.begin).Round(time.Minute))
		return advance(made)
	}, activity.RegisterOptions{Name: advanceName})
	return made
}

// in returns an answer that lets the run wait.
func (s *stage) in(wait time.Duration) answer { return answer{Until: s.Now().Add(wait)} }

// play runs the loop to its end and returns the times of the advances.
func (s *stage) play(t *testing.T) []time.Duration {
	t.Helper()
	s.ExecuteWorkflow(loopName, "r")
	if !s.IsWorkflowCompleted() {
		t.Fatal("the loop has not ended")
	}
	if err := s.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	return s.calls
}

func TestRunGoesOnAtItsTime(t *testing.T) {
	played := newStage(t, func(s *stage) (answer, error) {
		if len(s.calls) < 3 {
			return s.in(48 * time.Hour), nil
		}
		return answer{Ended: true}, nil
	})
	want := []time.Duration{0, 48 * time.Hour, 96 * time.Hour}
	if calls := played.play(t); !slices.Equal(calls, want) {
		t.Errorf("the run went on at %v, not at %v", calls, want)
	}
}

func TestNewsComesBeforeTheTime(t *testing.T) {
	for name, waits := range map[string]func(s *stage) answer{
		"with a time":    func(s *stage) answer { return s.in(48 * time.Hour) },
		"without a time": func(*stage) answer { return answer{} },
	} {
		t.Run(name, func(t *testing.T) {
			played := newStage(t, func(s *stage) (answer, error) {
				if len(s.calls) == 1 {
					return waits(s), nil
				}
				return answer{Ended: true}, nil
			})
			played.RegisterDelayedCallback(func() { played.SignalWorkflow(news, nil) }, time.Hour)
			if calls := played.play(t); !slices.Equal(calls, []time.Duration{0, time.Hour}) {
				t.Errorf("the run went on at %v, not after an hour", calls)
			}
		})
	}
}

// Something can happen while a run advances and does not see it any more.
func TestNewsDuringAnAdvanceCounts(t *testing.T) {
	played := newStage(t, func(s *stage) (answer, error) {
		if len(s.calls) == 1 {
			s.SignalWorkflow(news, nil)
			return s.in(48 * time.Hour), nil
		}
		return answer{Ended: true}, nil
	})
	if calls := played.play(t); !slices.Equal(calls, []time.Duration{0, 0}) {
		t.Errorf("the run went on at %v, not at once", calls)
	}
}

// While K07 cannot work, the engine asks again with pauses that grow to a minute. The clock of the library
// gives up after ten attempts, the engine never does.
func TestRunStandsStillWhileK07CannotWork(t *testing.T) {
	const faults = 8
	played := newStage(t, func(s *stage) (answer, error) {
		if len(s.calls) <= faults {
			return answer{}, errors.New("k07.unavailable.provider")
		}
		return answer{Ended: true}, nil
	})
	calls := played.play(t)
	if len(calls) != faults+1 {
		t.Fatalf("%d advances instead of %d", len(calls), faults+1)
	}
	if last := calls[faults] - calls[faults-1]; last != time.Minute {
		t.Errorf("the last pause has %v instead of a minute", last)
	}
}

func TestHistoryStaysShort(t *testing.T) {
	played := newStage(t, func(s *stage) (answer, error) { return s.in(time.Hour), nil })
	played.ExecuteWorkflow(loopName, "r")
	if err := played.GetWorkflowError(); !workflow.IsContinueAsNewError(err) {
		t.Errorf("the loop does not begin a new history: %v", err)
	}
	if len(played.calls) != mostRounds {
		t.Errorf("the run advanced %d times in one history", len(played.calls))
	}
}
