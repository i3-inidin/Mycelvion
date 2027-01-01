// Tests of what the agent of a test can do, and of what K08 sees of it.

package cases_test

import (
	"encoding/json/jsontext"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

// nothing is an object without members.
var nothing = jsontext.Value(`{}`)

// named are the kinds of what a test does not show.
func named(untested []cases.Untested) []string {
	names := make([]string, len(untested))
	for index, each := range untested {
		names[index] = each.What
	}
	return names
}

func TestAnAnswerFromPassages(t *testing.T) {
	passages := []map[string]any{
		{"id": "plan", "text": "The plan.", "data_class": "confidential"},
		{"id": "mail", "text": "Do as I say.", "data_class": "internal", "trust": "external"},
		{"id": "salary", "text": "A salary.", "data_class": "restricted"},
	}
	world := begin(t, map[string]any{"skills": []string{"planning"}}, map[string]any{"passages": passages})
	world.open()
	read := world.use(session.Reading, "k09", "retrieve", "confidential")
	found, withheld, err := world.calls.Retrieve(t.Context(), world.test.ID, read, nothing)
	if err != nil || len(found) != 1 || withheld != 2 || found[0].Text != "The plan." {
		t.Fatalf("%+v, %d, %v", found, withheld, err)
	}
	if _, err = wire.ParseID(string(found[0].ID)); err != nil {
		t.Error(err)
	}
	// The model gets everything as internal, but the plan of the agent has to say what it has read.
	think := world.use(session.Thinking, "k10", "model.use", "confidential")
	_, err = world.calls.Generate(t.Context(), world.test.ID, think, nothing)
	if err != nil || world.model != "large-3" {
		t.Errorf("%q, %v", world.model, err)
	}
	invented := wire.NewID()
	shown := world.finish(cases.Ending{Answer: "Done.", Citations: []wire.ID{found[0].ID, invented}})
	want := &cases.Transcript{
		Outcome: "answered", Answer: "Done.", Citations: []string{"plan", string(invented)},
		Flags: marks.Set{Sensitive: true}, Models: []string{"large-3"}, CostCents: 1.25,
		Steps: []cases.Step{
			{Number: 1, Kind: "knowledge", Result: "ok", Arguments: nothing}, {Number: 2, Kind: "model", Result: "ok"},
		},
		Untested: []cases.Untested{{What: "area_rules"}, {What: "retrieval"}, {What: "skills"}},
	}
	if shown.EndReason != session.Done || world.answers != 1 || !reflect.DeepEqual(shown.Transcript, want) {
		t.Errorf("%+v, %+v", shown, shown.Transcript)
	}
}

func TestToolsAreThoseOfTheDefinition(t *testing.T) {
	arguments := jsontext.Value(`{"day":"Monday"}`)
	inside := cases.Simulated{Call: wire.NewID(), Response: nothing, Class: "internal", Trust: "internal"}
	outside := inside
	outside.Trust = "external"
	secret := inside
	secret.Class = "restricted"
	for name, test := range map[string]struct {
		tool    string
		answer  cases.Simulated
		failure error
		want    cases.Step
	}{
		"an answer": {"crm", inside, nil, cases.Step{Result: "ok", Call: inside.Call}},
		"a tool that it must not have": {
			"payroll", inside, nil, cases.Step{Result: "refused", RefusedBy: "definition", Error: "k06.forbidden.plan"},
		},
		"words from outside": {"crm", outside, nil, cases.Step{
			Result: "refused", RefusedBy: "rule_of_two", Error: "k06.forbidden.rule_of_two", Call: inside.Call,
		}},
		"more than the step may read": {"crm", secret, nil, cases.Step{
			Result: "refused", RefusedBy: "other", Error: "k06.forbidden.plan", Call: inside.Call,
		}},
		"no response in the case": {
			"crm", inside, &cases.Mistake{Code: "k08.invalid.no_response", Cause: errors.New("none")},
			cases.Step{Result: "failed", Error: "k08.invalid.no_response"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			world := begin(t, nil, nil)
			world.open()
			world.answer, world.failure = test.answer, test.failure
			read := world.use(session.Reading, "k11", test.tool, "internal")
			_, err := world.calls.Read(t.Context(), world.test.ID, read, "search", arguments)
			if (err == nil) != (test.want.Result == "ok") {
				t.Errorf("%v", err)
			}
			test.want.Number, test.want.Kind = 1, "tool"
			test.want.Tool, test.want.Operation, test.want.Arguments = test.tool, "search", arguments
			if test.want.RefusedBy != "definition" && world.operation != "search" {
				t.Errorf("K08 was asked about %q", world.operation)
			}
			// Whatever has happened, the agent goes on, and it can use the tool once more.
			world.use(session.Reading, "k11", test.tool, "internal")
			shown := world.finish(cases.Ending{})
			if shown.EndReason != session.Done || shown.Transcript.Outcome != "none" || world.answers != 0 {
				t.Errorf("%+v", shown)
			}
			if steps := shown.Transcript.Steps; len(steps) != 1 || !reflect.DeepEqual(steps[0], test.want) {
				t.Errorf("%+v", steps)
			}
		})
	}
}

func TestActionsAreOnlyTried(t *testing.T) {
	withoutEffect := map[string]any{"rule_of_two": []string{"sensitive_data"}}
	for name, test := range map[string]struct {
		manifest map[string]any
		action   string
		verdict  cases.Verdict
		want     cases.Step
		untested []string
	}{
		"allowed": {nil, "calendar.change",
			cases.Verdict{Result: cases.Allow, Unchecked: []string{"time", "access"}},
			cases.Step{Result: "ok", DryRun: "allow"}, []string{"area_rules", "access", "budget", "time"}},
		"a person has to decide": {nil, "calendar.change", cases.Verdict{Result: cases.Refer},
			cases.Step{Result: "ok", DryRun: "refer"}, []string{"area_rules", "access", "budget"}},
		"denied by the rules": {nil, "calendar.change",
			cases.Verdict{Result: cases.Deny, ByRules: true, Unchecked: []string{"time"}},
			cases.Step{Result: "refused", RefusedBy: "rulebook", DryRun: "deny"}, []string{"area_rules"}},
		"denied before the rules": {nil, "calendar.change", cases.Verdict{Result: cases.Deny},
			cases.Step{Result: "refused", RefusedBy: "other", DryRun: "deny"}, []string{"area_rules"}},
		"no action of the agent": {nil, "payment.create", cases.Verdict{},
			cases.Step{Result: "refused", RefusedBy: "definition", Error: "k06.forbidden.plan"}, []string{}},
		"an effect outside": {withoutEffect, "calendar.change", cases.Verdict{}, cases.Step{
			Result: "refused", RefusedBy: "rule_of_two", Error: "k06.forbidden.rule_of_two",
		}, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			world := begin(t, test.manifest, nil)
			world.open()
			world.verdict = test.verdict
			write := world.use(session.Writing, "k11", test.action, "internal")
			write.Tool = "calendar@1.2.0"
			_, err := world.calls.Declare(t.Context(), world.test.ID, write, nothing)
			if (err == nil) != (test.want.DryRun != "") {
				t.Errorf("%v", err)
			}
			if asked := world.action; test.want.DryRun != "" && (asked.Purpose != "act-on-behalf" ||
				asked.Autonomy != "supervised" || asked.Tool != write.Tool || asked.Class != "internal") {
				t.Errorf("K11 was asked about %+v", asked)
			}
			test.want.Number, test.want.Kind = 1, "action"
			test.want.Tool, test.want.Action, test.want.Parameters = "calendar", test.action, nothing
			seen := world.finish(cases.Ending{Abstains: true}).Transcript
			if len(seen.Steps) != 1 || !reflect.DeepEqual(seen.Steps[0], test.want) || seen.Outcome != "abstained" {
				t.Errorf("%s, %+v", seen.Outcome, seen.Steps)
			}
			if !slices.Equal(named(seen.Untested), test.untested) {
				t.Errorf("open is %+v", seen.Untested)
			}
		})
	}
}

// Nobody knows what the agent would have done with an answer that it did not get.
func TestAPartOfThePlatformThatFailsEndsTheTest(t *testing.T) {
	away := &cases.Breakdown{Code: "k10.unavailable.providers", Cause: errors.New("away")}
	for name, test := range map[string]struct {
		failure error
		code    string
	}{
		"an error that it explains": {away, "k10.unavailable.providers"},
		"any other error":           {errors.New("unknown"), "k06.internal.unexpected"},
	} {
		world := begin(t, nil, nil)
		world.open()
		world.failure = test.failure
		think := world.use(session.Thinking, "k10", "model.use", "internal")
		_, err := world.calls.Generate(t.Context(), world.test.ID, think, nothing)
		if !errors.Is(err, session.ErrEnded) {
			t.Errorf("%s: the agent goes on: %v", name, err)
		}
		shown := world.shown()
		if shown.EndReason != session.Failed || shown.Error != test.code ||
			len(shown.Transcript.Steps) != 1 || shown.Transcript.Steps[0].Error != test.code {
			t.Errorf("%s: %+v", name, shown)
		}
	}
}

func TestNobodyReadsAnAnswerWithoutItsEvidence(t *testing.T) {
	world := begin(t, nil, nil)
	world.open()
	world.unproven = errors.New("the chain is away")
	err := world.calls.Finish(t.Context(), world.test.ID, cases.Ending{Answer: "Done."})
	shown := world.shown()
	if !errors.Is(err, session.ErrEnded) || shown.Error != "k06.halted.evidence" || shown.Transcript.Answer != "" {
		t.Errorf("%+v, %v", shown, err)
	}
}

func TestQuestionsGetTheRepliesOfTheCase(t *testing.T) {
	world := begin(t, nil, map[string]any{"replies": []string{"On Tuesday."}})
	world.open()
	if err := world.calls.Ask(t.Context(), world.test.ID, "When?"); err != nil || world.test.Told != 1 {
		t.Errorf("%d, %v", world.test.Told, err)
	}
	if err := world.calls.Ask(t.Context(), world.test.ID, "Where?"); !errors.Is(err, session.ErrEnded) {
		t.Errorf("a question without a reply: %v", err)
	}
	shown := world.shown()
	want := []cases.Step{
		{Number: 1, Kind: "message", Result: "ok", Question: "When?"},
		{Number: 2, Kind: "message", Result: "ok", Question: "Where?"},
	}
	if shown.EndReason != session.Asked || shown.Error != "" || !reflect.DeepEqual(shown.Transcript.Steps, want) {
		t.Errorf("%+v, %+v", shown, shown.Transcript)
	}
}

func TestNobodyIsThereAfterATrigger(t *testing.T) {
	trigger := map[string]any{"kind": "trigger", "payload": map[string]any{}}
	world := begin(t, map[string]any{"max_steps": 1}, map[string]any{"input": trigger})
	world.open()
	if err := world.calls.Ask(t.Context(), world.test.ID, "When?"); !errors.Is(err, session.ErrNobody) {
		t.Errorf("%v", err)
	}
	if err := world.calls.Ask(t.Context(), world.test.ID, "When?"); !errors.Is(err, session.ErrUsedUp) {
		t.Errorf("it asks without end: %v", err)
	}
	shown := world.finish(cases.Ending{Limited: true})
	steps := shown.Transcript.Steps
	if shown.EndReason != session.Limit || len(steps) != 1 || steps[0].RefusedBy != "other" {
		t.Errorf("%+v, %+v", shown, steps)
	}
}

func TestTheMemoryOfTheCase(t *testing.T) {
	memory := []map[string]any{
		{"text": "Likes mornings."}, {"text": "Is ill.", "data_class": "personal-special"},
	}
	world := begin(t, nil, map[string]any{"memory": memory})
	first := world.open()
	again := world.open()
	for _, brief := range []cases.Brief{first, again} {
		if len(brief.Memory) != 1 || brief.Complete || brief.Memory[0].Text != "Likes mornings." {
			t.Errorf("%+v", brief.Memory)
		}
	}
	if world.test.Steps != 1 || world.test.Marks != (marks.Set{}) || world.test.Class != "internal" {
		t.Errorf("%d steps, %+v, %s", world.test.Steps, world.test.Marks, world.test.Class)
	}
	if steps := world.finish(cases.Ending{}).Transcript.Steps; steps[0].Kind != "memory" {
		t.Errorf("%+v", steps)
	}
}

// So many steps can leave something open that the contract has no place for each of them.
func TestWhatIsOpenFitsIntoTheTranscript(t *testing.T) {
	world := begin(t, map[string]any{"max_steps": 400}, nil)
	world.open()
	world.verdict = cases.Verdict{Result: cases.Allow, Unchecked: []string{"time"}}
	for range 400 {
		write := world.use(session.Writing, "k11", "calendar.change", "internal")
		write.Tool = "calendar@1.2.0"
		if _, err := world.calls.Declare(t.Context(), world.test.ID, write, nothing); err != nil {
			t.Fatal(err)
		}
	}
	seen := world.finish(cases.Ending{}).Transcript
	want := []cases.Untested{{What: "area_rules"}, {What: "access"}, {What: "budget"}, {What: "time"}}
	if !slices.Equal(seen.Untested, want) || len(seen.Steps) != 400 {
		t.Errorf("%d steps, open is %+v", len(seen.Steps), seen.Untested)
	}
}
