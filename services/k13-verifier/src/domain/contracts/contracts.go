// Package contracts checks the lines of a package and what its entries say against the contracts that
// this program was built with. K13 has libs/go-contract for that. The verifier reads the contracts with
// code of its own, so that a fault in one of the two is seen by the other (K13 LLD 5.3).
package contracts

import (
	"bytes"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/auditpackage"
)

// place is the name of a contract while its schemas are prepared.
const place = "contract.json"

// everyone is the writer of types that any component may write.
const everyone = "all"

// ErrUnknown is wrapped by the error about an entry whose type is not in the catalogue, or not in this
// version. A later release can have written such an entry; this program cannot say.
var ErrUnknown = errors.New("not in the catalogue of this program")

var (
	//go:embed generated/k13.audit-package.v1.json
	packageContract []byte
	//go:embed generated/k13.event-types.v1.json
	typesContract []byte
	//go:embed generated/k13.event-types.released.v1.json
	releasedContract []byte
)

// Contracts are ready to check with.
type Contracts struct {
	// Version is that of the catalogue of event types.
	Version string

	line  *jsonschema.Schema
	types map[typeVersion]*entryType
}

// typeVersion is a version of a type. Its number means the same for good, so an entry is checked against the
// version that it names, whichever release has written it (K13 LLD 5.3).
type typeVersion struct {
	name    string
	version int
}

// entryType says who may write a type of entry, and with which fields.
type entryType struct {
	Name    string   `json:"type"`
	Version int      `json:"version"`
	Writers []string `json:"writers"`
	// Exact says that only the units with these very names may write it.
	Exact  bool   `json:"exact"`
	Fields string `json:"fields"`
	// Persons is the name of a schema, or empty when such an entry has no personal parts.
	Persons string `json:"persons"`

	fields *jsonschema.Schema
}

// generated is the form of a contract that tools/contracts/generate.py writes.
type generated struct {
	Version string         `json:"version"`
	Schema  string         `json:"schema"`
	Types   []*entryType   `json:"types"`
	Schemas jsontext.Value `json:"schemas"`
	// Next are versions that this release does not write yet, and Released those that only earlier ones wrote.
	Next     []*entryType `json:"next"`
	Released []*entryType `json:"released"`
}

// Load prepares the contracts of this program.
func Load() (*Contracts, error) {
	lines, compiler, err := read(packageContract)
	if err != nil {
		return nil, err
	}
	line, err := compiler.Compile(place + "#/$defs/" + lines.Schema)
	if err != nil {
		return nil, fmt.Errorf("schema of a line: %w", err)
	}
	loaded := &Contracts{line: line, types: map[typeVersion]*entryType{}}
	if loaded.Version, err = loaded.add(typesContract); err != nil {
		return nil, err
	}
	if _, err = loaded.add(releasedContract); err != nil {
		return nil, err
	}
	return loaded, nil
}

// add prepares the types of a part of the catalogue and returns the version that it names.
func (c *Contracts) add(text []byte) (string, error) {
	part, compiler, err := read(text)
	if err != nil {
		return "", err
	}
	for _, each := range slices.Concat(part.Types, part.Next, part.Released) {
		if each.fields, err = compiler.Compile(place + "#/$defs/" + each.Fields); err != nil {
			return "", fmt.Errorf("schema of %s version %d: %w", each.Name, each.Version, err)
		}
		c.types[typeVersion{each.Name, each.Version}] = each
	}
	return part.Version, nil
}

// read returns a contract and a compiler that knows its schemas.
func read(text []byte) (generated, *jsonschema.Compiler, error) {
	var contract generated
	if err := json.Unmarshal(text, &contract); err != nil {
		return generated{}, nil, fmt.Errorf("read a contract: %w", err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	if contract.Schemas == nil {
		return contract, compiler, nil // the part has no types yet
	}
	schemas, err := jsonschema.UnmarshalJSON(bytes.NewReader(contract.Schemas))
	if err != nil {
		return generated{}, nil, fmt.Errorf("read schemas: %w", err)
	}
	if err := compiler.AddResource(place, schemas); err != nil {
		return generated{}, nil, fmt.Errorf("read schemas: %w", err)
	}
	return contract, compiler, nil
}

// CheckLine checks a line of a package.
func (c *Contracts) CheckLine(text []byte) error {
	return check(c.line, text)
}

// Knows reports whether the catalogue has the type of an entry in the version that the entry names. Of another
// version nobody can say what its fields mean.
func (c *Contracts) Knows(entry auditpackage.Entry) bool {
	return c.types[typeVersion{entry.Type, entry.Version}] != nil
}

// CheckEntry checks that the writer of an entry may write its type, and that it says only what the type
// allows (K13 LLD 5.3, 7).
func (c *Contracts) CheckEntry(entry auditpackage.Entry, installation string) error {
	known := c.types[typeVersion{entry.Type, entry.Version}]
	if known == nil {
		return fmt.Errorf("type %.80s version %d: %w", entry.Type, entry.Version, ErrUnknown)
	}
	writer, ours := strings.CutPrefix(entry.Source, "spiffe://"+installation+"/")
	if !ours || !known.mayWrite(writer) {
		return fmt.Errorf("%.120s may not write %s", entry.Source, entry.Type)
	}
	if err := check(known.fields, entry.Fields); err != nil {
		return fmt.Errorf("fields of %s: %w", entry.Type, err)
	}
	return nil
}

// mayWrite reports whether a unit may write entries of a type. The name of a component stands for all of its
// units except those that people outside the organisation reach, k01-front and k01-voice with its adapters:
// a list names these themselves (interface catalogue 6). In an exact type every name is that of a unit.
func (t *entryType) mayWrite(unit string) bool {
	if t.Exact {
		return slices.Contains(t.Writers, unit)
	}
	component, _, _ := strings.Cut(unit, "-")
	if unit == "k01-front" || unit == "k01-voice" || strings.HasPrefix(unit, "k01-voice-") {
		component = unit
	}
	return slices.Contains(t.Writers, component) || slices.Contains(t.Writers, everyone)
}

// MayHavePersonalParts reports whether an entry can have personal parts. Of a type that this program does
// not know nobody can say that it cannot.
func (c *Contracts) MayHavePersonalParts(entry auditpackage.Entry) bool {
	known := c.types[typeVersion{entry.Type, entry.Version}]
	return known == nil || known.Persons != ""
}

// check checks a JSON text against a schema and names the places that do not match.
func check(schema *jsonschema.Schema, text []byte) error {
	// Two readers could understand a text with a name that is there twice in two ways.
	if !jsontext.Value(text).IsValid() {
		return errors.New("is not valid JSON")
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(text))
	if err != nil {
		return fmt.Errorf("is not valid JSON: %w", err)
	}
	err = schema.Validate(value)
	if invalid, matches := errors.AsType[*jsonschema.ValidationError](err); matches {
		return fmt.Errorf("does not match the contract at %s", strings.Join(places(invalid, nil), ", "))
	}
	return err
}

// places returns where a text does not match, five places at most.
func places(invalid *jsonschema.ValidationError, found []string) []string {
	const enough = 5
	for _, cause := range invalid.Causes {
		found = places(cause, found)
	}
	if at := "/" + strings.Join(invalid.InstanceLocation, "/"); len(invalid.Causes) == 0 &&
		len(found) < enough && !slices.Contains(found, at) {
		found = append(found, at)
	}
	return found
}
