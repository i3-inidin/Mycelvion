package rulebook

import (
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"
)

const (
	aNewsletter = `{"action": "mail.send", "purpose": "newsletter"}`
	anOffer     = `{"action": "mail.send", "purpose": "offer"}`
)

// proposal is a document that passes its checks.
func proposal(changes ...func(*Content)) Content {
	content := Content{
		ID: "mail.no-newsletters", Area: "sales", Tier: TierDefault, Type: Condition,
		Title: "No newsletters", ReasonCode: "newsletter", Owner: "head-of-sales",
		ActionTypes: []string{"mail.send"},
		Rego:        "package rule\n\ndeny if input.purpose == \"newsletter\"\n",
		Tests: []Test{
			{Name: "a newsletter", Expected: true, Input: jsontext.Value(aNewsletter)},
			{Name: "an offer", Expected: false, Input: jsontext.Value(anOffer)},
		},
	}
	for _, change := range changes {
		change(&content)
	}
	return content
}

func TestAProposalThatPassesItsChecks(t *testing.T) {
	rule, err := Compile(proposal(), 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := rule.Try(t.Context()); err != nil {
		t.Error(err)
	}
	if rule.Name() != "mail.no-newsletters@3" {
		t.Errorf("name %s", rule.Name())
	}
}

func TestProposalsWithFlaws(t *testing.T) {
	for flaw, change := range map[string]func(*Content){
		"belong to the shipped rules":  func(c *Content) { c.ID = "default.mail" },
		"only shipped rules":           func(c *Content) { c.Tier = TierBaseline },
		"without an area":              func(c *Content) { c.Area = "" },
		"belongs to the tier baseline": func(c *Content) { c.ID, c.Area = "baseline.mail", "" },
		"tier and type exception":      func(c *Content) { c.Type = Exception },
		"relaxes belongs":              func(c *Content) { c.Tier, c.Type = TierException, Exception },
		"belongs to an exception":      func(c *Content) { c.Relaxes = "default.mail" },
		"approval_minutes":             func(c *Content) { c.ApprovalMinutes = 30 },
		"no data_classes":              func(c *Content) { c.Type, c.DataClasses = Prohibition, []string{"secret"} },
		"line 3: undefined ref":        func(c *Content) { c.Rego = "package rule\n\ndeny if input.prupose == \"x\"" },
	} {
		_, err := Compile(proposal(change), 1)
		if flaws, ok := errors.AsType[Flaws](err); !ok || !strings.Contains(flaws.Error(), flaw) {
			t.Errorf("not %q but %v", flaw, err)
		}
	}
}

func TestTestsThatShowAFlaw(t *testing.T) {
	for name, each := range map[string]struct {
		change func(*Content)
		flaw   string
	}{
		"another result": {func(c *Content) { c.Tests[1].Input = c.Tests[0].Input }, `test "an offer": deny is true`},
		"never silent":   {func(c *Content) { c.Tests = c.Tests[:1] }, "one in which it does not"},
		"no tests":       {func(c *Content) { c.Tests = nil }, "one in which it does not"},
		"no input":       {func(c *Content) { c.Tests[0].Input = nil }, `test "a newsletter"`},
		"a person before a guardian": {func(c *Content) {
			c.Type, c.Rego = Prohibition, "package rule\n\ndeny if input.action == \"mail.send\""
		}, "a prohibition does not see purpose"},
	} {
		t.Run(name, func(t *testing.T) {
			rule, err := Compile(proposal(each.change), 1)
			if err != nil {
				t.Fatal(err)
			}
			if err := rule.Try(t.Context()); err == nil || !strings.Contains(err.Error(), each.flaw) {
				t.Errorf("got %v", err)
			}
		})
	}
}

// Whoever evaluates a rule gets it without its tests and has to find the same hash.
func TestTheHashIsThatOfTheRuleWithoutItsTests(t *testing.T) {
	first, err := proposal().Hash()
	if err != nil {
		t.Fatal(err)
	}
	for name, each := range map[string]struct {
		change func(*Content)
		same   bool
	}{
		"other tests":  {func(c *Content) { c.Tests = c.Tests[:1] }, true},
		"other module": {func(c *Content) { c.Rego += "\n" }, false},
		"other area":   {func(c *Content) { c.Area = "purchasing" }, false},
		"other owner":  {func(c *Content) { c.Owner = "head-of-marketing" }, false},
	} {
		if hash, err := proposal(each.change).Hash(); err != nil || (hash == first) != each.same {
			t.Errorf("%s: %s, %v", name, hash, err)
		}
	}
}

func TestWhichActionsARuleConcerns(t *testing.T) {
	for _, each := range []struct {
		types, classes    []string
		action, dataClass string
		expected          bool
	}{
		{[]string{"mail.send"}, nil, "mail.send", "internal", true},
		{[]string{"mail.send"}, nil, "file.write", "internal", false},
		{[]string{"*"}, nil, "file.write", "internal", true},
		{[]string{"*"}, []string{"secret"}, "file.write", "internal", false},
		{[]string{"file.write"}, []string{"secret"}, "file.write", "secret", true},
	} {
		rule := Rule{Content: Content{ActionTypes: each.types, DataClasses: each.classes}}
		if got := rule.concerns(each.action, each.dataClass); got != each.expected {
			t.Errorf("%v %v about %s %s: %t", each.types, each.classes, each.action, each.dataClass, got)
		}
	}
}
