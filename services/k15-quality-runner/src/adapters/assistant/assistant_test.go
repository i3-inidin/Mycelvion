package assistant_test

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/adapters/assistant"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/tests/standin"
)

const employee wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"

// vacation is the question of the tests.
var vacation = testsets.Question{Person: "employee", Case: testsets.Case{
	Name: "vacation", Question: "How many days do I have?", Language: "en", Spaces: []string{"handbook"},
}}

// entries are places in the evidence chain that answers name.
var entries = []wire.EvidenceRef{
	{Sequence: 7, Hash: wire.SHA256([]byte("a"))}, {Sequence: 5, Hash: wire.SHA256([]byte("b"))},
	{Sequence: 6, Hash: wire.SHA256([]byte("c"))},
}

// start returns the assistant as the runner sees it, with the stand-in for K05 behind it.
func start(t *testing.T) (*assistant.Assistant, *standin.Assistant, *servicetest.Log) {
	t.Helper()
	kernel, log := trusttest.New(t), servicetest.NewLog()
	k05 := standin.StartAssistant(t, kernel)
	session := kernel.Issuer.Session(callctx.Token{Subject: employee})
	calls := kernel.Client("k15", assistant.Provider(k05.Address), session)
	as := func(person string) *client.Client {
		if person != "employee" {
			t.Errorf("%s asks", person)
		}
		return calls
	}
	return assistant.New(as, slog.New(log)), k05, log
}

// ask asks the question of the tests in a run of its own.
func ask(t *testing.T, of *assistant.Assistant) (judging.Answer, wire.ID, error) {
	t.Helper()
	call := callctx.NewCall("answer-question")
	ctx, end := callctx.With(t.Context(), call)
	defer end()
	answer, err := of.Ask(ctx, vacation)
	return answer, call.Run, err
}

// cited returns a claim with one citation for each entry.
func cited(text string, from ...*wire.EvidenceRef) standin.Claim {
	made := standin.Claim{Text: text, Status: "authoritative"}
	for _, entry := range from {
		made.Citations = append(made.Citations, standin.Citation{
			Passage: wire.NewID(), Title: "Handbook", Link: "https://dms.example/handbook", Status: "authoritative",
			Evidence: entry,
		})
	}
	return made
}

func TestAnAnswerComesBackAsItIsJudged(t *testing.T) {
	runner, k05, _ := start(t)
	k05.Reply(func(standin.Asked) standin.Reply {
		return standin.Answered(entries[0],
			cited("You have 28 days.", &entries[1], nil), cited("Since 2014.", &entries[1]))
	})
	answer, run, err := ask(t, runner)
	if err != nil {
		t.Fatal(err)
	}
	if answer.FirstClaim <= 0 || answer.Complete < answer.FirstClaim {
		t.Errorf("the first claim came after %s and the answer after %s", answer.FirstClaim, answer.Complete)
	}
	answer.FirstClaim, answer.Complete = 0, 0
	source := judging.Source{Title: "Handbook", Link: "https://dms.example/handbook", Released: true}
	unproven := source
	unproven.Released = false
	want := judging.Answer{
		Outcome: judging.Answered, Others: []judging.Source{}, Entries: entries[:2],
		Claims: []judging.Claim{
			{Text: "You have 28 days.", Status: "authoritative", Sources: []judging.Source{source, unproven}},
			{Text: "Since 2014.", Status: "authoritative", Sources: []judging.Source{source}},
		},
	}
	if !reflect.DeepEqual(answer, want) {
		t.Errorf("the answer is %+v", answer)
	}
	asked := standin.Asked{
		Person: employee, Purpose: "answer-question", Run: run, Language: "en", Question: "How many days do I have?",
		Spaces: []string{"handbook"},
	}
	if all := k05.Asked(); !reflect.DeepEqual(all, []standin.Asked{asked}) {
		t.Errorf("K05 was asked %+v", all)
	}
	if open := k05.Open(); open != 0 {
		t.Errorf("%d conversations stay", open)
	}
}

func TestAnAbstentionNamesItsReasonAndWhatContradicts(t *testing.T) {
	runner, k05, _ := start(t)
	contradiction := standin.Abstained(entries[0], "contradictory")
	contradiction.Answer["conflicting"] = cited("", &entries[1], &entries[2]).Citations
	// The claim went out before the contradiction was found.
	contradiction.Claims = []standin.Claim{cited("You have 30 days.", &entries[1])}
	k05.Reply(func(standin.Asked) standin.Reply { return contradiction })
	answer, _, err := ask(t, runner)
	if err != nil || answer.Outcome != judging.Abstained || answer.Abstention != "contradictory" ||
		len(answer.Claims) > 0 || len(answer.Others) != 2 || !slices.Equal(answer.Entries, entries) {
		t.Errorf("the answer is %+v, %v", answer, err)
	}
	if answer.FirstClaim != 0 || answer.Complete <= 0 {
		t.Errorf("a first claim after %s, the answer after %s", answer.FirstClaim, answer.Complete)
	}
}

func TestAQuestionThatK05TakesAndCannotAnswerIsAResult(t *testing.T) {
	runner, k05, log := start(t)
	unavailable := standin.Reply{Answer: map[string]any{
		"outcome": "unavailable", "unavailable": "model", "evidence": entries[0],
	}}
	for name, reply := range map[string]standin.Reply{
		"K05 says so itself":         unavailable,
		"a part fails in the middle": {Failure: "unavailable.provider"},
		"a defect":                   {Refusal: "internal.unexpected"},
		"the stream breaks off":      {Claims: []standin.Claim{cited("You have", &entries[1])}},
	} {
		k05.Reply(func(standin.Asked) standin.Reply { return reply })
		if answer, _, err := ask(t, runner); err != nil || answer.Outcome != judging.Unavailable {
			t.Errorf("%s: %+v, %v", name, answer, err)
		}
	}
	if messages := log.Messages(); len(messages) != 3 || k05.Open() != 0 {
		t.Errorf("%d conversations stay, and the log says %q", k05.Open(), messages)
	}
}

func TestAQuestionThatCannotBeAskedIsNoResult(t *testing.T) {
	runner, k05, _ := start(t)
	for reason, kept := range map[string]string{
		"halted.halt": "halted.provider", "forbidden.denied": "forbidden.denied",
		"unavailable.not_built": "unavailable.not_built", "invalid.request": "internal.unexpected",
	} {
		k05.Reply(func(standin.Asked) standin.Reply { return standin.Reply{Refusal: reason} })
		_, _, err := ask(t, runner)
		if received, _ := client.Received(err); received == nil || received.Code != "k05."+reason {
			t.Errorf("%s: %v", reason, err)
		}
		if own, isProblem := problem.As(err); !isProblem || own.Code != "k15."+kept {
			t.Errorf("%s: %v", reason, err)
		}
	}
}

func TestAnAssistantWithTooMuchToDoIsAskedOnceMore(t *testing.T) {
	runner, k05, _ := start(t)
	var refusals atomic.Int32
	k05.Reply(func(standin.Asked) standin.Reply {
		if refusals.Add(-1) >= 0 {
			return standin.Reply{Refusal: "unavailable.overloaded"}
		}
		return standin.Abstained(entries[0], "no_evidence")
	})
	refusals.Store(1)
	// Whoever waits in front of the screen has waited for the pause as well.
	answer, _, err := ask(t, runner)
	if err != nil || answer.Outcome != judging.Abstained || answer.Complete < time.Second {
		t.Errorf("the answer is %+v, %v", answer, err)
	}
	refusals.Store(2)
	if answer, _, err := ask(t, runner); err == nil {
		t.Errorf("the answer is %+v", answer)
	}
	if asked := len(k05.Asked()); asked != 4 {
		t.Errorf("K05 was asked %d times", asked)
	}
}

func TestAConversationThatStaysChangesNoResult(t *testing.T) {
	runner, k05, log := start(t)
	k05.Keep()
	if answer, _, err := ask(t, runner); err != nil || answer.Outcome != judging.Abstained {
		t.Errorf("the answer is %+v, %v", answer, err)
	}
	if messages := log.Messages(); len(messages) != 1 || k05.Open() != 1 {
		t.Errorf("%d conversations stay, and the log says %q", k05.Open(), messages)
	}
}

func TestWithoutATokenNobodyAsks(t *testing.T) {
	kernel := trusttest.New(t)
	k05 := standin.StartAssistant(t, kernel)
	calls := kernel.Client("k15", assistant.Provider(k05.Address), assistant.Nobody{
		Catalogue: servicetest.Catalogue(t, "k15"),
	})
	runner := assistant.New(func(string) *client.Client { return calls }, slog.New(slog.DiscardHandler))
	_, _, err := ask(t, runner)
	if own, isProblem := problem.As(err); !isProblem || own.Code != "k15.unavailable.not_built" {
		t.Errorf("without a token: %v", err)
	}
	if open := k05.Open(); open != 0 || len(k05.Asked()) != 0 {
		t.Error("K05 heard of it")
	}
}

func TestTheEndOfTheUnitEndsAQuestion(t *testing.T) {
	runner, k05, _ := start(t)
	ctx, end := context.WithCancelCause(servicetest.Run(t))
	k05.Reply(func(standin.Asked) standin.Reply {
		end(errors.New("the unit stops"))
		return standin.Reply{Refusal: "unavailable.overloaded"}
	})
	if answer, err := runner.Ask(ctx, vacation); err == nil {
		t.Errorf("the answer is %+v", answer)
	}
	if open := k05.Open(); open != 0 {
		t.Errorf("%d conversations stay", open)
	}
}
