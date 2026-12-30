package expressions_test

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/expressions"
)

// holds compiles a condition about arguments and evaluates it for a JSON text.
func holds(t *testing.T, condition, text string) (bool, error) {
	t.Helper()
	compiled, err := expressions.Compile(condition, expressions.Arguments)
	if err != nil {
		t.Fatalf("%s: %v", condition, err)
	}
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatal(err)
	}
	return compiled.Holds(value)
}

func TestConditionsAboutJSON(t *testing.T) {
	const text = `{"to":["a@example.com"],"amount":12,"rate":0.5,"draft":true,"note":null}`
	for condition, wanted := range map[string]bool{
		`arguments.amount == 12`:                                true,
		`arguments.amount > 11 && arguments.amount < 12.5`:      true,
		`arguments.rate >= 1`:                                   false,
		`arguments.to.exists(one, one.endsWith("example.com"))`: true,
		`size(arguments.to) == 2`:                               false,
		`arguments.draft`:                                       true,
		`arguments.note == null`:                                true,
		`has(arguments.subject)`:                                false,
	} {
		found, err := holds(t, condition, text)
		if err != nil || found != wanted {
			t.Errorf("%s: %v, %v", condition, found, err)
		}
	}
}

func TestWhatCannotBeEvaluatedIsNotTrue(t *testing.T) {
	for _, condition := range []string{
		`arguments.missing == 1`, `arguments.amount.startsWith("1")`, `arguments.amount`,
		`arguments.list.all(a, arguments.list.all(b, arguments.list.all(c, a + b + c > 0)))`,
	} {
		list := "[" + strings.Repeat("1,", 200) + "1]"
		if found, err := holds(t, condition, `{"amount":12,"list":`+list+`}`); found || err == nil {
			t.Errorf("%s: %v, %v", condition, found, err)
		}
	}
}

func TestWhatIsNoConditionIsRefused(t *testing.T) {
	for condition, wanted := range map[string]string{
		`arguments.amount >`:    "line 1, column",
		`parameters.amount > 1`: "undeclared reference to 'parameters'",
		`"a" + "b"`:             "not true or false",
	} {
		_, err := expressions.Compile(condition, expressions.Arguments)
		if err == nil || !strings.Contains(err.Error(), wanted) {
			t.Errorf("%s: %v", condition, err)
		}
	}
}
