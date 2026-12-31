package expressions_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/expressions"
)

// object describes what the expressions of the tests find under a path.
func object(path string, members map[string]expressions.Member) *expressions.Object {
	return &expressions.Object{Path: path, Members: members}
}

// scope is what they see. Every run has done ask and answer before, and only some have done check.
func scope() *expressions.Scope {
	offer := object("steps.ask.output", map[string]expressions.Member{
		"price_cents": {Kind: expressions.Whole},
		"delivery":    {Kind: expressions.Text, Maybe: true},
	})
	inputs := object("inputs", map[string]expressions.Member{
		"order":  {Kind: expressions.Text},
		"wish":   {Kind: expressions.FreeText},
		"count":  {Kind: expressions.Whole},
		"rate":   {Kind: expressions.Number},
		"urgent": {Kind: expressions.Truth},
	})
	ask := object("steps.ask", map[string]expressions.Member{"output": {Object: offer}})
	answer := object("steps.answer", map[string]expressions.Member{"output": {Kind: expressions.FreeText}})
	check := object("steps.check", map[string]expressions.Member{"outcome": {Kind: expressions.Text}})
	return expressions.NewScope(inputs, object("steps", map[string]expressions.Member{
		"ask":    {Object: ask},
		"answer": {Object: answer},
		"check":  {Object: check, Maybe: true},
	}))
}

// values are those of a run that has done all steps.
var values = expressions.Values{
	"inputs": map[string]any{
		"order": "ORD-000001", "wish": "blue", "count": int64(3), "rate": 0.25, "urgent": true,
	},
	"steps": map[string]any{
		"ask":    map[string]any{"output": map[string]any{"price_cents": int64(99900)}},
		"answer": map[string]any{"output": "There is only a red one."},
		"check":  map[string]any{"outcome": "approve"},
	},
	"event": map[string]any{"order": "ORD-000001", "pieces": 2.0, "list": []any{1.0, 2.0}},
}

func TestConditions(t *testing.T) {
	for _, condition := range []struct {
		text  string
		holds bool
	}{
		{"inputs.count <= 3 && inputs.rate < 1", true},
		{"inputs.urgent", true},
		{"steps.ask.output.price_cents > 100000", false},
		{"inputs.order in ['ORD-000001', 'ORD-000002']", true},
		{"inputs.order.matches('^ORD-0+1$')", true},
		{"has(steps.check) && steps.check.outcome == 'approve'", true},
		{"has(steps.ask.output.delivery) && steps.ask.output.delivery > '2026-12-31'", false},
		{"event.order == inputs.order && event.pieces > 1", true},
		{"has(event.colour) && event.colour == 'blue'", false},
	} {
		compiled, err := scope().WithEvent().Compile(condition.text, expressions.Condition)
		if err != nil {
			t.Errorf("%s: %v", condition.text, err)
			continue
		}
		if holds, err := compiled.Holds(values); err != nil || holds != condition.holds {
			t.Errorf("%s: %v, %v", condition.text, holds, err)
		}
	}
}

func TestOnlyWordsForAnAgentReadFreeText(t *testing.T) {
	const words = "'Not ' + inputs.wish + ' for ' + string(steps.ask.output.price_cents) + '? ' + steps.answer.output"
	if _, err := scope().Compile(words, expressions.Words); err == nil {
		t.Error("another step can read free text")
	}
	compiled, err := scope().ForAgent().Compile(words, expressions.Words)
	if err != nil {
		t.Fatal(err)
	}
	text, err := compiled.Text(values)
	if err != nil || text != "Not blue for 99900? There is only a red one." {
		t.Errorf("the agent gets %q: %v", text, err)
	}
	sources := []expressions.Source{{Name: "answer", Free: true}, {Name: "ask"}, {Name: "inputs", Free: true}}
	if !slices.Equal(compiled.Sources(), sources) {
		t.Errorf("it comes from %v, not %v", compiled.Sources(), sources)
	}
}

func TestSingleValuesAreTexts(t *testing.T) {
	for _, value := range []struct{ expression, text string }{
		{"inputs.order", "ORD-000001"},
		{"inputs.count + 1", "4"},
		{"inputs.rate * 10000000.0", "2500000"},
		{"!inputs.urgent", "false"},
	} {
		compiled, err := scope().Compile(value.expression, expressions.Single)
		if err != nil {
			t.Errorf("%s: %v", value.expression, err)
			continue
		}
		if text, err := compiled.Text(values); err != nil || text != value.text {
			t.Errorf("%s: %q, %v", value.expression, text, err)
		}
	}
}

func TestParametersAreJSON(t *testing.T) {
	const text = "{'order': inputs.order, 'pieces': [inputs.count, 1.5], 'urgent': inputs.urgent, 'note': null}"
	compiled, err := scope().Compile(text, expressions.Parameters)
	if err != nil {
		t.Fatal(err)
	}
	parameters, err := compiled.JSON(values)
	const wanted = `{"note":null,"order":"ORD-000001","pieces":[3,1.5],"urgent":true}`
	if err != nil || string(parameters) != wanted {
		t.Errorf("the parameters are %s: %v", parameters, err)
	}
}

func TestWrongExpressionsAreRefused(t *testing.T) {
	for _, wrong := range []struct {
		text   string
		wanted expressions.Result
		what   string
	}{
		{"inputs.order ==", expressions.Condition, "line 1, column"},
		{"inputs.colour == 'red'", expressions.Condition, "undefined field 'colour'"},
		{"order == 'x'", expressions.Condition, "undeclared reference to 'order'"},
		{"event.order == 'x'", expressions.Condition, "undeclared reference to 'event'"},
		{"steps.tell.outcome == 'x'", expressions.Condition, "undefined field 'tell'"},
		{"steps.check.outcome == 'x'", expressions.Condition, "ask has(steps.check) first"},
		{"steps.ask.output.delivery == 'x'", expressions.Condition, "ask has(steps.ask.output.delivery) first"},
		{"inputs.wish == 'red'", expressions.Condition, "(free text, string)"},
		{"size([inputs.wish]) == 1", expressions.Condition, "inputs.wish is free text"},
		{"size([steps.ask]) == 1", expressions.Condition, "steps.ask has members"},
		{"inputs.count", expressions.Condition, "it gives int, not true or false"},
		{"inputs.count", expressions.Words, "it gives int, not a text"},
		{"[inputs.count]", expressions.Single, "it gives list(int), not a text, a number"},
		{"[inputs.count]", expressions.Parameters, "it gives list(int), not a map"},
		{"{1: inputs.count}", expressions.Parameters, "not a map with texts"},
		{"{'wish': inputs.wish}", expressions.Parameters, "inputs.wish is free text"},
	} {
		_, err := scope().Compile(wrong.text, wrong.wanted)
		if err == nil || !strings.Contains(err.Error(), wrong.what) {
			t.Errorf("%s: %v", wrong.text, err)
		}
	}
}

func TestWhatHasNoResultIsAnError(t *testing.T) {
	many := "event.list"
	for range 20 {
		many = "event.list.map(one, " + many + ")"
	}
	for _, wrong := range []struct{ condition, what string }{
		{"event.colour == 'blue'", "no such key"},
		{"event.order", "not true or false"},
		{"1 / (inputs.count - 3) == 1", "division by zero"},
		{"size(" + many + ") == 1", "cost limit"},
	} {
		compiled, err := scope().WithEvent().Compile(wrong.condition, expressions.Condition)
		if err != nil {
			t.Errorf("%s: %v", wrong.condition, err)
			continue
		}
		if holds, err := compiled.Holds(values); holds || err == nil || !strings.Contains(err.Error(), wrong.what) {
			t.Errorf("%s: %v, %v", wrong.condition, holds, err)
		}
	}
}

func TestWhatJSONDoesNotHaveIsAnError(t *testing.T) {
	for _, wrong := range []struct{ parameters, what string }{
		{"{'a': 9007199254740992}", "too large"},
		{"{'a': 0.0 / 0.0}", "no number"},
		{"{'a': [duration('1s')]}", "no form in JSON"},
		{"{'a': {1: 'b'}}", "a: int is no name"},
	} {
		compiled, err := scope().Compile(wrong.parameters, expressions.Parameters)
		if err != nil {
			t.Errorf("%s: %v", wrong.parameters, err)
			continue
		}
		if value, err := compiled.JSON(values); err == nil || !strings.Contains(err.Error(), wrong.what) {
			t.Errorf("%s: %s, %v", wrong.parameters, value, err)
		}
	}
}
