// Tests of the sets the product brings, against the files in contracts/.

package policy

import (
	"bytes"
	"io/fs"
	"os"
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

// on and off are the states of every operator feature.
func on(string) bool  { return true }
func off(string) bool { return false }

// everything returns the shipped sets together with every example set of the contract, and the
// policies as one text. This is what tests/run.sh of the contract evaluates.
func everything(t *testing.T) (*Combination, []byte) {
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
	combination, err := product.Combine(area, on)
	if err != nil {
		t.Fatal(err)
	}
	return combination, text
}

// cases returns the examples of the contract with their entities.
func cases(t *testing.T, schema *Schema) ([]Example, cedar.EntityMap) {
	t.Helper()
	examples, err := schema.ReadExamples(read(t, "contracts/k03-policies/tests/cases.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	entities, err := schema.ReadEntities(read(t, "contracts/k03-policies/tests/entities.json"))
	if err != nil {
		t.Fatal(err)
	}
	return examples, entities
}

func TestTheProgramHoldsTheFilesOfTheContract(t *testing.T) {
	for name, held := range map[string][]byte{
		"contracts/k03-policy.cedarschema":      schemaText,
		"contracts/k03-policies/baseline.cedar": baselineText,
		"contracts/k03-policies/default.cedar":  defaultText,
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

func TestEveryCaseOfTheContract(t *testing.T) {
	combination, _ := everything(t)
	examples, entities := cases(t, combination.schema)
	if len(examples) < 80 {
		t.Fatalf("%d cases; the contract has more", len(examples))
	}
	for _, example := range examples {
		t.Run(example.Name, func(t *testing.T) {
			if err := combination.Check(example, entities); err != nil {
				t.Error(err)
			}
		})
	}
}
