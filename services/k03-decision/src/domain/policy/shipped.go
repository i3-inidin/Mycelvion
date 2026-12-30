// What the product release brings: the entity model and the two sets every area starts with. They are
// part of the program, so the signature of the release covers them (K03 LLD 5.1).

package policy

import (
	_ "embed"
	"fmt"
	"regexp"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

var (
	//go:embed generated/k03-policy.cedarschema
	schemaText []byte
	//go:embed generated/baseline.cedar
	baselineText []byte
	//go:embed generated/default.cedar
	defaultText []byte
)

// versionLine finds the version in the header of a shipped set.
var versionLine = regexp.MustCompile(`(?m)^//.*\bVersion: ([1-9][0-9]*)\.`)

// Shipped holds the entity model and the sets of the product release.
type Shipped struct {
	Schema   *Schema
	Baseline *Set
	Default  *Set
}

// ReadShipped reads and checks what is built into the program.
func ReadShipped() (*Shipped, error) {
	schema, err := ReadSchema(schemaText)
	if err != nil {
		return nil, err
	}
	baseline, err := schema.readShipped(Baseline, baselineText)
	if err != nil {
		return nil, err
	}
	standard, err := schema.readShipped(Default, defaultText)
	if err != nil {
		return nil, err
	}
	return &Shipped{Schema: schema, Baseline: baseline, Default: standard}, nil
}

// readShipped reads the set of a tier. It has the name of its tier.
func (s *Schema) readShipped(tier Tier, text []byte) (*Set, error) {
	found := versionLine.FindSubmatch(text)
	if found == nil {
		return nil, fmt.Errorf("policy set %s has no version", tier)
	}
	version, err := strconv.Atoi(string(found[1]))
	if err != nil {
		return nil, fmt.Errorf("policy set %s: %w", tier, err)
	}
	rules, err := s.ReadRules(string(tier), tier, text)
	if err != nil {
		return nil, fmt.Errorf("policy set %s: %w", tier, err)
	}
	return &Set{Name: string(tier), Tier: tier, Version: version, Hash: wire.SHA256(text), Rules: rules}, nil
}
