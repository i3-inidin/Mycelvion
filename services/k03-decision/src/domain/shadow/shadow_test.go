// Tests of the versions in shadow mode in simulated time, with a store in memory.

package shadow

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// absences is the only operator feature here.
const absences = "people.manager-absence-read"

// shelf is a Store in memory, and knows the operator features.
type shelf struct {
	t        *testing.T
	checker  *lifecycle.Checker
	watching *Versions

	mu       sync.Mutex
	versions []lifecycle.Version
	// reports has what was counted, by the name of the set.
	reports map[string]decision.Comparison
	failure error
	// on are the features that are on in every area.
	on []string
}

// inTime runs a test in simulated time with these versions in the store. An instance looks at them.
func inTime(t *testing.T, test func(store *shelf), versions ...lifecycle.Version) {
	t.Helper()
	product, err := policy.ReadShipped()
	if err != nil {
		t.Fatal(err)
	}
	checker, err := lifecycle.NewChecker(product, []string{absences})
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		store := &shelf{t: t, checker: checker, versions: versions, reports: map[string]decision.Comparison{}}
		store.watching = NewVersions(store, checker, store)
		go func() { _ = store.watching.Run(t.Context()) }()
		synctest.Wait()
		test(store)
	})
}

// On implements policy.Switches.
func (s *shelf) On(wire.Area) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.on
}

// in returns the versions of a state.
func (s *shelf) in(state lifecycle.State) ([]lifecycle.Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(s.versions), func(version lifecycle.Version) bool {
		return version.State != state
	}), s.failure
}

// InShadow implements Store.
func (s *shelf) InShadow(context.Context) ([]lifecycle.Version, error) {
	return s.in(lifecycle.Shadow)
}

// Active implements Store.
func (s *shelf) Active(_ context.Context, area wire.Area) ([]lifecycle.Version, error) {
	all, err := s.in(lifecycle.Active)
	return slices.DeleteFunc(all, func(version lifecycle.Version) bool { return version.Area != area }), err
}

// Count implements Store.
func (s *shelf) Count(_ context.Context, set string, _ int, comparison decision.Comparison) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failure == nil {
		report := s.reports[set]
		report.Add(comparison)
		s.reports[set] = report
	}
	return s.failure
}

// set changes the store and lets the next look happen.
func (s *shelf) set(failure error, versions ...lifecycle.Version) {
	s.mu.Lock()
	s.failure, s.versions = failure, versions
	s.mu.Unlock()
	time.Sleep(pause + time.Millisecond)
	synctest.Wait()
}

// beside returns the shadows that are compared when these versions are in force in the area sales.
func (s *shelf) beside(inForce ...lifecycle.Version) []decision.Shadow {
	s.t.Helper()
	return s.watching.Beside("sales", s.name(inForce...))
}

// name returns the name of the rules in the area sales with these versions in force.
func (s *shelf) name(inForce ...lifecycle.Version) string {
	s.t.Helper()
	sets, err := s.checker.With(inForce)
	if err != nil {
		s.t.Fatal(err)
	}
	rules, err := sets.Apply(s.On("sales"))
	if err != nil {
		s.t.Fatal(err)
	}
	return rules.Version
}

// stored returns a version of a set of the area sales. Every number has another rule.
func stored(t *testing.T, set string, number int, state lifecycle.State) lifecycle.Version {
	t.Helper()
	made := lifecycle.Version{Tier: policy.Area, Number: number, State: state, Content: lifecycle.Content{
		Set: set, Area: "sales", Policies: fmt.Sprintf(`@id("%s.read") @reason("version %d")
permit (principal, action == Mycelvion::Action::"read", resource is Mycelvion::Document);`, set, number),
	}}
	hash, err := made.Digest()
	if err != nil {
		t.Fatal(err)
	}
	made.Hash = hash
	return made
}

func TestAShadowDiffersFromTheRulesInForceInOneSet(t *testing.T) {
	active, next := stored(t, "sales", 1, lifecycle.Active), stored(t, "sales", 2, lifecycle.Shadow)
	desk := stored(t, "desk", 1, lifecycle.Shadow)
	inTime(t, func(store *shelf) {
		has := func(expected []string, inForce ...lifecycle.Version) {
			t.Helper()
			var found []string
			for _, each := range store.beside(inForce...) {
				found = append(found, each.Rules().Version)
			}
			if !slices.Equal(found, expected) {
				t.Errorf("compared are %v instead of %v", found, expected)
			}
		}
		has([]string{store.name(next), store.name(active, desk)}, active)
		has(nil)
		if found := store.watching.Beside("works", store.name(active)); len(found) != 0 {
			t.Errorf("%d versions in another area", len(found))
		}
		next.State = lifecycle.Active
		store.set(nil, next, desk)
		has(nil, active)
		has([]string{store.name(next, desk)}, next)
		store.set(nil, next)
		has(nil, next)
	}, active, next, desk)
}

// No difference may come from a feature that was switched between two looks.
func TestAShadowAppliesTheFeaturesOfTheRulesInForce(t *testing.T) {
	next := stored(t, "sales", 1, lifecycle.Shadow)
	inTime(t, func(store *shelf) {
		store.mu.Lock()
		store.on = []string{absences}
		store.mu.Unlock()
		if found := store.beside(); len(found) != 0 {
			t.Errorf("%d versions are compared without the feature", len(found))
		}
		store.set(nil, next)
		if found := store.beside(); len(found) != 1 || found[0].Rules().Version != store.name(next) {
			t.Errorf("%d versions are compared with the feature", len(found))
		}
	}, next)
}

func TestNumbersReachTheReportOnce(t *testing.T) {
	change := decision.Change{Allowed: true, Action: "read", Rule: "sales.read"}
	once := decision.Comparison{Compared: 3, Skipped: 1, Changed: map[decision.Change]int{change: 2}}
	next := stored(t, "sales", 1, lifecycle.Shadow)
	inTime(t, func(store *shelf) {
		has := func(times int) {
			t.Helper()
			store.mu.Lock()
			defer store.mu.Unlock()
			report, expected := store.reports["sales"], map[decision.Change]int{}
			if times > 0 {
				expected[change] = 2 * times
			}
			if report.Compared != 3*times || report.Skipped != times || !maps.Equal(report.Changed, expected) {
				t.Errorf("%+v after %d comparisons", report, times)
			}
		}
		store.beside()[0].Count(once)
		has(0)
		store.set(nil, next)
		has(1)
		store.set(nil, next)
		has(1)
		gone := errors.New("the store does not answer")
		store.beside()[0].Count(once)
		store.set(gone, next)
		has(1)
		if err := store.watching.Failure(); !errors.Is(err, gone) {
			t.Errorf("the failure is %v", err)
		}
		store.beside()[0].Count(once)
		store.set(nil, next)
		has(3)
		if err := store.watching.Failure(); err != nil {
			t.Errorf("the failure stays: %v", err)
		}
		store.beside()[0].Count(once)
		if err := store.watching.Finish(t.Context()); err != nil {
			t.Error(err)
		}
		has(4)
	}, next)
}

func TestADamagedVersionDoesNotDisturbTheOthers(t *testing.T) {
	good, damaged := stored(t, "desk", 1, lifecycle.Shadow), stored(t, "sales", 1, lifecycle.Shadow)
	damaged.Policies += "\n// changed in the store"
	inTime(t, func(store *shelf) {
		if found := store.beside(); len(found) != 1 || found[0].Rules().Version != store.name(good) {
			t.Errorf("%d versions are compared", len(found))
		}
		if err := store.watching.Failure(); err == nil || !strings.Contains(err.Error(), "version 1 of sales") {
			t.Errorf("the failure is %v", err)
		}
	}, good, damaged)
}
