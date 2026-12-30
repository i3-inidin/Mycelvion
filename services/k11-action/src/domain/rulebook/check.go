// What is wrong with a document that somebody proposes (K11 LLD 3.2): the errors of its module and the
// tests that do not give what their author expects.

package rulebook

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/open-policy-agent/opa/v1/ast"
)

// maxFlaws is how many findings an author gets at once.
const maxFlaws = 50

// Flaws are everything that is wrong with a document. They are for the person who proposes it: nobody
// else learns why an action is denied.
type Flaws []string

// Error implements error.
func (f Flaws) Error() string {
	return strings.Join(f[:min(len(f), maxFlaws)], "\n")
}

// explain turns an error of a module into lines for its author.
func explain(err error) Flaws {
	all, ok := errors.AsType[ast.Errors](err)
	if !ok {
		return Flaws{err.Error()}
	}
	found := make(Flaws, 0, len(all))
	for _, each := range all {
		if each.Location != nil {
			found = append(found, fmt.Sprintf("line %d: %s", each.Location.Row, each.Message))
		} else {
			found = append(found, each.Message)
		}
	}
	return found
}

// Try runs the tests of a rule and returns the Flaws they show. A rule that has never spoken in a test,
// or never been silent, is one too: its author has not seen what it does.
func (r *Rule) Try(ctx context.Context) error {
	var found Flaws
	expected := map[bool]bool{}
	for _, test := range r.Tests {
		expected[test.Expected] = true
		spoken, err := r.try(ctx, test.Input)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			found = append(found, fmt.Sprintf("test %q: %s", test.Name, strings.Join(explain(err), "; ")))
		case spoken != test.Expected:
			found = append(found, fmt.Sprintf("test %q: %s is %t", test.Name, answers[r.Type], spoken))
		}
	}
	if len(expected) < 2 {
		found = append(found, "the tests need a case in which the rule speaks and one in which it does not")
	}
	if len(found) > 0 {
		return found
	}
	return nil
}

// try asks the rule about the input of one test. The input has only what a rule of this type sees, or
// the test would show something that never happens.
func (r *Rule) try(ctx context.Context, text jsontext.Value) (bool, error) {
	if r.Type == Prohibition {
		var members map[string]jsontext.Value
		if err := json.Unmarshal(text, &members); err != nil {
			return false, err
		}
		for _, name := range slices.Sorted(maps.Keys(members)) {
			if !slices.Contains(ofTheAction, name) {
				return false, errors.New("a prohibition does not see " + name)
			}
		}
	}
	input, err := readInput(text)
	if err != nil {
		return false, err
	}
	return r.module.speaks(ctx, input)
}
