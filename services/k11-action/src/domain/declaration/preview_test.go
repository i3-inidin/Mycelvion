package declaration_test

import (
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/actiontype"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// trial returns the mail to Ben as somebody tries it before it is declared.
func trial() declaration.Trial {
	wish := mail()
	return declaration.Trial{
		Action: wish.Action, Tool: wish.Tool, Target: wish.Target, Parameters: wish.Parameters,
		DataClass: wish.DataClass, Run: wish.Call.Run, Principal: anna, Area: "finance", Purpose: wish.Call.Purpose,
		Acting: declaration.Actor{Agent: clerk, Autonomy: installation.Supervised},
	}
}

func TestAPreviewShowsWhatWillBeDeclared(t *testing.T) {
	w := newWorld(t)
	made, err := w.desk.Preview(t.Context(), trial())
	if err != nil {
		t.Fatal(err)
	}
	if made.Result != rulebook.Allow || !made.Complete || made.Step != "" || made.Rulebook != w.book.Version ||
		made.Facts.Recipients.Count != 1 {
		t.Errorf("%+v", made)
	}
	// Nobody whose answer would hold or prove something is asked, and nothing is stored.
	if wanted := []string{"catalogue", "admission", "rules", "earlier", "adapter"}; !slices.Equal(w.asked, wanted) {
		t.Errorf("asked %q instead of %q", w.asked, wanted)
	}
	var seen map[string]any
	if err := json.Unmarshal(made.Parameters, &seen); err != nil || seen["from"] != mailbox {
		t.Errorf("the person sees %s: %v", made.Parameters, err)
	}
	wish := mail()
	wish.Parameters = made.Parameters
	declared, err := w.declare(wish)
	if err != nil || declared.State != declaration.Allowed || declared.Params != made.Params {
		t.Errorf("declared is %s with %s instead of %s: %v", declared.State, declared.Params, made.Params, err)
	}
}

func TestAPreviewSaysWhoWouldEndTheAction(t *testing.T) {
	outside := []byte(strings.ReplaceAll(toBen, "example.org", "example.com"))
	for name, each := range map[string]struct {
		change   func(w *world, tried *declaration.Trial)
		result   rulebook.Result
		step     declaration.Step
		reason   declaration.Reason
		complete bool
	}{
		"an unknown action": {func(_ *world, tried *declaration.Trial) { tried.Action = "mail.forward" },
			rulebook.Deny, declaration.StepValidation, declaration.UnknownAction, false},
		"an unknown target": {func(_ *world, tried *declaration.Trial) { tried.Target = "smtp:mailbox/other" },
			rulebook.Deny, declaration.StepValidation, declaration.UnknownTarget, false},
		"an unknown purpose": {func(_ *world, tried *declaration.Trial) { tried.Purpose = "office.fun" },
			rulebook.Deny, declaration.StepValidation, declaration.UnknownPurpose, false},
		"a tool that is not admitted": {func(w *world, _ *declaration.Trial) { w.admission.Admitted = false },
			rulebook.Deny, declaration.StepValidation, declaration.ToolNotAdmitted, false},
		"an agent that goes too far alone": {func(_ *world, tried *declaration.Trial) {
			tried.Acting.Autonomy = installation.Unattended
		}, rulebook.Deny, declaration.StepValidation, declaration.AutonomyTooHigh, false},
		"an agent in a test that goes too far alone": {func(_ *world, tried *declaration.Trial) {
			tried.Acting = declaration.Actor{Tested: true, Autonomy: installation.Unattended}
		}, rulebook.Deny, declaration.StepValidation, declaration.AutonomyTooHigh, false},
		"an agent in a test": {func(_ *world, tried *declaration.Trial) {
			tried.Acting = declaration.Actor{Tested: true, Autonomy: installation.Supervised}
		}, rulebook.Allow, "", "", true},
		"a ticket whose requester the tool does not learn": {func(w *world, tried *declaration.Trial) {
			tried.Action, tried.Parameters = "ticket.create", []byte(ticket)
			w.admission.ActionTypes = []string{"ticket.create"}
			w.admission.Manifest.ActionTypes = w.admission.ActionTypes
		}, rulebook.Deny, declaration.StepValidation, declaration.RequesterUnknown, false},
		"an own target whose owner the tool does not learn": {func(w *world, _ *declaration.Trial) {
			w.desk.Installation = connect(w.t, false)
		}, rulebook.Deny, declaration.StepValidation, declaration.OwnerUnknown, false},
		"an agent whose autonomy nobody knows yet": {func(_ *world, tried *declaration.Trial) {
			tried.Acting = declaration.Actor{Agent: clerk, Open: true}
		}, rulebook.Allow, "", "", true},
		"a person without an agent": {func(_ *world, tried *declaration.Trial) { tried.Acting = declaration.Actor{} },
			rulebook.Allow, "", "", true},
		"a rule": {func(_ *world, tried *declaration.Trial) { tried.Parameters = outside },
			rulebook.Deny, declaration.StepRules, "", true},
		"nobody, without parameters": {func(_ *world, tried *declaration.Trial) { tried.Parameters = nil },
			rulebook.Allow, "", "", false},
		"an unknown target, without parameters": {func(_ *world, tried *declaration.Trial) {
			tried.Parameters, tried.Target = nil, "smtp:mailbox/other"
		}, rulebook.Deny, declaration.StepValidation, declaration.UnknownTarget, false},
	} {
		t.Run(name, func(t *testing.T) {
			w, tried := newWorld(t), trial()
			each.change(w, &tried)
			made, err := w.desk.Preview(t.Context(), tried)
			if err != nil || made.Result != each.result || made.Step != each.step ||
				made.Reason != each.reason || made.Complete != each.complete {
				t.Fatalf("%+v, %v", made, err)
			}
			if (made.Params != "") != each.complete || (made.Parameters != nil) != each.complete {
				t.Errorf("parameters %s with %s", made.Parameters, made.Params)
			}
		})
	}
}

// What a run was refused before counts in a dry run too, because it will count when the action is declared.
func TestAPreviewKnowsTheRun(t *testing.T) {
	w := newWorld(t)
	w.past = []rulebook.Past{{
		Action: "mail.send", Target: mailbox, Params: wire.SHA256(nil), Ended: rulebook.Rejected,
	}}
	made, err := w.desk.Preview(t.Context(), trial())
	if err != nil || made.Result != rulebook.Deny || !slices.Equal(made.Rules, []string{"default.run.tried-again@1"}) {
		t.Errorf("%+v, %v", made, err)
	}
}

// condition returns a rule of an area that denies when the expression is true.
func condition(t *testing.T, expression string, classes ...string) *rulebook.Rule {
	t.Helper()
	made, err := rulebook.Compile(rulebook.Content{
		ID: "sales.only", Area: "finance", Tier: rulebook.TierDefault, Type: rulebook.Condition,
		ActionTypes: []string{"*"}, DataClasses: classes, Rego: "package rule\n\ndeny if " + expression + "\n",
	}, 1)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// The class of the target stands in for the one that nobody knows yet, but no rule may rest on that.
func TestAPreviewWithoutTheClassOfTheData(t *testing.T) {
	w := newWorld(t, condition(t, "true", "confidential"))
	tried, wish := trial(), mail()
	tried.DataClass, wish.DataClass = "", "confidential"
	made, err := w.desk.Preview(t.Context(), tried)
	if err != nil || made.Result != rulebook.Allow ||
		!slices.Equal(made.Unchecked, []rulebook.Member{rulebook.MemberDataClass}) {
		t.Errorf("without the class: %+v, %v", made, err)
	}
	tried.DataClass = wish.DataClass
	made, err = w.desk.Preview(t.Context(), tried)
	if err != nil || made.Result != rulebook.Deny || made.Unchecked != nil {
		t.Errorf("with the class: %+v, %v", made, err)
	}
	if declared, err := w.declare(wish); err != nil || declared.State != declaration.Denied {
		t.Errorf("declared is %+v, %v", declared, err)
	}
}

// An agent in a test has no pseudonym. A rule that looks for one must not take it for a person who acts alone.
func TestAPreviewOfATestDoesNotKnowTheAgent(t *testing.T) {
	w := newWorld(t, condition(t, "input.agent"))
	tried := trial()
	tried.Acting = declaration.Actor{Tested: true, Autonomy: installation.Supervised}
	made, err := w.desk.Preview(t.Context(), tried)
	if err != nil || made.Result != rulebook.Allow ||
		!slices.Equal(made.Unchecked, []rulebook.Member{rulebook.MemberAgent}) {
		t.Errorf("in a test: %+v, %v", made, err)
	}
	if made, err = w.desk.Preview(t.Context(), trial()); err != nil || made.Result != rulebook.Deny {
		t.Errorf("with the agent: %+v, %v", made, err)
	}
}

// Too little time can be a matter of the load, so it is no answer to somebody who only wants to know. What is
// declared is denied, because nobody can say that the rule would have allowed it.
func TestARuleWithoutEnoughTimeGivesNoPreview(t *testing.T) {
	words := `split(input.parameters.body, " ")`
	w := newWorld(t, condition(t, `{
	some a in `+words+`
	some b in `+words+`
	some c in `+words+`
	some d in `+words+`
	concat("", [a, b, c, d]) == "x"
}`))
	tried, wish := trial(), mail()
	tried.Parameters = []byte(strings.Replace(toBen, "At noon?", strings.Repeat("a ", 1000)+"a", 1))
	wish.Parameters = tried.Parameters
	made, err := w.desk.Preview(t.Context(), tried)
	if !errors.Is(err, rulebook.ErrTooLong) || !strings.HasPrefix(err.Error(), "sales.only@1") || made.Result != "" {
		t.Errorf("%+v, %v", made, err)
	}
	if declared, err := w.declare(wish); err != nil || declared.State != declaration.Denied {
		t.Errorf("declared is %+v, %v", declared, err)
	}
}

// The rules of an area may look at what K03 decides, which a dry run does not know. It denies only what the
// declaration would deny with every answer of K03, and says what it could not see.
func TestAPreviewDeniesOnlyForSure(t *testing.T) {
	open := []rulebook.Member{rulebook.MemberAccess}
	for name, each := range map[string]struct {
		condition string
		previewed rulebook.Result
		unchecked []rulebook.Member
		declared  declaration.State
	}{
		"no only because it is missing": {"not input.access.rules", rulebook.Allow, open, declaration.Allowed},
		"no as soon as it is there":     {"input.access.rules", rulebook.Allow, open, declaration.Denied},
		"no at this time": {
			`input.time != ""`, rulebook.Allow, []rulebook.Member{rulebook.MemberTime}, declaration.Denied,
		},
		"no in any case": {"true", rulebook.Deny, nil, declaration.Denied},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, condition(t, each.condition))
			made, err := w.desk.Preview(t.Context(), trial())
			if err != nil || made.Result != each.previewed || !slices.Equal(made.Unchecked, each.unchecked) {
				t.Errorf("previewed as %+v, %v", made, err)
			}
			if declared, err := w.declare(mail()); err != nil || declared.State != each.declared {
				t.Errorf("declared is %+v, %v", declared, err)
			}
		})
	}
}

func TestAPreviewIsNoGuess(t *testing.T) {
	w := newWorld(t)
	for _, failing := range []string{"catalogue", "admission", "rules", "earlier", "adapter"} {
		reason := errors.New(failing + " does not answer")
		w.failures = map[string]error{failing: reason}
		if made, err := w.desk.Preview(t.Context(), trial()); !errors.Is(err, reason) || made.Result != "" {
			t.Errorf("%s: %+v, %v", failing, made, err)
		}
	}
	w.failures = nil
	wrong := trial()
	wrong.Parameters = []byte(`{"to": ["ben@example.org"], "subject": "Lunch"}`)
	if _, err := w.desk.Preview(t.Context(), wrong); !isFault(err) {
		t.Errorf("a mail without a body: %v", err)
	}
}

// What no declaration can pass yet is no action that somebody may plan with, also before its parameters are known.
func TestAPreviewRefusesWhatCannotBeDeclared(t *testing.T) {
	w := newWorld(t)
	attached := strings.Replace(toBen, `"body"`,
		`"attachments": [{"name": "a.pdf", "passage_or_object": "k09:1"}], "body"`, 1)
	starts := `{"definition": "leave@1", "inputs": {"days": 3}}`
	for name, change := range map[string]func(tried *declaration.Trial){
		"an attachment": func(tried *declaration.Trial) { tried.Parameters = []byte(attached) },
		"a workflow": func(tried *declaration.Trial) {
			tried.Action, tried.Parameters = "workflow.start", []byte(starts)
		},
		"a workflow, without parameters": func(tried *declaration.Trial) {
			tried.Action, tried.Parameters = "workflow.start", nil
		},
	} {
		tried := trial()
		change(&tried)
		made, err := w.desk.Preview(t.Context(), tried)
		if !errors.Is(err, declaration.ErrNotBuilt) || made.Result != "" {
			t.Errorf("%s: %+v, %v", name, made, err)
		}
	}
	if len(w.asked) != 0 {
		t.Errorf("asked %q", w.asked)
	}
}

// isFault reports whether the parameters do not fit the type of the action.
func isFault(err error) bool {
	_, found := errors.AsType[*actiontype.Fault](err)
	return found
}
