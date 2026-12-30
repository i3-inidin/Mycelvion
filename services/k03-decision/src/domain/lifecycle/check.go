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

// Checker checks policy sets against what the product release brings. An operator feature counts as
// off, because nothing asks K18 for its state yet (ADR-0028).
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

// Combine returns the rules of an area in which these versions are in force.
func (c *Checker) Combine(versions []Version) (*policy.Combination, error) {
	sets, err := c.readKept(versions)
	if err != nil {
		return nil, err
	}
	return c.shipped.Combine(sets, noFeature)
}

// readKept reads versions that come from the store. They have passed their checks, so an error is not
// about what somebody proposes.
func (c *Checker) readKept(versions []Version) ([]*policy.Set, error) {
	sets := make([]*policy.Set, 0, len(versions))
	for _, version := range versions {
		if err := version.intact(); err != nil {
			return nil, err
		}
		set, err := c.read(version)
		if err != nil {
			return nil, fmt.Errorf("version %d of %s cannot be read: %w", version.Number, version.Set, err)
		}
		sets = append(sets, set)
	}
	return sets, nil
}

// read reads the rules of a version.
func (c *Checker) read(version Version) (*policy.Set, error) {
	rules, err := c.shipped.Schema.ReadRules(version.Set, policy.Area, []byte(version.Policies))
	if err != nil {
		return nil, err
	}
	return &policy.Set{
		Name: version.Set, Tier: policy.Area, Version: version.Number, Hash: version.Hash, Disabled: version.Disabled,
		Rules: rules,
	}, nil
}

// Check returns the rules of an area with a version in force, or the Flaws the version would bring. The
// others are the versions in force there now.
func (c *Checker) Check(version Version, others []Version) (*policy.Combination, error) {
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
	set, err := c.read(version)
	flaws.add(err)
	if len(flaws) > 0 {
		return nil, flaws
	}
	area, err := c.readKept(without(others, version.Set))
	if err != nil {
		return nil, err
	}
	combined, err := c.shipped.Combine(append(area, set), noFeature)
	if err != nil {
		return nil, Flaws{err.Error()}
	}
	for _, example := range version.Tests {
		flaws.add(combined.Check(example, entities))
	}
	for _, example := range c.forbidden {
		flaws.add(combined.Check(example, c.shipped.Entities))
	}
	if len(flaws) > 0 {
		return nil, flaws
	}
	return combined, nil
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

// noFeature says that every operator feature is off.
func noFeature(string) bool {
	return false
}
