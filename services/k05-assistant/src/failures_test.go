// Tests of questions that do not get an answer: every failure of K05 LLD 7 has its reaction, and the chain
// knows the end of every question.

package main

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/api"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/tests/standin"
)

// question is what the tests ask when it does not matter.
const question = "How do I travel?"

// met asks and returns how the question ended: the outcome with what is missing, or the code of the error;
// and the reason that the chain has.
func (s *stage) met(id wire.ID) (end, reason string) {
	s.t.Helper()
	before := len(s.Chain.Entries("f.answer"))
	var answer answers.Answer
	operation, input := asked(id, question)
	_, end = s.call(anna, operation, input, &answer)
	if end == "" {
		end = strings.TrimSpace(fmt.Sprintf("%s %s%s", answer.Outcome, answer.Abstention, answer.Unavailable))
	}
	questions, ends := len(s.Chain.Entries("f.question")), len(s.Chain.Entries("f.answer"))
	if questions != before+1 || ends != before+1 {
		s.t.Errorf("the chain has %d questions and %d ends, not %d", questions, ends, before+1)
	}
	reason, _ = s.fields("f.answer")["reason"].(string)
	return end, reason
}

// turns returns how many answers the unit keeps.
func (s *stage) turns() int { return s.count("SELECT count(*) FROM turn") }

// expect asks after a component has got an error to return, and checks the end.
func (s *stage) expect(provider, code string, part answers.Missing) {
	s.t.Helper()
	want, cause := "unavailable "+string(part), provider+"."+code
	switch class, _, _ := strings.Cut(code, "."); {
	case code == "forbidden.no_model":
		want, cause = "abstained not_allowed_model", ""
	case code == "forbidden.budget":
		want = "unavailable budget"
	case code == "unavailable.deadline":
		cause = "k05." + code // It is the time of the answer that was over.
	case class == "forbidden":
		want = "forbidden.denied"
	case class == "invalid" || class == "conflict":
		want = "internal.unexpected"
	}
	if end, reason := s.met(""); end != want || reason != cause {
		s.t.Errorf("%s from %s: %s because of %q, not %s", code, provider, end, reason, want)
	}
}

func TestEveryErrorOfK09AndK10HasItsEnd(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	for _, entry := range stage.knowledge.Errors.Entries() {
		stage.knowledge.Fail(entry.Code)
		stage.expect("k09", entry.Code, answers.Knowledge)
	}
	stage.knowledge.Fail("")
	// An early step that fails would hide the later ones, so the last one comes first.
	for _, kind := range []standin.Kind{standin.Judgement, standin.Draft, standin.Plan} {
		for _, entry := range stage.models.Errors.Entries() {
			stage.models.Set(kind, func(standin.Order) standin.Reply { return standin.Reply{Reason: entry.Code} })
			stage.expect("k10", entry.Code, answers.Model)
		}
	}
}

// Whatever went out before, an answer that breaks off is none.
func TestAnAnswerThatBreaksOff(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."), standin.Original("Book early."))
	stage.models.Set(standin.Draft, func(order standin.Order) standin.Reply {
		reply := standin.Claims(order.Repeat(2)...)
		reply.Breaks = "unavailable.answer_broken"
		return reply
	})
	heard, err := stage.listen(stage.begin(anna), question)
	if err != nil {
		t.Fatal(err)
	}
	var answer answers.Answer
	end := heard[len(heard)-1]
	if err := json.Unmarshal(end.data, &answer); err != nil || end.name != "done" {
		t.Fatalf("the last event is %s, %v", end.name, err)
	}
	if answer.Outcome != answers.Unavailable || answer.Unavailable != answers.Model || len(answer.Claims) != 0 {
		t.Errorf("the answer is %+v", answer)
	}
	entry := stage.fields("f.answer")
	if entry["reason"] != "k10.unavailable.answer_broken" || entry["claims"] != 0.0 {
		t.Errorf("f.answer has %v", entry)
	}
}

func TestWithoutTheTrustKernelThereIsNoAnswer(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	operation, input := asked("", question)
	refused := func(want string) {
		t.Helper()
		if _, code := stage.call(anna, operation, input, nil); code != want {
			t.Errorf("the question gets %q, not %s", code, want)
		}
	}
	stage.Chain.Fail("halted.provider")
	refused("halted.evidence")
	stage.Chain.Fail("")
	stage.Vault.Fail("halted.provider")
	refused("halted.keys")
	stage.Vault.Fail("")
	if orders := stage.models.Orders(standin.Plan); len(orders) != 0 {
		t.Errorf("the models got %d orders", len(orders))
	}
	// The chain fails while the answer is in work.
	stage.models.Set(standin.Judgement, func(standin.Order) standin.Reply {
		stage.Chain.Fail("halted.provider")
		return standin.Judge("supported")
	})
	refused("halted.evidence")
	stage.Chain.Fail("")
	if kept := stage.turns(); kept != 0 {
		t.Errorf("%d answers are kept", kept)
	}
}

// Nobody works on an answer that could not be kept.
func TestWithoutTheDatabaseThereIsNoAnswer(t *testing.T) {
	stage := start(t)
	id := stage.begin(anna)
	// The unit is not ready without its database, but it answers.
	calls := stage.as(callctx.Token{Subject: anna})
	storetest.Outage(t, func() {
		for _, each := range []wire.ID{id, ""} {
			operation, input := asked(each, question)
			if _, code := stage.send(calls, operation, input, nil); code != "unavailable.provider" {
				t.Errorf("%s gets %q", operation, code)
			}
		}
	})
	questions, orders := stage.Chain.Entries("f.question"), stage.models.Orders(standin.Plan)
	if len(questions) != 0 || len(orders) != 0 {
		t.Errorf("the chain has %d questions, the models got %d orders", len(questions), len(orders))
	}
}

func TestWithoutCataloguesThereIsNoAnswer(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	if err := stage.unit.Stop(); err != nil {
		t.Fatal(err)
	}
	stage.Rules.Fail("halted.provider")
	stage.unit = stage.Start(component(), stage.settings)
	address := "https://" + stage.unit.Log.Attribute(t, "ready", "address")
	calls := stage.Client("k01", client.Provider{Workload: "k05", Address: address, Contract: api.Assistant},
		stage.Issuer.Session(callctx.Token{Subject: anna}))
	operation, input := asked("", question)
	ends := func(want string) func() bool {
		return func() bool {
			_, code := stage.send(calls, operation, input, nil)
			return code == want
		}
	}
	stage.wait("the refusal", ends("halted.provider"))
	if questions := stage.Chain.Entries("f.question"); len(questions) != 0 {
		t.Errorf("the chain has %d questions", len(questions))
	}
	stage.Rules.Fail("")
	stage.wait("an answer", ends(""))
}

func TestAHaltEndsAnswersInWork(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	id := stage.begin(anna)
	stage.models.Set(standin.Draft, func(standin.Order) standin.Reply {
		stage.Halts.Set(halt.Halt{Scope: halt.Installation})
		return standin.Reply{Wait: make(chan struct{})}
	})
	if end, reason := stage.met(id); end != "halted.halt" || reason != "k05.halted.halt" {
		t.Errorf("the question ends with %s because of %q", end, reason)
	}
	stage.Halts.Set()
	stage.wait("the end of the halt", func() bool {
		_, code := stage.call(anna, "getConversation", about(id), nil)
		return code == ""
	})
	_, err := stage.listen(id, question)
	if received, answered := client.Received(err); !answered || received.Code != "k05.halted.halt" {
		t.Errorf("the stream ends with %v", err)
	}
	if kept := stage.turns(); kept != 0 {
		t.Errorf("%d answers are kept", kept)
	}
}

// Whoever has left gets nothing. Somebody whose time is over learns shortly before that what was missing, if
// that still comes in time; an answer never looks like a whole one.
func TestNobodyWaitsAnyMore(t *testing.T) {
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	calls, ends := stage.as(callctx.Token{Subject: anna}), 0
	ask := func(ctx context.Context, meanwhile func()) {
		t.Helper()
		stage.models.Set(standin.Draft, func(standin.Order) standin.Reply {
			meanwhile()
			return standin.Reply{Wait: make(chan struct{})}
		})
		operation, input := asked("", question)
		var answer answers.Answer
		_, err := calls.Call(ctx, operation, input, &answer)
		if err == nil && (answer.Outcome != answers.Unavailable || answer.Unavailable != answers.Model) {
			t.Errorf("the answer is %+v", answer)
		}
		ends++
		stage.wait("the end", func() bool { return len(stage.Chain.Entries("f.answer")) == ends })
		if entry := stage.fields("f.answer"); entry["reason"] != "k05.unavailable.deadline" {
			t.Errorf("f.answer has %v", entry)
		}
	}
	ctx, leave := context.WithCancel(servicetest.Run(t))
	ask(ctx, leave)
	ctx, end := context.WithTimeout(servicetest.Run(t), 2*time.Second)
	defer end()
	ask(ctx, func() {})
}

// A unit that is told to stop leaves no question without its end.
func TestAStopEndsAnswersInWork(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	stopped := make(chan error, 1)
	stage.models.Set(standin.Draft, func(standin.Order) standin.Reply {
		go func() { stopped <- stage.unit.Stop() }()
		return standin.Reply{Wait: make(chan struct{})}
	})
	if end, reason := stage.met(""); end != "unavailable.deadline" || reason != "k05.unavailable.deadline" {
		t.Errorf("the question ends with %s because of %q", end, reason)
	}
	if err := <-stopped; err != nil {
		t.Errorf("the unit ends with %v", err)
	}
}
