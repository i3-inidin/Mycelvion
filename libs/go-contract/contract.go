// Package contract makes the contracts in contracts/ executable (I-21, ADR-0042): it finds the
// operation a request is for, says who may call it, and checks requests, answers and events
// against their schemas. It reads the files tools/contracts/generate.py writes from the contracts,
// so nothing here is maintained by hand.
package contract

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// resource is the name under which the schemas of a contract are compiled.
const resource = "contract.json"

// everyone in a consumer list stands for all components.
const everyone = "all"

// Contract is one version of an OpenAPI or AsyncAPI contract, or of the catalogue of evidence types.
type Contract struct {
	// Name is the contract name, e.g. k13.evidence.v1.
	Name    string
	Version string

	consumers  []string
	operations []*Operation
	events     map[string]*Event
	// evidence has the version of each type that this release writes, versions has all of them.
	evidence map[string]*EvidenceType
	versions map[evidenceVersion]*EvidenceType
	schemas  map[string]*jsonschema.Schema
	// document is the schema name of a contract that describes one JSON document, e.g. a token.
	document string
}

// document is the generated form.
type document struct {
	Contract   string          `json:"contract"`
	Version    string          `json:"version"`
	Consumers  []string        `json:"consumers"`
	Operations []*Operation    `json:"operations"`
	Events     []*Event        `json:"events"`
	Types      []*EvidenceType `json:"types"`
	Next       []*EvidenceType `json:"next"`
	Released   []*EvidenceType `json:"released"`
	Schema     string          `json:"schema"`
	Schemas    jsontext.Value  `json:"schemas"`
}

// Load reads a generated contract and compiles its schemas.
func Load(generated []byte) (*Contract, error) {
	var parsed document
	if err := json.Unmarshal(generated, &parsed); err != nil {
		return nil, fmt.Errorf("read contract: %w", err)
	}
	loaded := &Contract{
		Name:       parsed.Contract,
		Version:    parsed.Version,
		consumers:  parsed.Consumers,
		operations: parsed.Operations,
		events:     make(map[string]*Event, len(parsed.Events)),
		evidence:   make(map[string]*EvidenceType, len(parsed.Types)),
		versions:   make(map[evidenceVersion]*EvidenceType, len(parsed.Types)),
		schemas:    map[string]*jsonschema.Schema{},
		document:   parsed.Schema,
	}
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	if parsed.Schemas != nil {
		schemas, err := jsonschema.UnmarshalJSON(bytes.NewReader(parsed.Schemas))
		if err != nil {
			return nil, fmt.Errorf("read schemas of %s: %w", loaded.Name, err)
		}
		if err := compiler.AddResource(resource, schemas); err != nil {
			return nil, fmt.Errorf("add schemas of %s: %w", loaded.Name, err)
		}
	}
	return loaded, loaded.compile(compiler, loaded.connect(parsed))
}

// connect gives every part of the contract its way back to the contract and returns the names of
// the schemas they use.
func (c *Contract) connect(parsed document) []string {
	var names []string
	if c.document != "" {
		names = append(names, c.document)
	}
	for _, operation := range parsed.Operations {
		operation.contract = c
		operation.segments = strings.Split(operation.Path, "/")
		names = append(names, operation.schemaNames()...)
	}
	for _, event := range parsed.Events {
		event.contract = c
		c.events[event.Message] = event
		names = append(names, event.Schema)
	}
	for _, evidence := range parsed.Types {
		c.evidence[evidence.Name] = evidence
	}
	for _, evidence := range slices.Concat(parsed.Types, parsed.Next, parsed.Released) {
		evidence.contract = c
		c.versions[evidenceVersion{evidence.Name, evidence.Version}] = evidence
		names = append(names, evidence.schemaNames()...)
	}
	return names
}

// MustLoad is Load for a contract embedded in the program; a broken one is a build error.
func MustLoad(generated []byte) *Contract {
	loaded, err := Load(generated)
	if err != nil {
		panic(err)
	}
	return loaded
}

// CheckDocument checks a JSON text against a contract that describes one document, such as the
// claims of an access token.
func (c *Contract) CheckDocument(text []byte) error {
	if c.document == "" {
		return fmt.Errorf("%s does not describe a document", c.Name)
	}
	return c.checkJSON("document", c.document, text)
}

// compile prepares the named schemas.
func (c *Contract) compile(compiler *jsonschema.Compiler, names []string) error {
	for _, name := range names {
		if _, done := c.schemas[name]; done {
			continue
		}
		schema, err := compiler.Compile(resource + "#/$defs/" + name)
		if err != nil {
			return fmt.Errorf("compile schema %s of %s: %w", name, c.Name, err)
		}
		c.schemas[name] = schema
	}
	return nil
}

// Component returns the number of the component that provides the contract, e.g. k13.
func (c *Contract) Component() string {
	component, _, _ := strings.Cut(c.Name, ".")
	return component
}

// isOutward reports whether people and systems outside the organisation reach a workload: k01-front,
// k01-voice and the adapters k01-voice-<family>.
func isOutward(workload string) bool {
	return workload == "k01-front" || workload == "k01-voice" || strings.HasPrefix(workload, "k01-voice-")
}

// includes reports whether a list of components contains a workload. A workload such as
// k09-connector-graph is in the list when the list names its component or its group. The name of a
// component never means its outward units, which a list has to name themselves (interface catalogue 6).
func includes(list []string, workload string) bool {
	component, _, _ := strings.Cut(workload, "-")
	if isOutward(workload) {
		component = workload
	}
	return slices.ContainsFunc(list, func(consumer string) bool {
		group := strings.TrimSuffix(consumer, "s")
		return consumer == everyone || consumer == component || consumer == workload ||
			(group != consumer && strings.HasPrefix(workload, group+"-"))
	})
}

// Operations returns all operations in the order of the contract.
func (c *Contract) Operations() []*Operation {
	return c.operations
}

// Derive returns a contract with copies of operations of this one, for a component that takes their
// calls and passes them on. choose gets each copy and says whether the component offers it. It may
// change what is different there, such as the path and who may call; the messages stay the same.
func (c *Contract) Derive(choose func(copied *Operation) bool) *Contract {
	derived := &Contract{Name: c.Name, Version: c.Version, consumers: c.consumers, schemas: c.schemas}
	for _, operation := range c.operations {
		copied := *operation
		if !choose(&copied) {
			continue
		}
		copied.contract, copied.segments = derived, strings.Split(copied.Path, "/")
		derived.operations = append(derived.operations, &copied)
	}
	return derived
}

// Operation returns the operation with an operationId.
func (c *Contract) Operation(id string) (*Operation, bool) {
	for _, operation := range c.operations {
		if operation.ID == id {
			return operation, true
		}
	}
	return nil, false
}

// Event returns the event type with a message name, e.g. k14.halt.changed.v1.
func (c *Contract) Event(message string) (*Event, bool) {
	event, found := c.events[message]
	return event, found
}

// Events returns the names of all event types in alphabetical order.
func (c *Contract) Events() []string {
	names := make([]string, 0, len(c.events))
	for name := range c.events {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Schema returns a schema by its name in the generated file. Checks go through operations and events;
// only tests that make messages of their own (package sample) need the schema itself.
func (c *Contract) Schema(name string) (*jsonschema.Schema, bool) {
	schema, known := c.schemas[name]
	return schema, known
}

// Match returns the operation for a request and the values of its path parameters. A path with a
// fixed segment wins over one with a parameter in the same place.
func (c *Contract) Match(method, path string) (*Operation, map[string]string, bool) {
	segments := strings.Split(path, "/")
	var best *Operation
	var values map[string]string
	for _, operation := range c.operations {
		if operation.Method != method {
			continue
		}
		candidate, matches := operation.match(segments)
		if matches && (best == nil || len(candidate) < len(values)) {
			best, values = operation, candidate
		}
	}
	return best, values, best != nil
}
