// The checks of a policy set (K03 LLD 5.2): its rules fit the entity model and its tier, its own tests
// give the expected answers, and what the baseline forbids stays forbidden.

package lifecycle

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/cedar-policy/cedar-go"

	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

const (
	// maxFlaws is how many findings the proposer gets at once.
	maxFlaws = 50
	// maxFlaw is the length of one finding; some have the text of a policy in them.
	maxFlaw = 500
)

// Flaws are everything that is wrong with a policy set. They are for the proposer: nobody else learns
// why a question is denied.
type Flaws []string

// Error implements error.
func (f Flaws) Error() string {
	return strings.Join(f, "\n")
}

// add adds the findings of an error, one per line, as far as there is room.
func (f *Flaws) add(err error) {
	if err == nil {
		return
	}
	for line := range strings.SplitSeq(err.Error(), "\n") {
		if len(*f) == maxFlaws {
			return
		}
		*f = append(*f, strings.ToValidUTF8(line[:min(len(line), maxFlaw)], ""))
	}
}

// Checker checks policy sets against what the product release brings.
type Checker struct {
	shipped   *policy.Shipped
	forbidden []policy.Example
}

// NewChecker returns a checker.
func NewChecker(shipped *policy.Shipped) (*Checker, error) {
	forbidden, err := shipped.Forbidden()
	if err != nil {
		return nil, fmt.Errorf("examples of the baseline: %w", err)
	}
	return &Checker{shipped: shipped, forbidden: forbidden}, nil
}

// Read reads the rules of a version. The error is about the rules, not about the store.
func (c *Checker) Read(version Version) (*policy.Set, error) {
	rules, err := c.shipped.Schema.ReadRules(version.Set, policy.Area, []byte(version.Policies))
	if err != nil {
		return nil, err
	}
	return &policy.Set{
		Name: version.Set, Tier: policy.Area, Version: version.Number, Hash: version.Hash, Disabled: version.Disabled,
		Rules: rules,
	}, nil
}

// Check returns the flaws that a version would bring into its area, or nil. The others are the versions
// in force there, and features says which operator features are on.
func (c *Checker) Check(version Version, others []Version, features func(string) bool) error {
	var flaws Flaws
	first, _, _ := strings.Cut(version.Set, ".")
	if first == string(policy.Baseline) || first == string(policy.Default) {
		flaws = append(flaws, "the name "+first+" belongs to the shipped sets")
	}
	for _, id := range version.Disabled {
		if !slices.ContainsFunc(c.shipped.Default.Rules, func(rule policy.Rule) bool { return rule.ID == id }) {
			flaws = append(flaws, id+" is no rule of the default tier")
		}
	}
	entities, err := c.entities(version.Content)
	flaws.add(err)
	set, err := c.Read(version)
	flaws.add(err)
	if len(flaws) > 0 {
		return flaws
	}
	area := []*policy.Set{set}
	for _, other := range others {
		if other.Set == version.Set {
			continue
		}
		read, err := c.Read(other)
		if err != nil {
			return fmt.Errorf("version %d of %s is in force and cannot be read: %w", other.Number, other.Set, err)
		}
		area = append(area, read)
	}
	combined, err := c.shipped.Combine(area, features)
	if err != nil {
		return Flaws{err.Error()}
	}
	for _, example := range version.Tests {
		flaws.add(combined.Check(example, entities))
	}
	for _, example := range c.forbidden {
		flaws.add(combined.Check(example, c.shipped.Entities))
	}
	if len(flaws) > 0 {
		return flaws
	}
	return nil
}

// entities returns the entities for the tests of a set: the shipped ones and its own. A set cannot
// give a shipped one other attributes, because a reader of the tests would not expect it.
func (c *Checker) entities(content Content) (cedar.EntityMap, error) {
	all := c.shipped.Entities.Clone()
	if len(content.Entities) == 0 {
		return all, nil
	}
	text, err := json.Marshal(content.Entities)
	if err != nil {
		return nil, err
	}
	own, err := c.shipped.Schema.ReadEntities(text)
	if err != nil {
		return nil, err
	}
	if len(own) < len(content.Entities) {
		return nil, fmt.Errorf("%d entities have the ID of another one", len(content.Entities)-len(own))
	}
	for uid, entity := range own {
		if _, taken := all[uid]; taken {
			return nil, fmt.Errorf("entity %s is one of the shipped examples", uid)
		}
		all[uid] = entity
	}
	return all, nil
}
