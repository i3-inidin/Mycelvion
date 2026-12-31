// The checks of a policy set (K03 LLD 5.2): its rules fit the entity model and its tier, they belong only
// to features that K03 enforces, its own tests give the expected answers, and what the baseline forbids
// stays forbidden.

package lifecycle

import (
	"encoding/json/v2"
	"errors"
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
	shipped *policy.Shipped
	// features are the operator features that K03 enforces.
	features  []string
	forbidden []policy.Example
}

// NewChecker returns a checker that lets rules belong to these operator features (ADR-0028).
func NewChecker(shipped *policy.Shipped, features []string) (*Checker, error) {
	forbidden, err := shipped.Forbidden()
	if err != nil {
		return nil, fmt.Errorf("examples of the baseline: %w", err)
	}
	return &Checker{shipped: shipped, features: features, forbidden: forbidden}, nil
}

// With returns the sets of an area in which these versions are in force.
func (c *Checker) With(versions []Version) (*policy.Sets, error) {
	own, err := c.readKept(versions)
	if err != nil {
		return nil, err
	}
	return c.shipped.With(own...)
}

// readKept reads versions that come from the store. They have passed their checks, so an error is not
// about what somebody proposes.
func (c *Checker) readKept(versions []Version) ([]*policy.Set, error) {
	sets := make([]*policy.Set, 0, len(versions))
	for _, version := range versions {
		if err := version.Intact(); err != nil {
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

// Check returns the sets of an area with a version in force, or the Flaws the version would bring. The
// others are the versions in force there now.
func (c *Checker) Check(version Version, others []Version) (*policy.Sets, error) {
	flaws := c.misnamed(version)
	entities, err := c.entities(version.Content)
	flaws.add(err)
	set, err := c.read(version)
	flaws.add(err)
	if err == nil {
		flaws.add(c.enforced(set, version.Tests))
		flaws.add(c.overruled(set))
	}
	if len(flaws) > 0 {
		return nil, flaws
	}
	area, err := c.readKept(without(others, version.Set))
	if err != nil {
		return nil, err
	}
	sets, err := c.shipped.With(append(area, set)...)
	if err != nil {
		return nil, Flaws{err.Error()}
	}
	for _, example := range version.Tests {
		flaws.add(sets.Check(example, entities))
	}
	for _, example := range c.forbidden {
		// With every feature on there are the most rules that could permit it.
		example.Features = sets.Features
		flaws.add(sets.Check(example, c.shipped.Entities))
	}
	if len(flaws) > 0 {
		return nil, flaws
	}
	return sets, nil
}

// misnamed returns what is wrong with the names in a proposal: that of the set, and those of the rules it
// disables.
func (c *Checker) misnamed(version Version) Flaws {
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
	return flaws
}

// Overruled returns an error about everything in a version from the store that has no effect, because only the
// shipped rules decide about it. No proposal can have that any more, but older versions can.
func (c *Checker) Overruled(version Version) error {
	set, err := c.read(version)
	if err != nil {
		return err
	}
	if err := c.overruled(set); err != nil {
		return fmt.Errorf("version %d of %s: %w", version.Number, version.Set, err)
	}
	return nil
}

// overruled returns an error about every rule of a set for actions that only the shipped rules decide, and about
// every shipped rule for them that the set disables. Whoever has written it would not notice that it never counts.
func (c *Checker) overruled(set *policy.Set) error {
	var faults []error
	for _, rule := range c.shipped.Default.Rules {
		if actions := rule.Fixed(); len(actions) > 0 && slices.Contains(set.Disabled, rule.ID) {
			faults = append(faults,
				fmt.Errorf("%s cannot be disabled, because it is about %s", rule.ID, strings.Join(actions, ", ")))
		}
	}
	for _, rule := range set.Rules {
		if actions := rule.Fixed(); len(actions) > 0 {
			faults = append(faults,
				fmt.Errorf("%s is about %s, which only the shipped rules decide", rule.ID, strings.Join(actions, ", ")))
		}
	}
	return errors.Join(faults...)
}

// enforced returns an error about every feature that a rule belongs to, or that a test needs, although K03
// does not enforce it. K18 would never say that it is on.
func (c *Checker) enforced(set *policy.Set, tests []policy.Example) error {
	var faults []error
	for _, rule := range set.Rules {
		if rule.Feature != "" && !slices.Contains(c.features, rule.Feature) {
			faults = append(faults,
				fmt.Errorf("%s belongs to %s, which K03 does not enforce", rule.ID, rule.Feature))
		}
	}
	for _, test := range tests {
		for _, feature := range test.Features {
			if !slices.Contains(c.features, feature) {
				faults = append(faults,
					fmt.Errorf("example %q needs %s, which K03 does not enforce", test.Name, feature))
			}
		}
	}
	return errors.Join(faults...)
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
