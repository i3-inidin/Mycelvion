// The sets of an area, and what applies of them: a rule can belong to a feature that the operator switches
// on and off (ADR-0028, K03 LLD 5.1).

package policy

import (
	"slices"
	"strings"
	"sync"

	"github.com/cedar-policy/cedar-go"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Switches knows the operator features.
type Switches interface {
	// On returns those that are on in an area. A feature whose state is unknown is off (I-23).
	On(area wire.Area) []string
}

// Sets are those of an area: the shipped ones and its own. They never change, so any number of questions
// can use them at the same time.
type Sets struct {
	// Name changes only with the sets, whatever features are on.
	Name string
	// Features are those that rules of the sets belong to, in alphabetical order.
	Features []string

	shipped *Shipped
	own     []*Set

	mu sync.RWMutex
	// applied has the rules for every choice of features that was on so far, by their names.
	applied map[string]*Combination
}

// With puts the sets of an area on top of the shipped ones. An error is about the sets: it does not
// depend on the features that are on.
func (s *Shipped) With(own ...*Set) (*Sets, error) {
	made := &Sets{shipped: s, own: own, applied: map[string]*Combination{}}
	for _, set := range made.all() {
		for _, rule := range set.Rules {
			if rule.Feature != "" {
				made.Features = append(made.Features, rule.Feature)
			}
		}
	}
	slices.Sort(made.Features)
	made.Features = slices.Compact(made.Features)
	// No other choice of features has more rules.
	everything, err := made.Apply(made.Features)
	if err != nil {
		return nil, err
	}
	made.Name = everything.Version
	return made, nil
}

// all returns the shipped sets and those of the area.
func (s *Sets) all() []*Set {
	return append([]*Set{s.shipped.Baseline, s.shipped.Default}, s.own...)
}

// Apply returns the rules that apply while these features are on, and all others are off.
func (s *Sets) Apply(on []string) (*Combination, error) {
	used := slices.DeleteFunc(slices.Clone(s.Features), func(feature string) bool {
		return !slices.Contains(on, feature)
	})
	choice := strings.Join(used, " ")
	s.mu.RLock()
	known := s.applied[choice]
	s.mu.RUnlock()
	if known != nil {
		return known, nil
	}
	made, err := s.combine(used)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.applied[choice] = made
	return made, nil
}

// Check asks an example, while the features are on that it names, and returns an error when the rules
// answer differently, or when one of them cannot be evaluated.
func (s *Sets) Check(example Example, entities cedar.EntityGetter) error {
	rules, err := s.Apply(example.Features)
	if err != nil {
		return err
	}
	return rules.Check(example, entities)
}
