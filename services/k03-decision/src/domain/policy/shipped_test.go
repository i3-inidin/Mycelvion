// Tests of the sets the product brings, against the files in contracts/.

package policy

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/cedar-policy/cedar-go"
)

// repository is the root of the repository, as seen from this directory.
var repository = os.DirFS("../../../../..")

// read returns a file of the repository.
func read(t *testing.T, name string) []byte {
	t.Helper()
	content, err := fs.ReadFile(repository, name)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// shipped returns what is built into the program.
func shipped(t *testing.T) *Shipped {
	t.Helper()
	found, err := ReadShipped()
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// everything returns the shipped sets together with every example set of the contract, and the
// policies as one text. This is what tests/run.sh of the contract evaluates.
func everything(t *testing.T) (*Sets, []byte) {
	t.Helper()
	product := shipped(t)
	names, err := fs.Glob(repository, "contracts/k03-policies/example-area-*.cedar")
	if err != nil || len(names) == 0 {
		t.Fatalf("example sets: %v, %v", names, err)
	}
	text := append(bytes.Clone(baselineText), defaultText...)
	var area []*Set
	for _, name := range names {
		content := read(t, name)
		_, set, _ := strings.Cut(strings.TrimSuffix(name, ".cedar"), "example-area-")
		rules, err := product.Schema.ReadRules(set, Area, content)
		if err != nil {
			t.Fatal(err)
		}
		area = append(area, &Set{Name: set, Tier: Area, Version: 1, Rules: rules})
		text = append(text, content...)
	}
	sets, err := product.With(area...)
	if err != nil {
		t.Fatal(err)
	}
	return sets, text
}

// question returns the question of an example of the contract.
func question(t *testing.T, product *Shipped, name string) cedar.Request {
	t.Helper()
	index := slices.IndexFunc(product.Examples, func(example Example) bool { return example.Name == name })
	if index < 0 {
		t.Fatalf("no example %q", name)
	}
	found, err := product.Schema.Question(product.Examples[index])
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestTheProgramHoldsTheFilesOfTheContract(t *testing.T) {
	for name, held := range map[string][]byte{
		"contracts/k03-policy.cedarschema":           schemaText,
		"contracts/k03-policies/baseline.cedar":      baselineText,
		"contracts/k03-policies/default.cedar":       defaultText,
		"contracts/k03-policies/tests/cases.tsv":     examplesText,
		"contracts/k03-policies/tests/entities.json": entitiesText,
	} {
		if !bytes.Equal(read(t, name), held) {
			t.Errorf("copy %s to services/k03-decision/src/domain/policy/generated/", name)
		}
	}
}

func TestShippedSets(t *testing.T) {
	product := shipped(t)
	if product.Baseline.Version < 1 || product.Default.Version < 1 {
		t.Errorf("versions %d and %d", product.Baseline.Version, product.Default.Version)
	}
	if len(product.Baseline.Rules) == 0 || len(product.Default.Rules) == 0 {
		t.Error("a shipped set has no rules")
	}
}

// The reference has no features, so an example must also hold when all of them are on.
func TestEveryExampleOfTheContract(t *testing.T) {
	sets, _ := everything(t)
	product := shipped(t)
	if len(product.Examples) < 80 {
		t.Fatalf("%d examples; the contract has more", len(product.Examples))
	}
	for _, example := range product.Examples {
		t.Run(example.Name, func(t *testing.T) {
			needed := example.Features
			holds := func(on []string) error {
				example.Features = on
				return sets.Check(example, product.Entities)
			}
			if err := errors.Join(holds(needed), holds(sets.Features)); err != nil {
				t.Error(err)
			}
			if len(needed) > 0 && holds(nil) == nil {
				t.Errorf("it holds without %v", needed)
			}
		})
	}
}

func TestTheBaselineHasExamplesThatHoldEverywhere(t *testing.T) {
	product := shipped(t)
	found, err := product.Forbidden()
	if err != nil {
		t.Fatal(err)
	}
	if len(found) < 20 {
		t.Errorf("only %d examples", len(found))
	}
	for _, example := range found {
		if example.Expected != Deny {
			t.Errorf("%s is denied by the baseline but expected to be allowed", example.Name)
		}
	}
}
