// The catalogue of action types (K11 LLD 2): what a type wants, what it reaches and what it costs.

package actiontype

import (
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
)

//go:embed generated/k11.action-types.v1.json
var product []byte

// theTarget is the only source a derived member can have: the target of the declaration.
const theTarget = "target"

// Type is one type of action.
type Type struct {
	// Name is the action in a declaration and, for a type of the product, in the policies of K03.
	Name string
	// Mode is write, change or delete (ADR-0022).
	Mode string
	// ToolClass is the class of the tools the type is meant for (K11 LLD 2.1). What a tool really proves is
	// in its manifest.
	ToolClass string
	// Lifetime is the longest life of an action token for it.
	Lifetime time.Duration

	content    []string
	recipients []string
	amount     string
	// place is the parameter that names a place at the tool, which the adapter compares with the target.
	place   string
	derived map[string]string
	limits  map[string]quantity
	shape   *shape
	schema  *contract.Contract
}

// quantity is what an action adds to a limit of K16: a number, or the member that holds it.
type quantity struct {
	number int64
	member string
}

// UnmarshalJSON reads either form.
func (q *quantity) UnmarshalJSON(text []byte) error {
	if jsontext.Value(text).Kind() == '"' {
		return json.Unmarshal(text, &q.member)
	}
	return json.Unmarshal(text, &q.number)
}

// Catalogue holds action types by name.
type Catalogue struct {
	types map[string]*Type
}

// Product returns the action types that come with Mycelvion. A catalogue that cannot be used is a
// fault of the build and ends the program.
func Product() *Catalogue {
	loaded, err := Load(product)
	if err != nil {
		panic(err)
	}
	return loaded
}

// Type returns an action type by its name.
func (c *Catalogue) Type(name string) (*Type, bool) {
	found, ok := c.types[name]
	return found, ok
}

// entry is one type as the catalogue writes it.
type entry struct {
	Mode       string              `json:"mode"`
	ToolClass  string              `json:"tool_class"`
	Lifetime   int                 `json:"token_lifetime_s"`
	Content    []string            `json:"content"`
	Recipients []string            `json:"recipients"`
	Amount     string              `json:"amount"`
	Place      string              `json:"place"`
	Derived    map[string]string   `json:"derived"`
	Limits     map[string]quantity `json:"limits"`
	Parameters jsontext.Value      `json:"parameters"`
}

// Load reads a catalogue in its generated form and compiles the schemas of its types.
func Load(generated []byte) (*Catalogue, error) {
	var parsed struct {
		Content struct {
			Addresses jsontext.Value   `json:"addresses"`
			Types     map[string]entry `json:"types"`
		} `json:"content"`
	}
	if err := json.Unmarshal(generated, &parsed); err != nil {
		return nil, fmt.Errorf("read the action types: %w", err)
	}
	loaded := &Catalogue{types: make(map[string]*Type, len(parsed.Content.Types))}
	for name, each := range parsed.Content.Types {
		built, err := each.build(name, parsed.Content.Addresses)
		if err != nil {
			return nil, fmt.Errorf("action type %s: %w", name, err)
		}
		loaded.types[name] = built
	}
	return loaded, nil
}

// build makes a type of its entry.
func (e entry) build(name string, addresses jsontext.Value) (*Type, error) {
	members := &shape{}
	if err := json.Unmarshal(e.Parameters, members); err != nil {
		return nil, fmt.Errorf("read the parameters: %w", err)
	}
	schema, err := compile(e.Parameters, addresses)
	if err != nil {
		return nil, err
	}
	built := &Type{
		Name: name, Mode: e.Mode, ToolClass: e.ToolClass, Lifetime: time.Duration(e.Lifetime) * time.Second,
		content: e.Content, recipients: e.Recipients, amount: e.Amount, place: e.Place, derived: e.Derived,
		limits: e.Limits, shape: members, schema: schema,
	}
	return built, built.consistent()
}

// compile prepares the schema of the parameters. It becomes a contract with one document, so that
// parameters are read and checked like everything else that reaches this component.
func compile(parameters, addresses jsontext.Value) (*contract.Contract, error) {
	const name = "parameters"
	document, err := json.Marshal(map[string]any{
		"contract": name,
		"schema":   name,
		"schemas":  map[string]any{"addresses": addresses, "$defs": map[string]any{name: parameters}},
	})
	if err != nil {
		return nil, fmt.Errorf("write the schema: %w", err)
	}
	return contract.Load(document)
}

// consistent checks that everything the entry says about members is about members that exist. A
// misspelt name would otherwise keep a text from the detectors or an amount from its limit. And it
// checks that K16 has something to count, because an action without a reservation gets no token.
func (t *Type) consistent() error {
	if len(t.limits) == 0 {
		return errors.New("no limit counts it")
	}
	for _, member := range slices.Concat(t.content, t.recipients) {
		if t.shape.Properties[member] == nil {
			return fmt.Errorf("there is no member %q", member)
		}
	}
	counted := []string{}
	if t.amount != "" {
		counted = append(counted, t.amount)
	}
	for _, each := range t.limits {
		if each.member != "" {
			counted = append(counted, each.member)
		}
	}
	for _, member := range counted {
		// A member that can be missing or is no number would count as nothing.
		found := t.shape.Properties[member]
		if found == nil || found.Type != "integer" || !slices.Contains(t.shape.Required, member) {
			return fmt.Errorf("the member %q counts and is no integer that has to be there", member)
		}
	}
	for member, source := range t.derived {
		if t.shape.Properties[member] == nil || source != theTarget {
			return fmt.Errorf("the member %q cannot be derived from %q", member, source)
		}
	}
	return t.hasPlace()
}

// hasPlace checks that the place, if the type has one, is a text that is always there. Nobody could compare
// anything else with the target of the action.
func (t *Type) hasPlace() error {
	if t.place == "" {
		return nil
	}
	found := t.shape.Properties[t.place]
	if found == nil || found.Type != "string" || !slices.Contains(t.shape.Required, t.place) {
		return fmt.Errorf("the place %q is no text that has to be there", t.place)
	}
	return nil
}
