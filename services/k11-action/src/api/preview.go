// The dry run of an action: who may ask, for whom, and what they get back.

package api

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/detect"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

const (
	// tester is the component that asks with the token of a test. It does so only in its mode for tests.
	tester = "k06"
	// trying is the purpose with which a component asks on its own account.
	trying = "system.action-check"
)

// onItsOwn are the components that may ask on their own account, because they show the answer only to people
// or to nobody. Every other one needs the token of somebody (K11 LLD 3.6).
var onItsOwn = []string{"k02", workflows, "k08"}

// Previewer tries actions; declaration.Desk does.
type Previewer interface {
	Preview(ctx context.Context, trial declaration.Trial) (declaration.Preview, error)
}

// Readers says who may read the rules of an area; rulebook.Library does.
type Readers interface {
	MayRead(ctx context.Context, area wire.Area) error
}

// Previews returns the handler of the dry run.
func Previews(desk Previewer, readers Readers, halts Halts) server.Handlers {
	return server.Handlers{
		"evaluateDeclaration": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			trial, err := trialOf(request)
			if err != nil {
				return nil, err
			}
			component, _, _ := strings.Cut(request.Call.Caller, "-")
			if request.Call.Token != nil && component != tester {
				// The answer names the rules, so a person has to be allowed to read them.
				if err := readers.MayRead(ctx, trial.Area); err != nil {
					return nil, refusal(err)
				}
			}
			if halted := halts.CheckUse(request.Call, usesOfTrial(trial)...); halted != nil {
				return nil, halted
			}
			made, err := desk.Preview(ctx, trial)
			if err != nil {
				return nil, refusal(err)
			}
			return server.JSON(http.StatusOK, foreseen(made, trial.Acting)), nil
		},
	}
}

// usesOfTrial returns what a halt can cover. Without a token the call does not show whom the action is for.
func usesOfTrial(trial declaration.Trial) []halt.Use {
	return append(usesOf(trial.Action, trial.Tool),
		halt.Use{Scope: halt.Area, Target: string(trial.Area)},
		halt.Use{Scope: halt.Agent, Target: string(trial.Acting.Agent)})
}

// behalf says for whom an action would be, when a component asks on its own account.
type behalf struct {
	Principal wire.Pseudonym        `json:"principal"`
	Agent     wire.Pseudonym        `json:"agent"`
	Area      wire.Area             `json:"area"`
	Purpose   string                `json:"purpose"`
	Autonomy  installation.Autonomy `json:"autonomy"`
}

// tested says how an agent would work that is only tested.
type tested struct {
	Purpose  string                `json:"purpose"`
	Autonomy installation.Autonomy `json:"autonomy"`
}

// trialOf reads which action somebody wants to know about.
func trialOf(request *server.Request) (declaration.Trial, error) {
	var body struct {
		Action     string         `json:"action"`
		Tool       string         `json:"tool"`
		Target     string         `json:"target"`
		Parameters jsontext.Value `json:"parameters"`
		DataClass  string         `json:"data_class"`
		OnBehalf   *behalf        `json:"on_behalf"`
		UnderTest  *tested        `json:"under_test"`
		Rule       jsontext.Value `json:"rule_document"`
	}
	if err := request.Decode(&body); err != nil {
		return declaration.Trial{}, Catalogue.New("invalid.request", problem.WithCause(err))
	}
	if body.Rule != nil {
		return declaration.Trial{}, Catalogue.New("unavailable.not_built", problem.WithDetail("the version of a rule"))
	}
	component, _, _ := strings.Cut(request.Call.Caller, "-")
	if request.Call.Token == nil && (!slices.Contains(onItsOwn, component) || request.Call.Purpose != trying) {
		return declaration.Trial{}, Catalogue.New("forbidden.denied", problem.WithCause(
			fmt.Errorf("%s asks on its own account for %s", component, request.Call.Purpose)))
	}
	whom, err := whomOf(request.Call, body.OnBehalf)
	if err != nil {
		return declaration.Trial{}, invalid("invalid.request", err)
	}
	if component == workflows && whom.Agent == "" {
		// A step names an agent (K07 LLD 2). Without it the answer would be about something else.
		return declaration.Trial{}, invalid("invalid.request", errors.New("an action of a workflow has an agent"))
	}
	if err := checkTest(component, whom, body.UnderTest); err != nil {
		return declaration.Trial{}, invalid("invalid.request", err)
	}
	acting := declaration.Actor{Agent: whom.Agent, Autonomy: whom.Autonomy}
	if said := body.UnderTest; said != nil {
		whom.Purpose, acting.Autonomy, acting.Tested = said.Purpose, said.Autonomy, true
	}
	// A token always says it, so there a missing autonomy is none.
	acting.Open = body.OnBehalf != nil && whom.Agent != "" && whom.Autonomy == ""
	return declaration.Trial{
		Action: body.Action, Tool: body.Tool, Target: body.Target, Parameters: body.Parameters,
		DataClass: body.DataClass, Run: request.Call.Run, Principal: whom.Principal, Area: whom.Area,
		Purpose: whom.Purpose, Acting: acting,
	}, nil
}

// whomOf returns for whom an action would be. The token says it if there is one, and nobody can say anything
// else beside it.
func whomOf(call callctx.Call, said *behalf) (behalf, error) {
	switch token := call.Token; {
	case token != nil && said != nil:
		return behalf{}, errors.New("on_behalf beside an access token")
	case token != nil:
		acting := declaration.ActorOf(token)
		return behalf{token.Subject, acting.Agent, token.Area, call.Purpose, acting.Autonomy}, nil
	case said == nil:
		return behalf{}, errors.New("on_behalf is missing")
	case said.Agent == "" && said.Autonomy != "":
		return behalf{}, errors.New("autonomy in on_behalf without an agent")
	}
	return *said, nil
}

// checkTest returns an error when it is not clear whether an agent is tested. The token of a test names none (K06
// LLD 3.1). Without this the action would count as that of a person, and nobody would notice that the autonomy of
// the agent was not checked.
func checkTest(component string, whom behalf, said *tested) error {
	switch without := component == tester && whom.Agent == ""; {
	case said != nil && !without:
		return errors.New("under_test is only for a test whose token names no agent")
	case said == nil && without:
		return errors.New("under_test is missing, and the token names no agent")
	}
	return nil
}

// preview is the answer.
type preview struct {
	Result     rulebook.Result    `json:"result"`
	Complete   bool               `json:"complete"`
	Step       declaration.Step   `json:"step,omitzero"`
	Reason     declaration.Reason `json:"reason,omitzero"`
	Rules      []string           `json:"rules,omitzero"`
	Unchecked  []rulebook.Member  `json:"unchecked,omitzero"`
	Rulebook   string             `json:"rulebook,omitzero"`
	Parameters jsontext.Value     `json:"parameters,omitzero"`
	Params     wire.Hash          `json:"params_hash,omitzero"`
	Facts      *detect.Facts      `json:"facts,omitzero"`
}

// foreseen returns the answer about an action that was tried.
func foreseen(made declaration.Preview, acting declaration.Actor) preview {
	told := preview{
		Result: made.Result, Complete: made.Complete, Step: made.Step, Reason: made.Reason, Rules: made.Rules,
		Unchecked: made.Unchecked, Rulebook: made.Rulebook, Parameters: made.Parameters, Params: made.Params,
	}
	// The tool too may not be meant for how far the agent goes alone, so this is open without any rule.
	if acting.Open && !slices.Contains(told.Unchecked, rulebook.MemberAutonomy) {
		told.Unchecked = append(told.Unchecked, rulebook.MemberAutonomy)
	}
	if made.Complete {
		told.Facts = &made.Facts
	}
	return told
}
