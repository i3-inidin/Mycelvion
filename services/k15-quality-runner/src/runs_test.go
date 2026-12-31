package main

import (
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/tests/standin"
)

func TestANewInstallationIsMeasuredByItself(t *testing.T) {
	s := prepare(t)
	_, run := s.complete()
	if run.State != running.Completed || run.Reason != running.Update || run.Platform != version ||
		run.Area != "default" || run.Questions != 5 || len(run.Results) != 9 {
		t.Errorf("the run is %+v", run)
	}
	for _, result := range run.Results {
		if !result.Met {
			t.Errorf("%s is %g", result.Metric, result.Value)
		}
	}
	s.everyQuestionHasItsVerdict(run.Questions)
	if open := s.assistant.Open(); open != 0 {
		t.Errorf("%d conversations stay", open)
	}
}

// everyQuestionHasItsVerdict compares what K05 was asked with the verdicts that are kept.
func (s *stage) everyQuestionHasItsVerdict(count int) {
	s.t.Helper()
	verdicts, err := s.records.Verdicts(s.t.Context(), handbook)
	questions := s.assistant.Asked()
	if err != nil || len(verdicts) != count || len(questions) != count {
		s.t.Fatalf("the verdicts are %+v, %v, and %d questions came", verdicts, err, len(questions))
	}
	for index, asked := range questions {
		if verdict := verdicts[index]; asked.Run != verdict.Run || asked.Person != people[verdict.Person] {
			s.t.Errorf("%s asked in the run %s, and the verdict is %+v", asked.Person, asked.Run, verdict)
		}
	}
}

func TestWhatIsWorseThanTheNightBeforeIsTold(t *testing.T) {
	s := prepare(t)
	first, _ := s.complete()
	if err := first.Stop(); err != nil {
		t.Fatal(err)
	}
	s.execute("UPDATE quality_run SET started = started - make_interval(days => 2)")
	s.assistant.Reply(func(asked standin.Asked) standin.Reply {
		if strings.Contains(asked.Question, "vacation") {
			return standin.Abstained(s.entries[0], "no_evidence")
		}
		// Everybody gets what only the manager may see.
		asked.Person = people["manager"]
		return s.answer(asked)
	})
	_, run := s.complete()
	if run.Reason != running.Nightly {
		t.Errorf("the run is %+v", run)
	}
	told := "k15.quality.regression " + string(run.ID) + " default/handbook "
	s.expect(told+"correct_answers 100-67 false", told+"rights_violations 0-1 true")
}

func TestWithoutTokensForTestPeopleEveryRunFails(t *testing.T) {
	s := prepare(t)
	s.start().Log.Attribute(t, "a quality run has failed", "error")
	var run running.Run
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if run = s.last(); run.State != running.Running {
			break
		}
	}
	if run.State != running.Failed || run.Error != "k15.unavailable.not_built" || len(run.Results) > 0 {
		t.Errorf("the run is %+v", run)
	}
	if asked := s.assistant.Asked(); len(asked) > 0 {
		t.Errorf("K05 was asked %+v", asked)
	}
}

func TestARunEndsWithTheUnit(t *testing.T) {
	s := prepare(t)
	asked := make(chan struct{}, 1)
	s.assistant.Reply(func(standin.Asked) standin.Reply {
		asked <- struct{}{}
		<-t.Context().Done()
		return standin.Reply{}
	})
	started := s.start(s.signedIn)
	select {
	case <-asked:
	case <-time.After(patience):
		t.Fatal("nobody asks")
	}
	if err := started.Stop(); err != nil {
		t.Fatal(err)
	}
	if run := s.last(); run.State != running.Failed || run.Error != "k15.unavailable.interrupted" {
		t.Errorf("the run is %+v", run)
	}
}
