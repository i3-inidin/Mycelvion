package reports_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/reports"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/asking"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/checking"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/planning"
)

// report returns what the collector gets when questions end like this.
func report(t *testing.T, awaited []string, results ...asking.Result) string {
	t.Helper()
	installation := servicetest.New(t)
	collector, settings := installation.StartCollector()
	_, err := unittest.Run(t, installation, "k05", settings, func(_ context.Context, base *unit.Base) error {
		made := reports.New(base.Telemetry, base.Log, servicetest.Catalogue(t, "k05"))
		for index := range results {
			made.Ended(&results[index])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	collector.Await(t, "k05", awaited...)
	return collector.Reported("k05")
}

func TestAnAnswerInTimeIsNotLate(t *testing.T) {
	said := report(t, []string{"k05.answers.duration", "k05.answers.first_claim", "k05.answers.steps"}, asking.Result{
		Answer: answers.Answer{Outcome: answers.Answered}, QuestionClass: planning.Simple,
		Duration: 6 * time.Second, FirstClaim: 3 * time.Second,
		Steps: map[asking.Step]time.Duration{asking.Planning: time.Second},
	})
	for _, name := range []string{
		"answers.late", "answers.abstained", "answers.impossible", "claims.dropped", "preferences.unread",
		"instructions.handled",
	} {
		if strings.Contains(said, name) {
			t.Errorf("the collector gets %s", name)
		}
	}
}

func TestWhatDidNotGoWellIsCounted(t *testing.T) {
	cause := &answers.Failure{Part: answers.Model, Cause: errors.New("no JSON")}
	said := report(t, []string{
		"k05.answers.late", "first_claim", "complete", "k05.claims.dropped", "unsupported", "k05.answers.abstained",
		"insufficient", "k05.answers.impossible", "k05.internal.bad_response", "k05.halted.halt", "no JSON",
		"k05.preferences.unread", "k05.unavailable.not_built", "k05.instructions.handled", "failed",
		"k05.unavailable.overloaded",
	}, asking.Result{
		Answer: answers.Answer{
			Outcome: answers.Answered, Memory: answers.Unread,
			Remembered: []answers.Remembered{{State: answers.Failed}},
		},
		Unread:   servicetest.Catalogue(t, "k05").New("unavailable.not_built"),
		Unstored: []error{servicetest.Catalogue(t, "k05").New("unavailable.overloaded")},
	}, asking.Result{
		Answer:        answers.Answer{Outcome: answers.Abstained, Abstention: answers.Insufficient},
		QuestionClass: planning.Simple, Duration: 7 * time.Second, FirstClaim: 4 * time.Second,
		Dropped: map[checking.Drop]int{checking.Unsupported: 2},
	}, asking.Result{
		Run:    wire.NewID(),
		Answer: answers.Answer{Outcome: answers.Unavailable, Unavailable: answers.Model}, Cause: cause,
	}, asking.Result{
		Answer: answers.Answer{Outcome: answers.Unavailable},
		Cause:  servicetest.Catalogue(t, "k05").New("halted.halt"), Refused: errors.New("halted for the caller"),
	})
	if strings.Contains(said, "halted for the caller") {
		t.Error("what the caller gets as an error is in the log twice")
	}
}
