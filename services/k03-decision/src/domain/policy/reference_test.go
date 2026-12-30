// Comparison with the reference implementation of Cedar (K03 LLD 11): it must read, check and decide
// everything as cedar-go does. Any difference fails the build.

package policy

import (
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/cedar-policy/cedar-go"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// questions is how many made-up questions both implementations answer.
const questions = 2000

// pinned finds the release of the reference that CI uses to test the contracts.
var pinned = regexp.MustCompile(`CEDAR_VERSION: ([0-9.]+)\s+CEDAR_SHA256: ([0-9a-f]{64})`)

// cedarCLI is Cedar's own command line program, written in Rust.
type cedarCLI struct {
	t         *testing.T
	program   string
	directory string
}

// newCLI downloads the pinned release and checks its hash.
func newCLI(t *testing.T) cedarCLI {
	t.Helper()
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the pinned release of the Cedar CLI is a program for linux/amd64; CI runs this test")
	}
	release := pinned.FindSubmatch(read(t, ".github/workflows/contracts.yml"))
	if release == nil {
		t.Fatal("contracts.yml does not pin the Cedar CLI")
	}
	const name = "cedar-policy-cli-x86_64-unknown-linux-gnu"
	directory := t.TempDir()
	archive := filepath.Join(directory, "cedar.tar.xz")
	// This process speaks only post-quantum TLS, which the server of the release does not.
	run(t, "curl", "-sSfL", "-o", archive, "https://github.com/cedar-policy/cedar/releases/download/cedar-policy-cli-v"+
		string(release[1])+"/"+name+".tar.xz")
	content, err := fs.ReadFile(os.DirFS(directory), "cedar.tar.xz")
	if err != nil {
		t.Fatal(err)
	}
	if hash := wire.SHA256(content); hash != wire.Hash("sha256:"+string(release[2])) {
		t.Fatalf("the download has the hash %s, pinned is %s", hash, release[2])
	}
	run(t, "tar", "-xJf", archive, "-C", directory, "--strip-components=1", name+"/cedar")
	return cedarCLI{t: t, program: filepath.Join(directory, "cedar"), directory: directory}
}

// run runs a program that must succeed.
func run(t *testing.T, name string, arguments ...string) {
	t.Helper()
	//nolint:gosec // fixed programs with arguments of this test
	if output, err := exec.CommandContext(t.Context(), name, arguments...).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, output)
	}
}

// ask runs the reference and returns its output and whether it ended well.
func (r cedarCLI) ask(arguments ...string) (string, bool) {
	r.t.Helper()
	//nolint:gosec // the downloaded program with arguments of this test
	output, err := exec.CommandContext(r.t.Context(), r.program, arguments...).CombinedOutput()
	return string(output), err == nil
}

// path returns where a file for the reference lies.
func (r cedarCLI) path(name string) string {
	return filepath.Join(r.directory, name)
}

// file writes a file for the reference and returns its path.
func (r cedarCLI) file(name string, content []byte) string {
	r.t.Helper()
	if err := os.WriteFile(r.path(name), content, 0o600); err != nil {
		r.t.Fatal(err)
	}
	return r.path(name)
}

// json writes a value as a JSON file for the reference.
func (r cedarCLI) json(name string, value any) {
	r.t.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		r.t.Fatal(err)
	}
	r.file(name, text)
}

func TestReferenceAgrees(t *testing.T) {
	cli := newCLI(t)
	sets, text := everything(t)
	combination, err := sets.Apply(sets.Features)
	if err != nil {
		t.Fatal(err)
	}
	cli.file("policies.cedar", text)
	cli.file("schema.cedarschema", schemaText)
	cli.compareChecks(combination.schema)
	product := shipped(t)
	cli.compareExamples(combination, product)
	cli.compareQuestions(combination, product.Entities)
}

// compareChecks lets both check rules that fit the entity model and rules that do not. A rule that can
// never apply is an error for cedar-go and only a warning for the reference, so warnings count.
func (r cedarCLI) compareChecks(schema *Schema) {
	const scope = `(principal, action == Mycelvion::Action::"read", resource is Mycelvion::Target)`
	for _, rule := range []string{
		`permit ` + scope + `;`,
		`permit ` + scope + ` when { resource has owner && resource.owner.state == "active" };`,
		`permit ` + scope + ` when { resource.owner.state == "active" };`,
		`permit ` + scope + ` when { resource.owners == "x" };`,
		`permit ` + scope + ` when { resource.kind == 3 };`,
		`permit ` + scope + ` when { principal in Mycelvion::Group::"g-1" };`,
		`permit ` + scope + ` when { context.amount_cents > 100 };`,
		`permit ` + scope + ` when { context has amount_cents && context.amount_cents > 100 };`,
		`permit ` + scope + ` when { context.area in resource.area };`,
		`permit (principal, action == Mycelvion::Action::"reed", resource);`,
		`permit (principal is Mycelvion::Robot, action, resource);`,
		`permit (principal is Mycelvion::Area, action, resource);`,
		`permit (principal, action == Mycelvion::Action::"policy.read", resource is Mycelvion::Document);`,
		`forbid (principal, action in Mycelvion::Action::"execute", resource) unless { context.autonomy == "person" };`,
		`forbid (principal, action, resource) when { [] == [] };`,
	} {
		_, err := schema.ReadRules("a", Area, []byte(`@id("a.b") @reason("test") `+rule))
		output, fits := r.ask("validate", "--deny-warnings", "--schema", r.path("schema.cedarschema"),
			"--policies", r.file("rule.cedar", []byte(rule)))
		if fits != (err == nil) {
			r.t.Errorf("%s\ncedar-go: %v\nthe reference: %s", rule, err, output)
		}
	}
}

// compareExamples lets both decide the examples of the contract, with exactly the same rules.
func (r cedarCLI) compareExamples(combination *Combination, product *Shipped) {
	r.json("entities.json", product.Entities)
	for _, example := range product.Examples {
		asked := question(r.t, product, example.Name)
		r.json("context.json", asked.Context)
		output, _ := r.ask("authorize", "--verbose", "--schema", r.path("schema.cedarschema"),
			"--policies", r.path("policies.cedar"), "--entities", r.path("entities.json"),
			"--principal", asked.Principal.String(), "--action", asked.Action.String(),
			"--resource", asked.Resource.String(), "--context", r.path("context.json"))
		result := combination.Evaluate(asked, product.Entities)
		if allowed, rules := answer(output); allowed != result.Allowed || !slices.Equal(rules, result.Rules) {
			r.t.Errorf("%s: %+v, the reference says:\n%s", example.Name, result, output)
		}
	}
}

// compareQuestions lets both answer many made-up questions: decision, rules and errors.
func (r cedarCLI) compareQuestions(combination *Combination, entities cedar.EntityMap) {
	r.json("everything.json", withGroups(combination.schema, entities))
	tests := make([]referenceTest, questions)
	maker := newMaker(combination.schema, entities)
	for index := range tests {
		tests[index] = expect(combination, maker.question(), entities)
		tests[index].Name = fmt.Sprintf("question %d: %+v", index, tests[index].Request)
	}
	r.json("tests.json", tests)
	output, agreed := r.ask("run-tests", "--policies", r.path("policies.cedar"), "--tests", r.path("tests.json"))
	if !agreed {
		r.t.Errorf("differences:\n%s", differences(output))
	}
}

// answer reads decision and rules from the output of authorize --verbose.
func answer(output string) (bool, []string) {
	rules := []string{}
	allowed := false
	for line := range strings.Lines(output) {
		line = strings.TrimRight(line, "\n")
		allowed = allowed || line == "ALLOW"
		if rule, found := strings.CutPrefix(line, "  "); found {
			rules = append(rules, rule)
		}
	}
	slices.Sort(rules)
	return allowed, rules
}

// referenceTest is a question with the answer of cedar-go, in the format of cedar run-tests.
type referenceTest struct {
	Name    string `json:"name"`
	Request struct {
		Principal string       `json:"principal"`
		Action    string       `json:"action"`
		Resource  string       `json:"resource"`
		Context   cedar.Record `json:"context"`
	} `json:"request"`
	// Entities is the file with the entities of all questions.
	Entities string   `json:"entities"`
	Decision string   `json:"decision"`
	Reason   []string `json:"reason"`
	Errors   int      `json:"num_errors"`
}

// expect asks cedar-go and returns the test that the reference has to pass.
func expect(combination *Combination, question cedar.Request, entities cedar.EntityMap) referenceTest {
	seen := &view{schema: combination.schema, entities: entities}
	decision, diagnostic := cedar.Authorize(combination.rules, seen, question)
	test := referenceTest{
		Entities: "everything.json", Decision: decision.String(), Reason: []string{}, Errors: len(diagnostic.Errors),
	}
	test.Request.Principal, test.Request.Action = question.Principal.String(), question.Action.String()
	test.Request.Resource, test.Request.Context = question.Resource.String(), question.Context
	for _, reason := range diagnostic.Reasons {
		test.Reason = append(test.Reason, string(reason.PolicyID))
	}
	return test
}

// withGroups adds the actions with their groups: without the schema, which would make the reference
// check all rules again for every question, it does not know them.
func withGroups(schema *Schema, entities cedar.EntityMap) cedar.EntityMap {
	all := entities.Clone()
	for uid, action := range schema.model.Actions {
		all[uid] = action.Entity
	}
	return all
}

// differences returns the failed tests from the output of run-tests, at most twenty.
func differences(output string) string {
	var failed []string
	for line := range strings.Lines(output) {
		if !strings.HasSuffix(strings.TrimSpace(line), "... ok") {
			failed = append(failed, line)
		}
	}
	return strings.Join(failed[:min(len(failed), 20)], "")
}
