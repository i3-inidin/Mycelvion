// The running instance of the tests and what they check about it.

package rollout

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
)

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
	shipped, err := m.checker.With(nil)
	if err != nil {
		t.Fatal(err)
	}
	made := &member{t: t}
	made.Instance = NewInstance(Parts{
		Store: m, Proofs: m, Checker: m.checker, Signer: seal{}, Book: NewBook(shipped, m), Notice: made.hear,
	})
	return made
}

// hear notes a failure, or its end.
func (m *member) hear(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	text := ""
	if err != nil {
		text = err.Error()
	}
	m.notices = append(m.notices, text)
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

// has checks by which rules the instance decides in an area while no feature is on there: the shipped
// ones and those of a version.
func (m *member) has(area wire.Area, versions ...lifecycle.Version) {
	m.t.Helper()
	sets, err := m.Checker.With(versions)
	if err != nil {
		m.t.Fatal(err)
	}
	expected, err := sets.Apply(nil)
	if err != nil {
		m.t.Fatal(err)
	}
	found, err := m.Book.InForce(area)
	if err != nil {
		m.t.Errorf("no rules in the area %s: %v", area, err)
	} else if found.Version != expected.Version {
		m.t.Errorf("the rules %s in the area %s instead of %s", found.Version, area, expected.Version)
	}
}

// halts checks that the instance decides nothing in an area.
func (m *member) halts(area wire.Area) {
	m.t.Helper()
	if _, err := m.Book.InForce(area); !errors.Is(err, decision.ErrOutdated) {
		m.t.Errorf("decisions in the area %s go on: %v", area, err)
	}
}
