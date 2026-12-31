// The rules that come with the product (K11 LLD 3.2): one file for what a rule is about and its tests,
// and one for its module.

package rulebook

import (
	"context"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

//go:embed shipped
var shipped embed.FS

// Product has the rules of the product in force in every area. No area can have rules of its own yet.
type Product struct {
	Rules []*Rule

	book *Book
}

// NewProduct returns the shipped rules. An error is a fault of the build.
func NewProduct() (*Product, error) {
	rules, err := Shipped()
	if err != nil {
		return nil, err
	}
	book, err := NewBook(rules)
	return &Product{rules, book}, err
}

// InForce returns the rules in force in an area.
func (p *Product) InForce(context.Context, wire.Area) (*Book, error) { return p.book, nil }

// Shipped returns the rules of the product in their newest versions. An error is a fault of the build.
func Shipped() ([]*Rule, error) {
	text, err := shipped.ReadFile("shipped/versions.json")
	if err != nil {
		return nil, err
	}
	// The hash of every version there has been, by the name of the rule. An installation knows a rule by
	// its version, so a rule that changes gets a new line here and never takes the place of an old one.
	var versions map[string][]wire.Hash
	if err := json.Unmarshal(text, &versions); err != nil {
		return nil, fmt.Errorf("versions of the shipped rules: %w", err)
	}
	rules := make([]*Rule, 0, len(versions))
	for _, id := range slices.Sorted(maps.Keys(versions)) {
		rule, err := readShipped(id, len(versions[id]))
		if err != nil {
			return nil, fmt.Errorf("shipped rule %s: %w", id, err)
		}
		if last := versions[id][rule.Version-1]; rule.Hash != last {
			return nil, fmt.Errorf("shipped rule %s has changed without a new version: %s", id, rule.Hash)
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

// readShipped reads one rule from its two files.
func readShipped(id string, version int) (*Rule, error) {
	about, err := shipped.ReadFile("shipped/" + id + ".json")
	if err != nil {
		return nil, err
	}
	module, err := shipped.ReadFile("shipped/" + id + ".rego")
	if err != nil {
		return nil, err
	}
	var content Content
	if err := json.Unmarshal(about, &content, json.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	if content.ID != id || content.Rego != "" || version == 0 {
		return nil, errors.New("its files do not fit together")
	}
	content.Rego = string(module)
	return Compile(content, version)
}
