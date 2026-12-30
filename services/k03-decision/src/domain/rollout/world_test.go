// Stand-ins for what an instance needs, for all tests of this package: a store in memory where the
// instances meet, and a signer.

package rollout

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// meeting is a Store in memory.
type meeting struct {
	checker *lifecycle.Checker

	mu        sync.Mutex
	plan      Plan
	standings map[string]Standing
	versions  []lifecycle.Version
	// failure is that of every call, unread only that of reading the rules in force.
	failure, unread error
}

// inTime runs a test in simulated time with an empty store.
func inTime(t *testing.T, test func(t *testing.T, store *meeting)) {
	t.Helper()
	product, err := policy.ReadShipped()
	if err != nil {
		t.Fatal(err)
	}
	checker, err := lifecycle.NewChecker(product)
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		test(t, &meeting{checker: checker, standings: map[string]Standing{}})
	})
}

// Meet implements Store.
func (m *meeting) Meet(_ context.Context, standing Standing) (Plan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failure == nil {
		m.standings[standing.Instance] = standing
	}
	return m.plan, m.failure
}

// Leave implements Store.
func (m *meeting) Leave(_ context.Context, instance string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.standings, instance)
	return m.failure
}

// Begin implements Store.
func (m *meeting) Begin(_ context.Context, wanted Preparation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.plan.Preparation = wanted
	return m.failure
}

// Missing implements Store.
func (m *meeting) Missing(_ context.Context, preparation string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found []string
	for name, standing := range m.standings {
		if standing.Prepared != preparation {
			found = append(found, name)
		}
	}
	return found, m.failure
}

// End implements Store.
func (m *meeting) End(_ context.Context, preparation string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.plan.Preparation.ID == preparation {
		m.plan.Preparation = Preparation{}
	}
	return m.failure
}

// Behind implements Store.
func (m *meeting) Behind(context.Context) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, standing := range m.standings {
		if standing.Generation < m.plan.Generation {
			return true, m.failure
		}
	}
	return false, m.failure
}

// InForce implements Store.
func (m *meeting) InForce(context.Context) ([]lifecycle.Version, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	found := slices.DeleteFunc(slices.Clone(m.versions), func(version lifecycle.Version) bool {
		return version.State != lifecycle.Active
	})
	return found, m.plan.Generation, errors.Join(m.failure, m.unread)
}

// Active implements Store.
func (m *meeting) Active(ctx context.Context, area wire.Area) ([]lifecycle.Version, error) {
	all, _, err := m.InForce(ctx)
	return slices.DeleteFunc(all, func(version lifecycle.Version) bool { return version.Area != area }), err
}

// Find implements Store.
func (m *meeting) Find(_ context.Context, set string, number int) (*lifecycle.Version, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, version := range m.versions {
		if version.Set == set && version.Number == number {
			return &version, m.failure
		}
	}
	return nil, m.failure
}

// enforce puts a version in the place of the one that was in force, as an activation does.
func (m *meeting) enforce(version lifecycle.Version) {
	m.mu.Lock()
	defer m.mu.Unlock()
	version.State = lifecycle.Active
	m.versions = lifecycle.Replace(m.versions, version)
	m.plan = Plan{Generation: m.plan.Generation + 1}
}

// fail lets every call fail; nil ends that.
func (m *meeting) fail(failure error) {
	m.change(func() { m.failure = failure })
}

// know adds a version that is not in force.
func (m *meeting) know(version lifecycle.Version) {
	m.change(func() { m.versions = append(m.versions, version) })
}

// change changes the store while no instance uses it.
func (m *meeting) change(change func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change()
}

// state returns the plan and what the instances say.
func (m *meeting) state() (Plan, map[string]Standing) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.plan, maps.Clone(m.standings)
}

// pass lets time go by until everything has happened that is due.
func pass(duration time.Duration) {
	time.Sleep(duration + time.Millisecond)
	synctest.Wait()
}

// seal is a Signer whose signature is the statement itself.
type seal struct{}

// Sign implements lifecycle.Signer.
func (seal) Sign(_ context.Context, statement []byte) (jsontext.Value, error) {
	return statement, nil
}

// Verify implements lifecycle.Signer.
func (seal) Verify(_ context.Context, statement []byte, signature jsontext.Value) error {
	if !bytes.Equal(statement, signature) {
		return errors.New("another signature")
	}
	return nil
}

// approved returns a version of the only set of an area. Every number has another rule.
func approved(t *testing.T, area wire.Area, number int) lifecycle.Version {
	t.Helper()
	made := lifecycle.Version{Tier: policy.Area, Number: number, State: lifecycle.Approved, Content: lifecycle.Content{
		Set: string(area), Area: area, Disabled: []string{},
		Policies: fmt.Sprintf(`@id("%s.read") @reason("version %d")
permit (principal, action == Mycelvion::Action::"read", resource is Mycelvion::Document);`, area, number),
	}}
	hash, err := made.Digest()
	if err != nil {
		t.Fatal(err)
	}
	made.Hash = hash
	statement, err := made.Statement()
	if err != nil {
		t.Fatal(err)
	}
	made.Signature = statement
	return made
}

// member is a running instance.
type member struct {
	*Instance
	t *testing.T
	// stop ends Run.
	stop context.CancelFunc

	mu sync.Mutex
	// notices are about failures; an empty one says that a failure is over.
	notices []string
}

// heard returns the notices so far.
func (m *member) heard() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.notices)
}

// enter returns an instance that does not run yet.
func (m *meeting) enter(t *testing.T) *member {
	t.Helper()
	shipped, err := m.checker.Combine(nil)
	if err != nil {
		t.Fatal(err)
	}
	made := &member{t: t}
	made.Instance = NewInstance(m, m.checker, seal{}, NewBook(shipped), func(err error) {
		made.mu.Lock()
		defer made.mu.Unlock()
		text := ""
		if err != nil {
			text = err.Error()
		}
		made.notices = append(made.notices, text)
	})
	return made
}

// join runs an instance until the test ends. It has met the others when join returns.
func (m *meeting) join(t *testing.T) *member {
	t.Helper()
	made := m.enter(t)
	if err := made.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	made.stop = stop
	go func() { _ = made.Run(ctx) }()
	t.Cleanup(stop)
	synctest.Wait()
	return made
}

// has checks by which rules the instance decides in an area: the shipped ones and those of a version.
func (m *member) has(area wire.Area, versions ...lifecycle.Version) {
	m.t.Helper()
	expected, err := m.checker.Combine(versions)
	if err != nil {
		m.t.Fatal(err)
	}
	found, err := m.book.InForce(area)
	if err != nil {
		m.t.Errorf("no rules in the area %s: %v", area, err)
	} else if found.Version != expected.Version {
		m.t.Errorf("the rules %s in the area %s instead of %s", found.Version, area, expected.Version)
	}
}

// halts checks that the instance decides nothing in an area.
func (m *member) halts(area wire.Area) {
	m.t.Helper()
	if _, err := m.book.InForce(area); !errors.Is(err, decision.ErrOutdated) {
		m.t.Errorf("decisions in the area %s go on: %v", area, err)
	}
}
