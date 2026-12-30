package rulebook

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/open-policy-agent/opa/v1/ast"
)

// speaksIn asks a module about an input.
func speaksIn(t *testing.T, kind Type, text, input string) (bool, error) {
	t.Helper()
	compiled, err := compileModule(kind, text)
	if err != nil {
		t.Fatal(err)
	}
	read, err := readInput([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	return compiled.speaks(t.Context(), read)
}

func TestARuleSpeaksWhenItIsTrue(t *testing.T) {
	const module = `package rule

deny if {
	input.facts.ibans.count > 0
	outside
}

outside if count(input.facts.recipients.external_domains) > 0
`
	for input, expected := range map[string]bool{
		`{"facts": {"ibans": {"count": 1}, "recipients": {"external_domains": ["example.com"]}}}`: true,
		`{"facts": {"ibans": {"count": 1}, "recipients": {"external_domains": []}}}`:              false,
		`{"facts": {"ibans": {"count": 0}, "recipients": {"external_domains": ["example.com"]}}}`: false,
		`{}`: false,
	} {
		if spoken, err := speaksIn(t, Prohibition, module, input); err != nil || spoken != expected {
			t.Errorf("%s: %t, %v", input, spoken, err)
		}
	}
}

func TestEveryTypeHasItsOwnAnswer(t *testing.T) {
	for kind, answer := range answers {
		module := "package rule\n\ndefault " + answer + " := false\n\n" + answer + " if input.action == \"mail.send\"\n"
		for action, expected := range map[string]bool{"mail.send": true, "file.write": false} {
			if spoken, err := speaksIn(t, kind, module, `{"action": "`+action+`"}`); err != nil || spoken != expected {
				t.Errorf("%s about %s: %t, %v", kind, action, spoken, err)
			}
		}
	}
}

// A module that does more than its type allows, or that could never speak, is refused at once.
func TestModulesAreRefused(t *testing.T) {
	for name, each := range map[string]struct {
		kind       Type
		rest, flaw string
	}{
		"no answer":            {Condition, `helper if input.action == "a.b"`, "has to define deny"},
		"another answer":       {Condition, `refer if input.action == "a.b"`, "does not define refer"},
		"a second answer":      {Referral, "refer if true\n\nrelax if true", "does not define relax"},
		"a set":                {Condition, "deny contains input.action", "true or false"},
		"a text":               {Condition, `deny := "no"`, "true or false"},
		"a function":           {Condition, "deny(x) if x == 1", "true or false"},
		"another document":     {Condition, "deny if data.people.admin", "nothing but the input"},
		"any document":         {Condition, "deny if data[input.action]", "recursive"},
		"an imported document": {Condition, "import data.people\n\ndeny if people.a", "nothing but the input"},
		"a mistyped member":    {Condition, "deny if input.facts.ibans.cuont > 0", "undefined ref"},
		"a number as text":     {Condition, `deny if input.facts.ibans.count == "1"`, "match error"},
		"a person":             {Prohibition, `deny if input.principal == "p"`, "undefined ref"},
		"the network":          {Condition, `deny if http.send({"method": "get"})`, "undefined function"},
		"the clock":            {Condition, "deny if time.now_ns() > 0", "undefined function"},
		"a rule about itself":  {Condition, "deny if deny", "recursive"},
		"an unused variable":   {Condition, "deny if {\n\tx := 1\n\tinput.mode == \"write\"\n}", "unused"},
		"no Rego":              {Condition, "deny everything", "rego_parse_error"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := compileModule(each.kind, "package rule\n\n"+each.rest+"\n")
			if err == nil || !strings.Contains(err.Error(), each.flaw) {
				t.Errorf("got %v", err)
			}
		})
	}
	for _, module := range []string{"", "package other\n\ndeny if input.mode == \"write\"\n"} {
		if _, err := compileModule(Condition, module); err == nil {
			t.Errorf("%q is taken", module)
		}
	}
}

// The evaluator has functions for HTTP, the clock, chance and its own settings. Modules can call none
// of them, and none that a new version of it brings.
func TestOnlyTheFunctionsOfTheContractExist(t *testing.T) {
	listed := functions()
	every := ast.CapabilitiesForThisVersion().Builtins
	for _, name := range listed {
		index := slices.IndexFunc(every, func(each *ast.Builtin) bool { return each.Name == name })
		if index < 0 || every[index].Nondeterministic || every[index].Deprecated {
			t.Errorf("%s does not exist or does more than compute with its arguments", name)
		}
	}
	others := 0
	for _, each := range every {
		// The compiler takes out calls of print.
		if slices.Contains(listed, each.Name) || slices.Contains(operators, each.Name) || each.Name == "print" {
			continue
		}
		others++
		arguments := strings.TrimSuffix(strings.Repeat("1, ", each.Decl.Arity()), ", ")
		_, err := compileModule(Condition, "package rule\n\ndeny if "+each.Name+"("+arguments+")\n")
		if err == nil || !strings.Contains(err.Error(), "undefined function") {
			t.Errorf("a module can call %s: %v", each.Name, err)
		}
	}
	if others < 100 {
		t.Errorf("only %d other functions were tried", others)
	}
}

// A rule that has no answer must never look like one that is silent.
func TestFailuresAreNoAnswers(t *testing.T) {
	t.Run("a function that fails", func(t *testing.T) {
		module := "package rule\n\ndeny if to_number(input.purpose) > 1\n"
		if _, err := speaksIn(t, Condition, module, `{"purpose": "invoice"}`); err == nil {
			t.Error("the rule answered")
		}
	})
	t.Run("two answers at once", func(t *testing.T) {
		module := "package rule\n\ndeny := true if input.action == \"a.b\"\n\ndeny := false if input.purpose == \"c\"\n"
		if _, err := speaksIn(t, Condition, module, `{"action": "a.b", "purpose": "c"}`); err == nil {
			t.Error("the rule answered")
		}
	})
	const slow = `package rule

deny if {
	some a in input.parameters.list
	some b in input.parameters.list
	some c in input.parameters.list
	some d in input.parameters.list
	a + b + c + d == 0
}
`
	list := `{"parameters": {"list": [` + strings.TrimSuffix(strings.Repeat("1, ", 1000), ", ") + `]}}`
	t.Run("too slow", func(t *testing.T) {
		begun := time.Now()
		if _, err := speaksIn(t, Condition, slow, list); !errors.Is(err, ErrTooLong) {
			t.Errorf("got %v", err)
		}
		if took := time.Since(begun); took > 5*time.Second {
			t.Errorf("it took %s", took)
		}
	})
	t.Run("nobody waits any more", func(t *testing.T) {
		compiled, err := compileModule(Condition, slow)
		if err != nil {
			t.Fatal(err)
		}
		input, err := readInput([]byte(list))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		if _, err := compiled.speaks(ctx, input); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("got %v", err)
		}
	})
}
