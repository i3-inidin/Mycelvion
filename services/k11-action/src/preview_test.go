// Dry runs of actions: who can ask for one, and what comes of it.

package main

import (
	"encoding/json/jsontext"
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/api"
)

// tried is the answer to a dry run.
type tried struct {
	Result     string         `json:"result"`
	Complete   bool           `json:"complete"`
	Step       string         `json:"step"`
	Reason     string         `json:"reason"`
	Rules      []string       `json:"rules"`
	Unchecked  []string       `json:"unchecked"`
	Rulebook   string         `json:"rulebook"`
	Parameters jsontext.Value `json:"parameters"`
	Params     wire.Hash      `json:"params_hash"`
	Facts      struct {
		Recipients struct {
			Count int `json:"count"`
		} `json:"recipients"`
	} `json:"facts"`
}

// preview returns the request of a component that asks on its own account, for Anna and her agent.
func preview(parameters string) client.Input {
	return client.Input{Body: map[string]any{
		"action": "mail.send", "tool": "mail-gateway@1.4.0", "target": neighbourstest.Mailbox,
		"parameters": jsontext.Value(parameters), "on_behalf": map[string]any{
			"principal": neighbourstest.Anna, "agent": neighbourstest.Clerk, "area": neighbourstest.Area,
			"purpose": neighbourstest.Purpose, "autonomy": "supervised",
		},
	}}
}

// asPerson returns the same request without the people, because the token has them.
func asPerson(parameters string) client.Input { return with(preview(parameters), "on_behalf", nil) }

// try asks for a dry run, with the token of somebody or on the account of the component. The client checks the
// answer against the contract.
func (s *stage) try(component string, by *attempt, input client.Input) (tried, string) {
	s.t.Helper()
	if by != nil {
		return s.tryFor(neighbourstest.Purpose, component, by, input)
	}
	return s.tryFor("system.action-check", component, nil, input)
}

// tryFor does the same with a purpose of its own.
func (s *stage) tryFor(purpose, component string, by *attempt, input client.Input) (tried, string) {
	s.t.Helper()
	body, _ := input.Body.(map[string]any)
	if body["on_behalf"] == nil {
		delete(body, "on_behalf")
	}
	tokens, call := client.Tokens(nil), callctx.NewCall(purpose)
	if by != nil {
		tokens = by
		call.Run, call.Token = by.run, &by.claims
	}
	calls := s.Client(component, client.Provider{Workload: "k11", Address: s.address, Contract: api.Action}, tokens)
	ctx, cancel := callctx.With(s.t.Context(), call)
	defer cancel()
	var made tried
	if _, err := calls.Call(ctx, "evaluateDeclaration", input, &made); err != nil {
		refused, answered := client.Received(err)
		if !answered {
			s.t.Fatal(err)
		}
		return made, reason(refused)
	}
	return made, ""
}

func TestAWorkflowShowsAnActionBeforeItIsDeclared(t *testing.T) {
	s := start(t)
	made, refused := s.try("k07", nil, preview(lunch))
	if refused != "" || made.Result != "allow" || !made.Complete || made.Rulebook == "" ||
		made.Facts.Recipients.Count != 1 {
		t.Fatalf("%q, %+v", refused, made)
	}
	if len(s.budget.Held()) > 0 || len(s.tokens.Orders()) > 0 || len(s.Chain.Entries("h.declaration")) > 0 {
		t.Error("a dry run has left something behind")
	}
	// What the person has seen is what is declared later.
	by := s.first()
	s.allowed(by, by.mail(string(made.Parameters)))
	if declared := s.fields("h.declaration", "params_hash"); len(declared) != 1 || declared[0] != string(made.Params) {
		t.Errorf("declared is %v instead of %s", declared, made.Params)
	}
}

func TestAWorkflowSeesWhatWouldBeDenied(t *testing.T) {
	s := start(t)
	made, refused := s.try("k07", nil, preview(abroad))
	if refused != "" || made.Result != "deny" || made.Step != "rulebook" || len(made.Rules) != 1 {
		t.Errorf("by a rule: %q, %+v", refused, made)
	}
	nowhere := with(preview(lunch), "target", "smtp:mailbox/nobody")
	made, refused = s.try("k07", nil, nowhere)
	if refused != "" || made.Result != "deny" || made.Step != "validation" || made.Reason != "unknown_target" ||
		made.Complete || made.Params != "" {
		t.Errorf("by the validation: %q, %+v", refused, made)
	}
}

func TestWhoCanTryAnAction(t *testing.T) {
	s := start(t)
	person := s.permit(callctx.Token{Subject: neighbourstest.Anna, Area: neighbourstest.Area}, wire.NewID())
	nobody := map[string]any{"principal": neighbourstest.Anna, "area": neighbourstest.Area,
		"purpose": neighbourstest.Purpose, "autonomy": "supervised"}
	alone := map[string]any{"principal": neighbourstest.Anna, "area": neighbourstest.Area,
		"purpose": neighbourstest.Purpose}
	for name, each := range map[string]struct {
		component string
		by        *attempt
		request   client.Input
		refused   string
	}{
		"a test that does not say how":      {"k06-proxy", person, asPerson(lunch), "invalid.request"},
		"a test beside a known agent":       {"k06-proxy", s.first(), underTest("supervised"), "invalid.request"},
		"a person who says it is a test":    {"k01", person, underTest("supervised"), "invalid.request"},
		"a test of an agent":                {"k06-proxy", s.first(), asPerson(lunch), ""},
		"a person without the right":        {"k01", person, asPerson(lunch), "forbidden.denied"},
		"a token and somebody else":         {"k06-proxy", s.first(), preview(lunch), "invalid.request"},
		"nobody":                            {"k07", nil, asPerson(lunch), "invalid.request"},
		"an autonomy without an agent":      {"k07", nil, with(preview(lunch), "on_behalf", nobody), "invalid.request"},
		"parameters that do not fit":        {"k07", nil, preview(`{"to":["ben@example.org"]}`), "invalid.parameters"},
		"a component that needs a token":    {"k01", nil, preview(lunch), "forbidden.denied"},
		"the proxy of an agent without one": {"k06-proxy", nil, preview(lunch), "forbidden.denied"},
		"a workflow without an agent":       {"k07", nil, with(preview(lunch), "on_behalf", alone), "invalid.request"},
		"a person alone, for K08":           {"k08", nil, with(preview(lunch), "on_behalf", alone), ""},
		"another version of a rule":         {"k08", nil, withRule(preview(lunch)), "unavailable.not_built"},
		"a component without business":      {"k20", nil, preview(lunch), "forbidden.edge"},
	} {
		if _, refused := s.try(each.component, each.by, each.request); refused != each.refused {
			t.Errorf("%s: %q instead of %q", name, refused, each.refused)
		}
	}
	s.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.Subject == neighbourstest.Anna && asked.Action == "rule.read"
	})
	if made, refused := s.try("k01", person, asPerson(lunch)); refused != "" || made.Result != "allow" {
		t.Errorf("a person who may read the rules: %q, %+v", refused, made)
	}
	if made, refused := s.tryFor(neighbourstest.Purpose, "k07", nil, preview(lunch)); refused != "forbidden.denied" {
		t.Errorf("for another purpose: %q, %+v", refused, made)
	}
}

// underTest returns the request of K06 for an agent that has no pseudonym yet.
func underTest(autonomy string) client.Input {
	return with(asPerson(lunch), "under_test", map[string]any{
		"purpose": neighbourstest.Purpose, "autonomy": autonomy,
	})
}

// A test must not pass with an action that a session of the same agent could not have.
func TestAnAgentInATestIsJudgedLikeInASession(t *testing.T) {
	s := start(t)
	principal := s.permit(callctx.Token{Subject: neighbourstest.Anna, Area: neighbourstest.Area}, wire.NewID())
	made, refused := s.tryFor("system.agent-test", "k06-proxy", principal, underTest("supervised"))
	if refused != "" || made.Result != "allow" {
		t.Errorf("%q, %+v", refused, made)
	}
	made, refused = s.try("k06-proxy", principal, underTest("unattended"))
	if refused != "" || made.Result != "deny" || made.Reason != "autonomy_too_high" {
		t.Errorf("more autonomy than the tool is admitted for: %q, %+v", refused, made)
	}
	// Nobody knows the first one, and the second one is only for people.
	for _, purpose := range []string{"leisure", "operations"} {
		wrong := with(underTest("supervised"), "under_test", map[string]any{
			"purpose": purpose, "autonomy": "supervised",
		})
		made, refused = s.try("k06-proxy", principal, wrong)
		if refused != "" || made.Result != "deny" || made.Reason != "unknown_purpose" {
			t.Errorf("for %s: %q, %+v", purpose, refused, made)
		}
	}
}

// K07 does not know how far an agent goes alone before the step has its task grant.
func TestAPreviewSaysWhatItCouldNotCheck(t *testing.T) {
	s := start(t)
	whom := map[string]any{"principal": neighbourstest.Anna, "agent": neighbourstest.Clerk,
		"area": neighbourstest.Area, "purpose": neighbourstest.Purpose}
	made, refused := s.try("k07", nil, with(preview(lunch), "on_behalf", whom))
	if refused != "" || made.Result != "allow" || !slices.Equal(made.Unchecked, []string{"autonomy"}) {
		t.Errorf("%q, %+v", refused, made)
	}
	if made, refused = s.try("k07", nil, preview(lunch)); refused != "" || made.Unchecked != nil {
		t.Errorf("%q, %+v", refused, made)
	}
}

// explained is why an action was denied, as K11 tells it to those who may know.
type explained struct {
	ID     wire.ID  `json:"id"`
	Result string   `json:"result"`
	Step   string   `json:"step"`
	Reason string   `json:"reason"`
	Rules  []string `json:"rules"`
}

func TestOnlyAWorkflowLearnsWhyItsActionIsDenied(t *testing.T) {
	s := start(t)
	for name, each := range map[string]struct {
		parameters, tool string
		wanted           explained
	}{
		"by the validation": {lunch, "mail-gateway@9.0.0", explained{Step: "validation", Reason: "tool_not_admitted"}},
		"by a rule": {abroad, "mail-gateway@1.4.0", explained{
			Step: "rulebook", Rules: []string{"default.text.recipient-outside@1"},
		}},
	} {
		for component, wanted := range map[string]explained{"k06-proxy": {}, "k07": each.wanted} {
			by, made, found := s.first(), explained{}, explained{}
			refused := s.callFrom(component, by, "declare", with(by.mail(each.parameters), "tool", each.tool), &made)
			if refused != nil {
				t.Fatalf("%s, %s: %v", name, component, refused)
			}
			path := client.Input{Path: map[string]string{"declaration": string(made.ID)}}
			if refused := s.callFrom(component, by, "getDeclaration", path, &found); refused != nil {
				t.Fatalf("%s, %s: %v", name, component, refused)
			}
			wanted.ID, wanted.Result = made.ID, "deny"
			if !reflect.DeepEqual(made, wanted) || !reflect.DeepEqual(found, wanted) {
				t.Errorf("%s: %s learns %+v and %+v", name, component, made, found)
			}
		}
	}
}

// withRule returns the request with a version of a rule to try.
func withRule(request client.Input) client.Input {
	return with(request, "rule_document", map[string]any{"id": "default.run.tried-again", "version": 1})
}

// Without an answer there is no preview, and nobody can take the lack of it for a yes.
func TestADryRunIsHaltedLikeADeclaration(t *testing.T) {
	s := start(t)
	s.registry.Fail("checkAdmission", "halted.provider")
	if made, refused := s.try("k07", nil, preview(lunch)); refused != "halted.provider" || made.Result != "" {
		t.Errorf("while K04 is halted: %q, %+v", refused, made)
	}
	s = start(t)
	for _, each := range []halt.Halt{
		{Scope: halt.ActionType, Target: "mail.send"}, {Scope: halt.Tool, Target: "mail-gateway"},
		{Scope: halt.Area, Target: string(neighbourstest.Area)},
		{Scope: halt.Agent, Target: string(neighbourstest.Clerk)},
	} {
		answers := func(wanted string) func() bool {
			return func() bool {
				made, refused := s.try("k07", nil, preview(lunch))
				return refused == wanted && (made.Result == "") == (wanted != "")
			}
		}
		s.Halts.Set(each)
		s.wait("a halt of "+each.Target, answers("halted.halt"))
		s.Halts.Set()
		s.wait("the end of the halt of "+each.Target, answers(""))
	}
}
