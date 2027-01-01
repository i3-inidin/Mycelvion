// One module in Rego: what it may do, and how it is asked. The packages of OPA for parsing and evaluation
// are used directly, because its convenient one brings much more into the program (ADR-0041).

package rulebook

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/storage/inmem"
	"github.com/open-policy-agent/opa/v1/topdown"
	"github.com/open-policy-agent/opa/v1/types"
)

const (
	// timeLimit is how long a module may take for one action.
	timeLimit = 250 * time.Millisecond
	// fileName stands for the module in OPA; authors never see it.
	fileName = "rule.rego"
)

// ErrTooLong means that a module has not answered within its time.
var ErrTooLong = fmt.Errorf("the module takes longer than %s", timeLimit)

//go:embed generated/k11.rulebook.v1.json
var published []byte

// operators are the functions behind the operators of the language. The others that a module may call
// are in the contract.
var operators = []string{
	"and", "assign", "div", "eq", "equal", "gt", "gte", "internal.member_2", "internal.member_3", "lt", "lte",
	"minus", "mul", "neq", "or", "plus", "rem",
}

// ofTheAction are the members of the input that belong to the action itself. A prohibition sees no
// other, because the executor and the guardians know no other.
var ofTheAction = []string{"action", "facts", "mode", "parameters", "target"}

var (
	// home is where every module lives.
	home = ast.MustParseRef("data.rule")
	// nothing is the store of the evaluator. It stays empty: a rule reads only its input.
	nothing = inmem.New()
)

// language is what modules can use.
type language struct {
	capabilities *ast.Capabilities
	// action describes the input of a prohibition, and all that of the other types.
	action, all *ast.SchemaSet
}

// allowed reads the language from the contract. A contract that cannot be read is a fault of the build
// and ends the program.
var allowed = sync.OnceValue(func() language {
	var schemas struct {
		Schemas struct {
			Definitions map[string]any `json:"$defs"`
		} `json:"schemas"`
	}
	if err := json.Unmarshal(published, &schemas); err != nil {
		panic(err)
	}
	definitions := schemas.Schemas.Definitions
	properties := definitions["k11-rulebook.RuleInput"].(map[string]any)["properties"].(map[string]any)
	few := make(map[string]any, len(ofTheAction))
	for _, name := range ofTheAction {
		few[name] = properties[name]
	}
	describe := func(members map[string]any) *ast.SchemaSet {
		set := ast.NewSchemaSet()
		set.Put(ast.SchemaRootRef, map[string]any{"type": "object", "properties": members, "$defs": definitions})
		return set
	}
	capabilities := ast.CapabilitiesForThisVersion(ast.CapabilitiesRegoVersion(ast.RegoV1))
	known := append(functions(), operators...)
	capabilities.Builtins = slices.DeleteFunc(capabilities.Builtins, func(each *ast.Builtin) bool {
		return !slices.Contains(known, each.Name)
	})
	capabilities.AllowNet = []string{} // nil would allow every address
	return language{capabilities: capabilities, action: describe(few), all: describe(properties)}
})

// functions returns the functions a module may call, as the contract lists them.
func functions() []string {
	var contract struct {
		Schemas struct {
			Definitions struct {
				Content struct {
					Properties struct {
						Rego struct {
							Functions []string `json:"x-mycelvion-functions"`
						} `json:"rego"`
					} `json:"properties"`
				} `json:"k11-rulebook.RuleContent"`
			} `json:"$defs"`
		} `json:"schemas"`
	}
	if err := json.Unmarshal(published, &contract); err != nil {
		panic(err)
	}
	return contract.Schemas.Definitions.Content.Properties.Rego.Functions
}

// module is a module that does no more than its type allows.
type module struct {
	compiler *ast.Compiler
	// question is true when the rule speaks.
	question ast.Body
	// reads are the members the module can look at, among those that can be missing.
	reads []Member
}

// compileModule reads a module. Its error is for the author.
func compileModule(kind Type, text string) (*module, error) {
	parsed, err := ast.ParseModuleWithOpts(fileName, text, ast.ParserOptions{
		RegoVersion: ast.RegoV1, Capabilities: allowed().capabilities,
	})
	if err != nil {
		return nil, err
	}
	if !parsed.Package.Path.Equal(home) {
		return nil, errors.New("the package has to be rule")
	}
	seen := allowed().all
	if kind == Prohibition {
		seen = allowed().action
	}
	compiler := ast.NewCompiler().
		WithCapabilities(allowed().capabilities).
		WithDefaultRegoVersion(ast.RegoV1).
		WithSchemas(seen).
		WithStrict(true)
	if compiler.Compile(map[string]*ast.Module{fileName: parsed}); compiler.Failed() {
		return nil, compiler.Errors
	}
	if err := keepsTo(kind, parsed, compiler); err != nil {
		return nil, err
	}
	speaks := ast.MustParseBody(home.String() + "." + answers[kind] + " = true")
	question, err := compiler.QueryCompiler().Compile(speaks)
	if err != nil {
		return nil, err
	}
	made := &module{compiler: compiler, question: question}
	for _, member := range members {
		if kind != Prohibition && mayRead(parsed, member) { // a prohibition sees none of them
			made.reads = append(made.reads, member)
		}
	}
	return made, nil
}

// mayRead reports whether a module can read a member of the input. A module that takes the whole input, or a
// member whose name is not fixed, can read every one.
func mayRead(parsed *ast.Module, member Member) bool {
	var found bool
	var visitor *ast.GenericVisitor
	visitor = ast.NewGenericVisitor(func(node any) bool {
		switch read := node.(type) {
		case *ast.Head:
			// The visitor leaves out the name of a rule, and the name can have parts that are worked out.
			visitor.Walk(read.Reference)
		case ast.Var:
			found = found || read.Equal(ast.InputRootDocument.Value)
		case ast.Ref:
			if !read[0].Equal(ast.InputRootDocument) {
				return false
			}
			if len(read) == 1 {
				found = true
				return true
			}
			name, fixed := read[1].Value.(ast.String)
			found = found || !fixed || string(name) == string(member)
			for _, part := range read[1:] {
				visitor.Walk(part)
			}
			return true
		}
		return false
	})
	visitor.Walk(parsed)
	return found
}

// keepsTo returns an error when a module defines something else than its type does, or reads something
// else than the input.
func keepsTo(kind Type, parsed *ast.Module, compiler *ast.Compiler) error {
	answer := answers[kind]
	for _, rule := range parsed.Rules {
		name, _ := rule.Head.Ref()[0].Value.(ast.Var)
		for _, other := range answers {
			if string(name) == other && other != answer {
				return fmt.Errorf("line %d: a rule of the type %s does not define %s", rule.Loc().Row, kind, other)
			}
		}
	}
	defined := compiler.TypeEnv.GetByRef(home.Append(ast.StringTerm(answer)))
	if defined == nil || types.Compare(defined, types.B) != 0 {
		return fmt.Errorf("the module has to define %s, and it has to be true or false", answer)
	}
	var foreign error
	ast.WalkRefs(compiler.Modules[fileName], func(ref ast.Ref) bool {
		if ref[0].Equal(ast.DefaultRootDocument) && !ref.HasPrefix(home) {
			foreign = errors.New("a module reads nothing but the input")
		}
		return foreign != nil
	})
	return foreign
}

// speaks asks the module about an input. An error means that it has no answer: it failed or took too
// long, or nobody waits any more, which is the error of the context.
func (m *module) speaks(ctx context.Context, input *ast.Term) (bool, error) {
	limited, done := context.WithTimeout(ctx, timeLimit)
	defer done()
	cancel := topdown.NewCancel()
	stop := context.AfterFunc(limited, cancel.Cancel)
	defer stop()
	transaction, err := nothing.NewTransaction(limited)
	if err != nil {
		return false, err
	}
	defer nothing.Abort(ctx, transaction)
	found, err := topdown.NewQuery(m.question).
		WithCompiler(m.compiler).
		WithStore(nothing).
		WithTransaction(transaction).
		WithInput(input).
		WithCancel(cancel).
		WithStrictBuiltinErrors(true). // a function that fails would otherwise only make the rule silent
		Run(limited)
	switch {
	case ctx.Err() != nil:
		return false, ctx.Err()
	case topdown.IsCancel(err):
		return false, ErrTooLong
	case err != nil:
		return false, err
	}
	return len(found) > 0, nil
}

// readInput turns the JSON form of an input into what modules are asked about.
func readInput(text []byte) (*ast.Term, error) {
	value, err := ast.ValueFromReader(bytes.NewReader(text))
	if err != nil {
		return nil, fmt.Errorf("input of a rule: %w", err)
	}
	return ast.NewTerm(value), nil
}
