// Tests of questions whose instance has died.

package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/api"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/asking"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/lost"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/tests/standin"
)

// journal returns what an instance writes into the evidence chain and reads from it.
func (s *stage) journal() *journal.Journal {
	calls := s.Client("k05", evidence.Provider(s.Chain.Address), nil)
	return journal.New(evidence.NewWriter("k05", calls, api.Catalogue), evidence.NewReader(calls), api.Catalogue)
}

// lastQuestion returns the entry of the last question, as the end of the question names it.
func (s *stage) lastQuestion() (entry string) {
	s.t.Helper()
	err := s.journal().Questions(servicetest.Run(s.t), time.Now().Add(-time.Hour), func(each lost.Question) {
		entry = each.Entry
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return entry
}

func TestAQuestionOfADeadInstanceGetsItsEnd(t *testing.T) {
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	stage.ask("", question) // This one has its end.
	chain, run := stage.journal(), servicetest.Run(t)
	entry, err := chain.Asked(run, asking.Asked{Text: question, Channel: "web", Class: "confidential"})
	if err != nil {
		t.Fatal(err)
	}
	finder := lost.New(postgres.New(stage.database, nil, nil, 1), chain)
	finder.Now = func() time.Time { return time.Now().Add(lost.Patience + time.Minute) }
	for _, want := range []int{1, 0} {
		if ended, err := finder.Round(servicetest.Run(t)); err != nil || ended != want {
			t.Errorf("%d questions are lost, not %d, %v", ended, want, err)
		}
		// A restored database looks again at questions that have their end.
		stage.execute("UPDATE settled SET known = known - interval '1 hour'")
	}
	found := stage.written("f.answer", "")
	if found["question"] != entry.Form() || found["outcome"] != "unavailable" ||
		found["reason"] != "k05.internal.lost" || found["abstained"] != false {
		t.Errorf("f.answer has %v", found)
	}
	ends := stage.Chain.Entries("f.answer")
	if call, _ := callctx.From(run); len(ends) != 2 || ends[1].Run != call.Run {
		t.Errorf("the ends are %+v", ends)
	}
	// The instance was only very slow. Its question has an end already and gets no other one.
	_, err = chain.Answered(run, &asking.Result{
		Asked: entry, Refused: context.DeadlineExceeded, Answer: answers.Answer{Outcome: answers.Unavailable},
	})
	if received, _ := client.Received(err); received == nil || !received.HasReason("conflict.idempotency") {
		t.Errorf("a second end of the question gets %v", err)
	}
}

// Nobody but the assistant itself says what was asked. The unit says which entry it has stopped at.
func TestAQuestionBySomebodyElseStopsTheSearch(t *testing.T) {
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	stage.ask("", question)
	forged := stage.Chain.Only(t, "f.question")
	forged.Source = "k05-another"
	stage.Chain.Forge(t, forged)
	finder := lost.New(postgres.New(stage.database, nil, nil, 1), stage.journal())
	finder.Now = func() time.Time { return time.Now().Add(lost.Patience + time.Minute) }
	ended, err := finder.Round(servicetest.Run(t))
	if ended != 0 || !errors.Is(err, evidence.ErrWriter) || !errors.Is(finder.Fault(), evidence.ErrWriter) {
		t.Errorf("%d questions are lost, %v, and the notice is %v", ended, err, finder.Fault())
	}
}
