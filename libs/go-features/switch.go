// How a component asks: whether something is on, or whether a call may go on.

package features

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// refusal is the reason with which a component refuses what is off.
const refusal = "forbidden.feature_off"

// Switch is one question about features. A component asks for it when it starts and keeps it.
type Switch struct {
	follower *Follower
	anyOf    []string
}

// Switch returns the question whether at least one of the features is on. A feature that is not in the
// shipped catalogue, or that only other components enforce, is a mistake in the caller: K18 would never
// say that it is on. The error has to end the start of the unit.
func (f *Follower) Switch(anyOf ...string) (*Switch, error) {
	if len(anyOf) == 0 {
		return nil, errors.New("a question about no feature")
	}
	for _, feature := range anyOf {
		if !slices.Contains(f.enforced, feature) {
			return nil, fmt.Errorf("%.80q is no feature of the catalogue that %s enforces", feature, f.component)
		}
	}
	return &Switch{follower: f, anyOf: anyOf}, nil
}

// On reports whether one of the features is on in an area now.
func (s *Switch) On(area wire.Area) bool {
	state, _ := s.follower.State()
	return slices.ContainsFunc(s.anyOf, func(feature string) bool { return state.On(feature, area) })
}

// Guard refuses calls that need a feature.
type Guard struct {
	*Switch

	errors *problem.Catalogue
}

// Guard returns a guard for calls that need at least one of the features. The error catalogue of the
// component must have forbidden.feature_off; a component that says it in another way uses Switch.
func (f *Follower) Guard(anyOf ...string) (*Guard, error) {
	asked, err := f.Switch(anyOf...)
	if err != nil {
		return nil, err
	}
	if _, known := f.errors.Entry(refusal); !known {
		return nil, fmt.Errorf("the error catalogue of %s has no %s", f.component, refusal)
	}
	return &Guard{asked, f.errors}, nil
}

// Check returns an error when none of the features is on in an area. The caller of the unit learns that
// this is not offered; the log says which feature is off and, if that is so, why its state is unknown.
func (g *Guard) Check(area wire.Area) error {
	if g.On(area) {
		return nil
	}
	cause := fmt.Errorf("off in area %q: %s", area, strings.Join(g.anyOf, ", "))
	if fault := g.follower.fault(); fault != nil {
		cause = fmt.Errorf("%w; %w", cause, fault)
	}
	return g.errors.New(refusal, problem.WithCause(cause))
}
