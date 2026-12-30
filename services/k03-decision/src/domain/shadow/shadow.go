// Package shadow keeps the versions in shadow mode in memory and counts what they would change (K03 LLD
// 5.2). Nothing of this has an effect on an answer, so the instances of the unit do not have to agree
// about it: each one looks for itself and adds its numbers to the report.
package shadow

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

const (
	// pause is the time between two looks at the store.
	pause = 5 * time.Second
	// limit is the time for one look.
	limit = 10 * time.Second
)

// Store has the versions in shadow mode and the reports about them.
type Store interface {
	// InShadow returns the versions in shadow mode in all areas with their content.
	InShadow(ctx context.Context) ([]lifecycle.Version, error)
	// Active returns the versions in force in an area with their content.
	Active(ctx context.Context, area wire.Area) ([]lifecycle.Version, error)
	// Count adds to the report about a version.
	Count(ctx context.Context, set string, number int, comparison decision.Comparison) error
}

// Versions are those in shadow mode. They implement decision.Shadows.
type Versions struct {
	store    Store
	checker  *lifecycle.Checker
	switches policy.Switches
	// looking lets one look at the store end before the next one begins.
	looking sync.Mutex

	mu    sync.RWMutex
	areas map[wire.Area][]*version
	// failure is why the last look did not succeed.
	failure error
}

// version is one of them. It implements decision.Shadow.
type version struct {
	set    string
	number int
	rules  *policy.Combination
	// beside is the name of the rules in force that the rules differ from only in this version, and made
	// the hashes of all sets behind both, with the operator features that are on.
	beside, made string

	mu      sync.Mutex
	counted decision.Comparison
}

// NewVersions returns no versions; Run looks for them.
func NewVersions(store Store, checker *lifecycle.Checker, switches policy.Switches) *Versions {
	return &Versions{store: store, checker: checker, switches: switches}
}

// Run looks at the store every few seconds until the unit ends.
func (v *Versions) Run(ctx context.Context) error {
	for {
		err := v.look(ctx)
		if ctx.Err() != nil {
			return nil
		}
		v.mu.Lock()
		v.failure = err
		v.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pause):
		}
	}
}

// Finish writes down what was counted after the last look of Run.
func (v *Versions) Finish(ctx context.Context) error {
	v.looking.Lock()
	defer v.looking.Unlock()
	return v.report(ctx)
}

// Failure returns why the versions in shadow mode or their reports are not complete, or nil.
func (v *Versions) Failure() error {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.failure
}

// Beside implements decision.Shadows. After a change of the rules in force, also by an operator feature,
// there is nothing to compare until the next look.
func (v *Versions) Beside(area wire.Area, inForce string) []decision.Shadow {
	v.mu.RLock()
	defer v.mu.RUnlock()
	var found []decision.Shadow
	for _, each := range v.areas[area] {
		if each.beside == inForce {
			found = append(found, each)
		}
	}
	return found
}

// look writes down what was counted and takes over the versions that are in shadow mode now.
func (v *Versions) look(ctx context.Context) error {
	v.looking.Lock()
	defer v.looking.Unlock()
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if err := v.report(ctx); err != nil {
		return err
	}
	candidates, err := v.store.InShadow(ctx)
	if err != nil {
		return err
	}
	areas := map[wire.Area][]*version{}
	var failures []error
	for _, candidate := range candidates {
		made, err := v.load(ctx, candidate)
		if err != nil {
			err = fmt.Errorf("compare version %d of %s: %w", candidate.Number, candidate.Set, err)
			failures = append(failures, err)
			continue
		}
		areas[candidate.Area] = append(areas[candidate.Area], made)
	}
	v.mu.Lock()
	v.areas = areas
	v.mu.Unlock()
	return errors.Join(failures...)
}

// report writes down what was counted. What cannot be written waits for the next look.
func (v *Versions) report(ctx context.Context) error {
	for _, area := range v.areas {
		for _, each := range area {
			counted := each.take()
			if counted.Compared+counted.Skipped == 0 {
				continue
			}
			if err := v.store.Count(ctx, each.set, each.number, counted); err != nil {
				each.Count(counted)
				return err
			}
		}
	}
	return nil
}

// load returns a version with its rules. It is the known one unless a set of the area or a feature has
// changed.
func (v *Versions) load(ctx context.Context, candidate lifecycle.Version) (*version, error) {
	inForce, err := v.store.Active(ctx, candidate.Area)
	if err != nil {
		return nil, err
	}
	hashes := []string{string(candidate.Hash)}
	for _, each := range inForce {
		hashes = append(hashes, string(each.Hash))
	}
	on := v.switches.On(candidate.Area)
	made := strings.Join(append(hashes, on...), " ")
	for _, known := range v.areas[candidate.Area] {
		if known.set == candidate.Set && known.number == candidate.Number && known.made == made {
			return known, nil
		}
	}
	current, err := v.apply(inForce, on)
	if err != nil {
		return nil, err
	}
	rules, err := v.apply(lifecycle.Replace(inForce, candidate), on)
	if err != nil {
		return nil, err
	}
	return &version{
		set: candidate.Set, number: candidate.Number, rules: rules, beside: current.Version, made: made,
	}, nil
}

// apply returns the rules of an area with these versions in force and these features on.
func (v *Versions) apply(inForce []lifecycle.Version, on []string) (*policy.Combination, error) {
	sets, err := v.checker.With(inForce)
	if err != nil {
		return nil, err
	}
	return sets.Apply(on)
}

// Rules implements decision.Shadow.
func (v *version) Rules() *policy.Combination {
	return v.rules
}

// Count implements decision.Shadow.
func (v *version) Count(comparison decision.Comparison) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.counted.Add(comparison)
}

// take returns what was counted since the last time.
func (v *version) take() decision.Comparison {
	v.mu.Lock()
	defer v.mu.Unlock()
	counted := v.counted
	v.counted = decision.Comparison{}
	return counted
}
