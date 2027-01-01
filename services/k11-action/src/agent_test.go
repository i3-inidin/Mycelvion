// The agent of the tests: how it asks K11, and what it learns.

package main

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/api"
)

// Mails that the agent declares: to a colleague, to somebody outside the organisation, and one that a person
// has to see first by the rule of these tests.
const (
	lunch     = `{"to":["ben@example.org"],"subject":"Lunch","body":"At noon?"}`
	abroad    = `{"to":["cy@example.com"],"subject":"Lunch","body":"At noon?"}`
	agreement = `{"to":["ben@example.org"],"subject":"Contract","body":"Please sign it."}`
)

// attempt is one attempt of a plan step with the token of the agent for it. K02 gives out one token for an
// attempt, so every call brings the same.
type attempt struct {
	claims callctx.Token
	run    wire.ID
	// deadline is that of the run, if it has one.
	deadline time.Time

	text string
	key  *jose.LocalSigner
}

// Token implements client.Tokens.
func (a *attempt) Token(context.Context, callctx.Call, string) (string, *jose.LocalSigner, error) {
	return a.text, a.key, nil
}

// permit returns an attempt in a run with a token of K02.
func (s *stage) permit(claims callctx.Token, run wire.ID) *attempt {
	s.t.Helper()
	made := &attempt{claims: claims, run: run}
	var err error
	made.text, made.key, err = s.Issuer.Session(claims).Token(s.t.Context(), callctx.Call{Caller: "k06"}, "k11")
	if err != nil {
		s.t.Fatal(err)
	}
	return made
}

// first returns the first attempt of the only step of a new plan.
func (s *stage) first() *attempt {
	s.t.Helper()
	return s.permit(neighbourstest.StepToken(1), wire.NewID())
}

// second returns the second attempt of the same step.
func (s *stage) second(first *attempt) *attempt {
	s.t.Helper()
	claims, step := first.claims, *first.claims.Step
	step.Attempt = 2
	claims.Step = &step
	return s.permit(claims, first.run)
}

// mail returns the request in which the agent declares a mail, with a key of its own.
func (a *attempt) mail(parameters string) client.Input {
	return client.Input{
		Header: http.Header{"Idempotency-Key": {string(wire.NewID())}},
		Body: map[string]any{
			"plan_step": fmt.Sprintf("%s/%d", a.claims.Step.Plan, a.claims.Step.Number), "action": "mail.send",
			"tool": "mail-gateway@1.4.0", "target": neighbourstest.Mailbox, "parameters": jsontext.Value(parameters),
		},
	}
}

// with returns the request with another member.
func with(request client.Input, name string, value any) client.Input {
	body, _ := request.Body.(map[string]any)
	changed := maps.Clone(body)
	changed[name], request.Body = value, changed
	return request
}

// told is what the agent learns about a declaration.
type told struct {
	ID           wire.ID          `json:"id"`
	State        string           `json:"state"`
	Result       string           `json:"result"`
	Referral     wire.ID          `json:"referral"`
	Token        string           `json:"token"`
	TokenExpires wire.Timestamp   `json:"token_expires"`
	Execution    wire.ID          `json:"execution"`
	Evidence     wire.EvidenceRef `json:"evidence"`
	StepEvidence wire.EvidenceRef `json:"step_evidence"`
}

// call sends a request of the agent. It returns why there is no answer, or nil.
func (s *stage) call(by *attempt, operation string, input client.Input, into any) *problem.Problem {
	s.t.Helper()
	return s.callFrom("k06-proxy", by, operation, input, into)
}

// callFrom does the same for a component that acts for the agent.
func (s *stage) callFrom(
	component string, by *attempt, operation string, input client.Input, into any,
) *problem.Problem {
	s.t.Helper()
	calls := s.Client(component, client.Provider{Workload: "k11", Address: s.address, Contract: api.Action}, by)
	call := callctx.NewCall(neighbourstest.Purpose)
	call.Run, call.Deadline = by.run, by.deadline
	ctx, cancel := callctx.With(s.t.Context(), call)
	defer cancel()
	_, err := calls.Call(ctx, operation, input, into)
	if err == nil {
		return nil
	}
	if refused, answered := client.Received(err); answered {
		return refused
	}
	failed, known := problem.As(err)
	if !known {
		s.t.Fatal(err)
	}
	return failed
}

// declare sends a declaration and returns the answer, or the reason why there is none.
func (s *stage) declare(by *attempt, request client.Input) (told, string) {
	s.t.Helper()
	var answer told
	refused := s.call(by, "declare", request, &answer)
	return answer, reason(refused)
}

// allowed sends a declaration that has to get its token.
func (s *stage) allowed(by *attempt, request client.Input) told {
	s.t.Helper()
	made, refused := s.declare(by, request)
	if refused != "" || made.State != "allowed" || made.Result != "allow" || made.Token == "" {
		s.t.Fatalf("%q, %+v", refused, made)
	}
	return made
}

// about calls an operation on a declaration.
func (s *stage) about(by *attempt, operation string, declaration wire.ID) (told, string) {
	s.t.Helper()
	var answer told
	input := client.Input{Path: map[string]string{"declaration": string(declaration)}}
	refused := s.call(by, operation, input, &answer)
	return answer, reason(refused)
}

// reason returns the code of a problem without the number of the component, or an empty text.
func reason(refused *problem.Problem) string {
	if refused == nil {
		return ""
	}
	_, code, _ := strings.Cut(refused.Code, ".")
	return code
}
