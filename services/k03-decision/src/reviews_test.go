// Tests of the running unit with decisions that were made before: who sees them, and what they say.

package main

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// past has what the tests look at in a PastDecision.
type past struct {
	ID        wire.ID          `json:"id"`
	Principal wire.Pseudonym   `json:"principal"`
	Action    string           `json:"action"`
	Resource  string           `json:"resource"`
	Result    string           `json:"result"`
	Reason    string           `json:"reason"`
	Evidence  wire.EvidenceRef `json:"evidence"`
}

// explained has what the tests look at in an Explanation.
type explained struct {
	Decision past `json:"decision"`
	Steps    []struct {
		Name    string `json:"name"`
		Outcome string `json:"outcome"`
		Detail  string `json:"detail"`
	} `json:"steps"`
}

// looksBack asks about decisions of a run with a token, as K17 does, and returns the code of the refusal.
func (s *stage) looksBack(claims callctx.Token, operation string, input client.Input, into any) string {
	s.t.Helper()
	_, err := s.calls("k17", claims).Call(under(s.t, "audit"), operation, input, into)
	if err == nil {
		return ""
	}
	received, answered := client.Received(err)
	if !answered {
		s.t.Fatal(err)
	}
	return received.Code
}

// decides lets somebody ask for the same document in a run and returns what the evidence says about it.
func (s *stage) decides(run *callctx.Call, person wire.Pseudonym, reason string) past {
	s.t.Helper()
	ctx, cancel := callctx.With(s.t.Context(), *run)
	defer cancel()
	decided, err := s.asks(person).Decide(ctx, decision.Question{
		Action: "read", Resource: document("doc-1", "g-team"),
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return past{
		ID: decided.ID, Principal: person, Action: "read", Resource: "Document/doc-1", Result: decided.Result,
		Reason: reason, Evidence: decided.Evidence,
	}
}

func TestReviewersSeeTheDecisionsOfARun(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	run, other := callctx.NewCall(answering), callctx.NewCall(answering)
	var made []past
	for _, asks := range []struct {
		person wire.Pseudonym
		reason string
	}{{anna, ""}, {bob, "no_permit"}, {anna, ""}} {
		made = append(made, stage.decides(&run, asks.person, asks.reason))
		stage.decides(&other, asks.person, asks.reason)
	}
	list := func(claims callctx.Token, more url.Values) ([]past, string) {
		t.Helper()
		query := url.Values{"run": {string(run.Run)}}
		maps.Copy(query, more)
		var found []past
		code := stage.looksBack(claims, "listDecisions", client.Input{Query: query}, &found)
		return found, code
	}
	first := strconv.FormatUint(made[0].Evidence.Sequence, 10)
	for name, test := range map[string]struct {
		area     wire.Area
		more     url.Values
		expected []past
	}{
		"all":                       {"", nil, made},
		"only one":                  {"", url.Values{"limit": {"1"}}, made[:1]},
		"what follows":              {"", url.Values{"after": {first}}, made[1:]},
		"one that follows":          {"", url.Values{"after": {first}, "limit": {"1"}}, made[1:2]},
		"a run of another area":     {"sales", nil, nil},
		"behind the end of the run": {"", url.Values{"after": {"1000000"}}, nil},
	} {
		found, code := list(callctx.Token{Subject: dora, Area: test.area}, test.more)
		if code != "" || !slices.Equal(found, test.expected) {
			t.Errorf("%s: %+v, %s", name, found, code)
		}
	}
	if found, code := list(callctx.Token{Subject: bob}, nil); code != "k03.forbidden.denied" || len(found) != 0 {
		t.Errorf("somebody without the right sees %+v, %s", found, code)
	}
}

func TestPeopleLearnWhyTheirRequestWasDenied(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	run := callctx.NewCall(answering)
	made := stage.decides(&run, bob, "no_permit")
	explain := func(claims callctx.Token, id wire.ID) (explained, string) {
		t.Helper()
		var found explained
		code := stage.looksBack(claims, "explainDecision", client.Input{
			Path: map[string]string{"decision": string(id)}, Query: url.Values{"run": {string(run.Run)}},
		}, &found)
		return found, code
	}
	found, code := explain(callctx.Token{Subject: bob}, made.ID)
	steps := make([]string, len(found.Steps))
	for index, step := range found.Steps {
		steps[index] = fmt.Sprintf("%s %s %s", step.Name, step.Outcome, step.Detail)
	}
	expected := []string{
		"context passed ", "halt passed ", "principal passed ", "delegation skipped ", "admission skipped ",
		"policies failed no_permit", "evidence passed ",
	}
	if code != "" || found.Decision != made || !slices.Equal(steps, expected) {
		t.Errorf("explanation %+v, %s", found, code)
	}
	if entries := len(stage.Chain.Entries("f.access")); entries != 1 {
		t.Errorf("%d decisions, but bob asked for no right", entries)
	}

	person, reviewer := callctx.Token{Subject: bob}, callctx.Token{Subject: dora}
	elsewhere, other := callctx.Token{Subject: dora, Area: "sales"}, callctx.Token{Subject: anna}
	agent := callctx.Token{
		Subject: bob, Actor: &callctx.Actor{Subject: "a-01h2xcejqtf2nbrexx3vqjhp44"}, Delegation: wire.NewID(),
		Autonomy: "supervised", Step: &callctx.Step{Plan: wire.NewID(), Number: 1, Attempt: 1},
	}
	for name, test := range map[string]struct {
		claims   callctx.Token
		id       wire.ID
		expected string
	}{
		"a reviewer":                   {reviewer, made.ID, ""},
		"a reviewer, no such decision": {reviewer, run.Run, "k03.invalid.not_found"},
		"a reviewer in another area":   {elsewhere, made.ID, "k03.invalid.not_found"},
		"somebody else":                {other, made.ID, "k03.forbidden.denied"},
		"the person, no such decision": {person, run.Run, "k03.forbidden.denied"},
		"an agent that acts for them":  {agent, made.ID, "k03.forbidden.denied"},
	} {
		if _, code := explain(test.claims, test.id); code != test.expected {
			t.Errorf("%s: %q", name, code)
		}
	}
	stage.Chain.Fail("halted.provider")
	if _, code := explain(person, made.ID); code != "k03.halted.evidence" {
		t.Errorf("without the evidence chain: %q", code)
	}
}
