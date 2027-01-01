package definition

import (
	"encoding/json/jsontext"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/expressions"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/refusal"
)

// everyKind returns the example with every kind of step.
func everyKind(t *testing.T, changes ...string) *Definition {
	t.Helper()
	made, err := read(strings.NewReplacer(changes...).Replace(file(t, "every-kind")))
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// step returns one of its steps.
func step(t *testing.T, made *Definition, id string) *Step {
	t.Helper()
	found, there := made.Step(id)
	if !there {
		t.Fatalf("there is no step %s", id)
	}
	return found
}

// refuses fails the test when the error is not a refusal with this reason that tells this.
func refuses(t *testing.T, name string, err error, reason refusal.Reason, tells string) {
	t.Helper()
	refused, is := errors.AsType[*refusal.Refusal](err)
	if !is || refused.Reason != reason || !strings.Contains(refused.Detail, tells) {
		t.Errorf("%s: %v", name, err)
	}
}

func TestInputsFitTheirFields(t *testing.T) {
	made := everyKind(t, "maximum: 20 }", "maximum: 20 }\n  rate: { type: number }\n  urgent: { type: boolean }")
	inputs, err := made.Started(jsontext.Value(
		`{"order": "ORD-000001", "wish": "blue", "count": 3.0, "rate": 2, "urgent": true}`))
	expected := map[string]any{
		"order": "ORD-000001", "wish": "blue", "count": int64(3), "rate": 2.0, "urgent": true,
	}
	if err != nil || !maps.Equal(inputs, expected) {
		t.Errorf("%v, %v", inputs, err)
	}
	_, err = made.Started(jsontext.Value(
		`{"order": "ORD-000001", "wish": "blue", "count": 3, "rate": 1e999, "urgent": true}`))
	refuses(t, "a number that no program keeps", err, refusal.InvalidRequest, "/inputs/rate: is too large")
}

func TestOtherInputsAreRefused(t *testing.T) {
	made := everyKind(t, ", maximum: 20 }", " }\n  day: { type: string, format: date }")
	const rest = `"wish": "secret", "day": "2027-01-04"`
	const noDay = `{"order": "ORD-000001", "count": 1, "wish": "secret", "day": "4 January"}`
	for name, change := range map[string]struct{ inputs, tells string }{
		"nothing":               {``, "/inputs: lacks"},
		"no object":             {`[]`, "/inputs"},
		"no JSON":               {`{`, "not valid JSON"},
		"one that is missing":   {`{"order": "ORD-000001", ` + rest + `}`, "/inputs: lacks count"},
		"one that nobody knows": {`{"order": "ORD-000001", "count": 1, "by": 1, ` + rest + `}`, "has unknown"},
		"another text":          {`{"order": "ORD-1", "count": 1, ` + rest + `}`, "/inputs/order"},
		"a fraction":            {`{"order": "ORD-000001", "count": 1.5, ` + rest + `}`, "/inputs/count"},
		"a text for a number":   {`{"order": "ORD-000001", "count": "1", ` + rest + `}`, "/inputs/count"},
		"too little":            {`{"order": "ORD-000001", "count": 0, ` + rest + `}`, "/inputs/count"},
		"too large to be kept":  {`{"order": "ORD-000001", "count": 9007199254740992, ` + rest + `}`, "too large"},
		"no day":                {noDay, "/inputs/day"},
	} {
		_, err := made.Started(jsontext.Value(change.inputs))
		refuses(t, name, err, refusal.InvalidRequest, change.tells)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: the refusal tells what somebody has written", name)
		}
	}
}

func TestAFormTakesOnlyItsFields(t *testing.T) {
	made := everyKind(t)
	approve := step(t, made, "approve")
	values, err := made.Filled(approve, jsontext.Value(`{"rating": 4}`))
	if err != nil || !maps.Equal(values, map[string]any{"rating": int64(4)}) {
		t.Errorf("%v, %v", values, err)
	}
	_, err = made.Filled(approve, nil)
	refuses(t, "nothing", err, refusal.InvalidRequest, "/values: lacks rating")
	_, err = made.Filled(approve, jsontext.Value(`{"rating": 6}`))
	refuses(t, "too much", err, refusal.InvalidRequest, "/values/rating")

	plain := everyKind(t, "    form: { $ref: \"#/forms/review\" }\n    outcomes", "    outcomes")
	if values, err := plain.Filled(step(t, plain, "approve"), nil); err != nil || len(values) != 0 {
		t.Errorf("without a form: %v, %v", values, err)
	}
	_, err = plain.Filled(step(t, plain, "approve"), jsontext.Value(`{"rating": 4}`))
	refuses(t, "a value without a form", err, refusal.InvalidRequest, "/values: has unknown")
}

// run is what a run of the example has when an agent has answered.
func run(order string) expressions.Values {
	return expressions.Values{
		expressions.Inputs: map[string]any{"order": order, "wish": "blue", "count": int64(3)},
		expressions.Steps:  map[string]any{"ask": map[string]any{"output": map[string]any{"price_cents": int64(500)}}},
	}
}

func TestAMessageIsFilledInEveryLanguage(t *testing.T) {
	made := everyKind(t)
	message, err := made.Message(step(t, made, "tell"), run("{count}"))
	expected := Template{
		"de": {Subject: "Bestellung {count}", Text: "3 Stück sind bestellt."},
		"en": {Subject: "Order {count}", Text: "3 pieces are ordered."},
	}
	if err != nil || !maps.Equal(message, expected) {
		t.Errorf("%v, %v", message, err)
	}
	_, err = made.Message(step(t, made, "tell"), run(strings.Repeat("9", 200)))
	refuses(t, "a long subject", err, refusal.InvalidExpression, "too long")
	_, err = made.Message(step(t, made, "tell"), expressions.Values{})
	refuses(t, "no values", err, refusal.InvalidExpression, "/steps/5/values/count")
}

func TestATaskShowsTheActionThatComes(t *testing.T) {
	made := everyKind(t)
	planned, shown, err := made.Planned(step(t, made, "approve"), run("ORD-000001"))
	if err != nil || !shown || planned.ActionType != "order.create" || planned.Tool != "shop-gateway" ||
		planned.Target != "shop:orders" || planned.DataClass != "internal" ||
		string(planned.Parameters) != `{"count":3,"order":"ORD-000001"}` {
		t.Errorf("%+v, %v", planned, err)
	}
	_, _, err = made.Planned(step(t, made, "approve"), expressions.Values{})
	refuses(t, "no values", err, refusal.InvalidExpression, "/steps/4/params")
	if _, shown, err := made.Planned(step(t, made, "tell"), run("ORD-000001")); shown || err != nil {
		t.Errorf("a step without a preview has one: %v", err)
	}
}
