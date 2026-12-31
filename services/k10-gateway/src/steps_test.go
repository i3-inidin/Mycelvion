// Tests of calls that carry out the step of an agent (K10 LLD 3.3).

package main

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/steps"
)

// homeStep is the target of a step that asks the model in the installation about internal data.
const homeStep = "k10:answer/internal/fixed:home"

// kept presents one and the same token with every call.
type kept struct {
	session *trusttest.Session
	once    sync.Once
	text    string
	key     *jose.LocalSigner
	err     error
}

// Token implements client.Tokens.
func (k *kept) Token(ctx context.Context, call callctx.Call, audience string) (string, *jose.LocalSigner, error) {
	k.once.Do(func() { k.text, k.key, k.err = k.session.Token(ctx, call, audience) })
	return k.text, k.key, k.err
}

// step returns a component that calls with the token of a step of the employee's agent. K02 has derived
// the token for the component through which it goes, if there is one.
func (s *stage) step(workload string, step callctx.Step, through wire.Pseudonym) *caller {
	s.t.Helper()
	step.Plan, step.Number, step.Attempt = wire.NewID(), 2, 1
	token := callctx.Token{
		Subject: employee, Area: area, Delegation: wire.NewID(), Autonomy: "supervised", Step: &step,
		Actor: &callctx.Actor{Subject: "a-01h2xcejqtf2nbrexx3vqjhp44"},
	}
	if through != "" {
		token.Actor = &callctx.Actor{Subject: through, Actor: token.Actor}
	}
	return &caller{s, s.Client(workload, s.provider(), &kept{session: s.Issuer.Session(token)}), &token}
}

// results returns the results of the steps with their reasons.
func (s *stage) results() []string {
	s.t.Helper()
	var results []string
	for _, entry := range fieldsOf[steps.Entry](s, "t.step") {
		results = append(results, entry.Result+" "+entry.Reason)
	}
	return results
}

func TestAStepCallsAModelOnce(t *testing.T) {
	stage := start(t)
	stage.stock()
	agent := stage.step("k06-proxy", callctx.Step{Target: homeStep}, "")
	request := client.Input{Body: question("internal", nil)}
	var answer written
	if _, code := agent.call("generate", request, &answer); code != "" {
		t.Fatal(code)
	}
	if _, code := agent.call("generate", request, nil); code != "k10.forbidden.step" {
		t.Errorf("the second use ends with %q", code)
	}
	if reached := len(stage.outlet.got()); reached != 1 {
		t.Errorf("%d calls have reached the adapter", reached)
	}
	entries, step := fieldsOf[steps.Entry](stage, "t.step"), agent.token.Step
	if len(entries) != 2 || entries[0].Token != entries[1].Token {
		t.Fatalf("entries %+v", entries)
	}
	if results := stage.results(); !slices.Equal(results, []string{"done ", "refused token_consumed"}) {
		t.Errorf("results %v", results)
	}
	if first := entries[0]; first.Plan != step.Plan || first.Number != 2 || first.Attempt != 1 {
		t.Errorf("entry %+v", first)
	}
	if entry := stage.Chain.Only(t, "f.model"); entry.Principal != employee || answer.Evidence.Sequence == 0 {
		t.Errorf("entry %+v, evidence %+v", entry, answer.Evidence)
	}
}

func TestOnlyOneOfSeveralUsesCounts(t *testing.T) {
	stage := start(t)
	stage.stock()
	agent := stage.step("k06-proxy", callctx.Step{Target: homeStep}, "")
	request := client.Input{Body: question("internal", nil)}
	codes := make([]string, 8)
	var uses sync.WaitGroup
	for index := range codes {
		uses.Go(func() { _, codes[index] = agent.call("generate", request, nil) })
	}
	uses.Wait()
	slices.Sort(codes)
	if codes[0] != "" || codes[1] != "k10.forbidden.step" || codes[7] != "k10.forbidden.step" {
		t.Errorf("the uses end with %q", codes)
	}
}

func TestAStepIsNoOtherCall(t *testing.T) {
	stage := start(t)
	stage.stock()
	for _, target := range []string{
		"k10:answer/internal/default", "k10:answer/public/fixed:home", "k10:extract/internal/fixed:home",
		"k10:answer/internal/fixed:home2", "k09:search", "",
	} {
		agent := stage.step("k06-proxy", callctx.Step{Target: target}, "")
		if _, code := agent.call("generate", client.Input{Body: question("internal", nil)}, nil); code !=
			"k10.forbidden.step" {
			t.Errorf("a step for %q ends with %q", target, code)
		}
	}
	if results := stage.results(); len(results) != 6 || len(slices.Compact(results)) != 1 ||
		results[0] != "refused step_mismatch" {
		t.Errorf("results %v", results)
	}
	if got := stage.outlet.got(); len(got) != 0 {
		t.Errorf("the adapter got %+v", got)
	}
}

// The assistant asks for its own step and answers for it. K10 only makes sure that each of its tokens
// counts once and serves nobody else.
func TestTheAssistantAsksForItsStep(t *testing.T) {
	stage := start(t)
	stage.stock()
	derived := callctx.Step{Target: "k05:conversation/new", Derived: 1}
	request := client.Input{Body: question("internal", nil)}
	assistant := stage.step("k05", derived, "s-k05")
	for _, expected := range []string{"", "k10.forbidden.step"} {
		if _, code := assistant.call("generate", request, nil); code != expected {
			t.Errorf("the assistant: %q, expected %q", code, expected)
		}
	}
	if _, code := stage.step("k08", derived, "s-k05").call("generate", request, nil); code != "k10.forbidden.step" {
		t.Errorf("somebody else: %q", code)
	}
	if results := stage.results(); len(results) != 0 {
		t.Errorf("results %v", results)
	}
	if refusals := stage.Chain.Entries("system.refused"); len(refusals) != 2 {
		t.Errorf("refusals %+v", refusals)
	}
}

// Whoever plans for an agent has to know what became of a step, also when nobody has got an answer.
func TestEveryStepHasAResult(t *testing.T) {
	stage := start(t)
	stage.stock()
	for _, test := range []struct {
		name   string
		change func()
		result string
	}{
		{"nothing is wrong", func() {}, "done "},
		{"no budget", func() { stage.purse.grant(0) }, "refused not_executed"},
		{"no K16", func() { stage.purse.fail("halted.provider") }, "failed halted"},
		{"no provider", func() {
			stage.purse.fail("")
			stage.purse.grant(1_000)
			stage.outlet.fail("unavailable.provider_failed")
		}, "failed target_error"},
		{"an answer that breaks off", func() {
			stage.outlet.fail("")
			stage.outlet.breakOff()
		}, "failed target_error"},
	} {
		test.change()
		ended := false
		agent := stage.step("k06-proxy", callctx.Step{Target: homeStep}, "")
		code := agent.watch(t.Context(), "generate", question("internal", object{"stream": true}),
			func(name string, _ []byte) bool {
				ended = name == "done"
				return !ended
			})
		results := stage.results()
		if last := results[len(results)-1]; last != test.result || ended != (code == "") {
			t.Errorf("%s: %q after %q", test.name, last, code)
		}
	}
	if results := stage.results(); len(results) != 5 {
		t.Errorf("results %v", results)
	}
}

// I-07: K03 learns what has touched the session of an agent. Only its proxy knows that.
func TestTheMarksOfASessionGoToK03(t *testing.T) {
	stage := start(t)
	stage.stock()
	request := client.Input{
		Body: question("internal", nil), Header: http.Header{decision.SessionHeader: {"ui=1; sd=0; ee=0"}},
	}
	if _, code := stage.as("k06-proxy", employee).call("generate", request, nil); code != "" {
		t.Errorf("from the proxy: %q", code)
	}
	asked := stage.Rules.Asked()
	if marks := asked[len(asked)-1].Session; marks == nil || *marks != (decision.Session{UntrustedInput: true}) {
		t.Errorf("K03 learns %+v", marks)
	}
	if _, code := stage.as("k05", employee).call("generate", request, nil); code != "k10.invalid.request" {
		t.Errorf("from somebody else: %q", code)
	}
}
