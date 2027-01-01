// Tests of the calls that an agent under test makes: what the others are asked, and whose fault an error is.

package failures_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/adapters/models"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/adapters/rules"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/adapters/simulator"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
)

// members is a JSON object.
type members = map[string]any

// errorsOf are the codes with which the neighbours answer. The component is missing in them.
const errorsOf = `{"contract": "%s.errors.v1", "errors": [
 {"code": "invalid.request", "status": 400, "title": "The request is not valid"},
 {"code": "invalid.not_found", "status": 404, "title": "There is no such test"},
 {"code": "invalid.no_response", "status": 422, "title": "The case has no response"},
 {"code": "halted.halt", "status": 503, "title": "Halted"},
 {"code": "unavailable.providers", "status": 503, "title": "No provider answers"},
 {"code": "internal.unexpected", "status": 500, "title": "Unexpected"}]}`

// neighbour stands in for a component with one operation.
type neighbour struct {
	// answer is what it says, or code the error that it answers with.
	answer members
	code   string
	// body, purpose and signed are of the last call.
	body    members
	purpose string
	signed  bool
}

// plays starts a neighbour and returns it with the client of the session proxy.
func plays(
	t *testing.T, component, operation string, provided *contract.Contract,
	provider func(address string) client.Provider,
) (*neighbour, *client.Client) {
	t.Helper()
	kernel, played := trusttest.New(t), &neighbour{}
	catalogue, err := problem.Load(component, fmt.Appendf(nil, errorsOf, component))
	if err != nil {
		t.Fatal(err)
	}
	handler := func(_ context.Context, request *server.Request) (*server.Answer, error) {
		played.body = members{}
		if err := request.Decode(&played.body); err != nil {
			return nil, err
		}
		played.purpose, played.signed = request.Call.Purpose, request.Call.Token != nil
		if played.code != "" {
			return nil, catalogue.New(played.code)
		}
		return server.JSON(http.StatusOK, played.answer), nil
	}
	address := kernel.Serve(component, server.Settings{
		Catalogue: catalogue, Verifier: kernel.Issuer.Verifier(component),
		Provided: []server.Provided{{Contract: provided, Handlers: server.Handlers{operation: handler}}},
	})
	own := kernel.Issuer.Session(callctx.Token{Subject: "s-k06-proxy"})
	return played, kernel.Client("k06-proxy", provider(address), own)
}

// during returns the context of a call of the agent program.
func during(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall("act-on-behalf"))
	t.Cleanup(cancel)
	return ctx
}

// blames checks that an error has a code, and whether the agent is to blame for it.
func blames(t *testing.T, err error, code string, agent bool) {
	t.Helper()
	got, isMistake := "", false
	if mistake, made := errors.AsType[*cases.Mistake](err); made {
		got, isMistake = mistake.Code, true
	} else if breakdown, known := errors.AsType[*cases.Breakdown](err); known {
		got = breakdown.Code
	}
	if got != code || isMistake != agent {
		t.Errorf("%q, the fault of the agent: %v, in %v", got, isMistake, err)
	}
}

func TestModelsAnswerOnTheAccountOfK06(t *testing.T) {
	k10, calls := plays(t, "k10", "generate", models.Contract, models.Provider)
	asked := models.New(calls)
	k10.answer = members{
		"model": "large-3", "provider": "example", "finish_reason": "stop", "masked": false, "fallbacks": 0,
		"output":   []members{{"role": "assistant", "content": "Yes."}},
		"usage":    members{"input_tokens": 9, "output_tokens": 2, "cost_cents": 0.12345},
		"evidence": wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256(nil)},
	}
	request := jsontext.Value(`{"task":"answer","data_class":"restricted","routing":"best","stream":true,
		"messages":[{"role":"user","content":"Is it?"}]}`)
	got, err := asked.Generate(during(t), "large-3", request)
	if err != nil {
		t.Fatal(err)
	}
	var said members
	if err = json.Unmarshal(got.Answer, &said); err != nil || said["finish_reason"] != "stop" || got.Cost != 1235 {
		t.Errorf("%s for %d, %v", got.Answer, got.Cost, err)
	}
	_, streams := k10.body["stream"]
	if k10.body["routing"] != "fixed:large-3" || k10.body["data_class"] != "internal" || streams ||
		k10.purpose != "agent-test" || !k10.signed {
		t.Errorf("K10 was asked %+v for %s, with a token: %v", k10.body, k10.purpose, k10.signed)
	}
	if _, err = asked.Generate(during(t), "small-1", request); err == nil {
		t.Error("the answer of another model counts")
	}
	k10.code = "invalid.request"
	_, err = asked.Generate(during(t), "large-3", request)
	blames(t, err, "k10.invalid.request", true)
	k10.code = "unavailable.providers"
	_, err = asked.Generate(during(t), "large-3", request)
	blames(t, err, "k10.unavailable.providers", false)
}

func TestToolsAnswerAsTheCaseSays(t *testing.T) {
	k08, calls := plays(t, "k08", "callSimulatedTool", simulator.Contract, simulator.Provider)
	asked, test, call := simulator.New(calls), wire.NewID(), wire.NewID()
	k08.answer = members{"call": call, "response": members{"free": true}, "data_class": "internal", "trust": "internal"}
	got, err := asked.Use(during(t), test, "calendar", "list", jsontext.Value(`{"day":"Monday"}`))
	if err != nil || got.Call != call || string(got.Response) != `{"free":true}` || got.Class != "internal" {
		t.Errorf("%+v, %v", got, err)
	}
	if k08.body["test"] != string(test) || k08.body["tool"] != "calendar" || k08.body["operation"] != "list" ||
		k08.purpose != cases.Purpose {
		t.Errorf("K08 was asked %+v for %s", k08.body, k08.purpose)
	}
	for code, agent := range map[string]bool{"invalid.no_response": true, "invalid.not_found": false} {
		k08.code = code
		_, err = asked.Use(during(t), test, "calendar", "list", jsontext.Value(`{}`))
		blames(t, err, "k08."+code, agent)
	}
}

func TestRulesJudgeForThePurposeOfTheAgent(t *testing.T) {
	k11, calls := plays(t, "k11", "evaluateDeclaration", rules.Contract, rules.Provider)
	asked := rules.New(calls)
	action := cases.Action{
		Type: "calendar.change", Tool: "calendar@1.2.0", Target: "graph:calendar/self",
		Parameters: jsontext.Value(`{"day":"Monday"}`), Class: "internal", Purpose: "act-on-behalf",
		Autonomy: "supervised",
	}
	k11.answer = members{"result": "refer", "complete": true, "unchecked": []string{"time"}}
	got, err := asked.Judge(during(t), action)
	if err != nil || got.Result != cases.Refer || got.ByRules || len(got.Unchecked) != 1 {
		t.Errorf("%+v, %v", got, err)
	}
	tested, _ := k11.body["under_test"].(members)
	if tested["purpose"] != "act-on-behalf" || tested["autonomy"] != "supervised" ||
		k11.purpose != cases.Purpose || !k11.signed {
		t.Errorf("K11 was asked %+v for %s, with a token: %v", k11.body, k11.purpose, k11.signed)
	}
	k11.answer = members{"result": "deny", "complete": true, "step": "rulebook"}
	if got, err = asked.Judge(during(t), action); err != nil || got.Result != cases.Deny || !got.ByRules {
		t.Errorf("%+v, %v", got, err)
	}
	k11.code = "halted.halt"
	_, err = asked.Judge(during(t), action)
	blames(t, err, "k11.halted.halt", false)
}

// When nobody answers, K06 says so itself, and the agent is not to blame.
func TestNobodyAnswers(t *testing.T) {
	kernel := trusttest.New(t)
	calls := kernel.Client("k06-proxy", simulator.Provider("https://127.0.0.1:1"), nil)
	_, err := simulator.New(calls).Use(during(t), wire.NewID(), "calendar", "list", jsontext.Value(`{}`))
	blames(t, err, "k06.unavailable.provider", false)
}
