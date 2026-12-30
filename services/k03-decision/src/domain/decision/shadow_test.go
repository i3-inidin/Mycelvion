// Tests of versions in shadow mode: they answer the same questions, and nobody notices.

package decision

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

const (
	everybodyReads = `permit (principal, action == Mycelvion::Action::"read", resource);`
	nobodyReads    = `forbid (principal, action == Mycelvion::Action::"read", resource);`
	// curious looks for the manager of the reader, whom no rule in force looks for.
	curious = `forbid (principal is Mycelvion::Person, action == Mycelvion::Action::"read", resource)
when { principal has manager && principal.manager.state != "active" };`
	// broken cannot be evaluated when the manager has a manager nobody knows.
	broken = `forbid (principal is Mycelvion::Person, action == Mycelvion::Action::"read", resource)
when { principal has manager && principal.manager has manager && principal.manager.manager.state != "active" };`
	// teamReads is the rule of the default tier that lets the group of anna read.
	teamReads = "default.read.source-rights-groups"
)

// observed is a version in shadow mode.
type observed struct {
	rules *policy.Combination

	mu      sync.Mutex
	counted Comparison
}

// Rules implements Shadow.
func (o *observed) Rules() *policy.Combination { return o.rules }

// Count implements Shadow.
func (o *observed) Count(comparison Comparison) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.counted.Add(comparison)
}

// has checks the numbers of the version.
func (o *observed) has(t *testing.T, compared, skipped int, changed map[Change]int) {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.counted.Compared != compared || o.counted.Skipped != skipped || !maps.Equal(o.counted.Changed, changed) {
		t.Errorf("%+v instead of %d compared, %d skipped, %v", o.counted, compared, skipped, changed)
	}
}

// observe puts a version into shadow mode that has these sets in the area.
func (w *world) observe(area ...*policy.Set) *observed {
	w.t.Helper()
	product, err := policy.ReadShipped()
	if err != nil {
		w.t.Fatal(err)
	}
	rules, err := product.Combine(area, func(string) bool { return true })
	if err != nil {
		w.t.Fatal(err)
	}
	made := &observed{rules: rules}
	w.shadows = append(w.shadows, made)
	return made
}

// compare lets the comparer work until the test ends.
func (w *world) compare(t *testing.T) {
	go func() { _ = w.engine.Comparer.Run(t.Context()) }()
}

func TestAShadowTellsWhatItWouldChange(t *testing.T) {
	without := &policy.Set{Name: "sales", Tier: policy.Area, Version: 1, Hash: "none", Disabled: []string{teamReads}}
	for name, test := range map[string]struct {
		inForce, shadow *policy.Set
		// reader asks for a document that the group of anna may read.
		reader  callctx.Call
		changed map[Change]int
	}{
		"a rule permits now": {nil, oneRule(t, everybodyReads), callOf(bob),
			map[Change]int{{Allowed: true, Action: "read", Rule: "sales.one"}: 1}},
		"a rule forbids now": {nil, oneRule(t, nobodyReads), callOf(anna),
			map[Change]int{{Action: "read", Rule: "sales.one"}: 1}},
		"a rule forbade": {oneRule(t, nobodyReads), nil, callOf(anna),
			map[Change]int{{Allowed: true, Action: "read", Rule: "sales.one"}: 1}},
		"nothing permits any more":     {nil, without, callOf(anna), map[Change]int{{Action: "read"}: 1}},
		"still nothing permits":        {without, nil, callOf(bob), map[Change]int{}},
		"another rule permits as well": {nil, oneRule(t, everybodyReads), callOf(anna), map[Change]int{}},
	} {
		sets := func(set *policy.Set) []*policy.Set {
			if set == nil {
				return nil
			}
			return []*policy.Set{set}
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				world := newWorld(t, sets(test.inForce)...)
				shadow := world.observe(sets(test.shadow)...)
				world.compare(t)
				world.decide(test.reader, reading(document("doc-1")))
				synctest.Wait()
				shadow.has(t, 1, 0, test.changed)
			})
		})
	}
}

func TestOnlyWhatTheRulesDecideIsCompared(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		world := newWorld(t)
		first, second := world.observe(oneRule(t, nobodyReads)), world.observe(oneRule(t, everybodyReads))
		world.compare(t)
		foreign, folder := document("doc-2"), document("doc-3")
		foreign.Attributes["area"], folder.Type = "finance", "Model"
		folder.Attributes = map[string]any{"data_classes": []any{"internal"}, "location": "eu"}
		// The type of the last one ends its decision before the rules.
		world.decide(callOf(anna), reading(document("doc-1"), foreign, document("doc-4"), folder))
		world.people[bob].State = "suspended"
		world.decide(callOf(bob), reading(document("doc-1")))
		synctest.Wait()
		first.has(t, 3, 0, map[Change]int{{Action: "read", Rule: "sales.one"}: 2})
		second.has(t, 3, 0, map[Change]int{})
	})
}

// Whatever a version in shadow mode does, the answers and what people hear of them stay the same.
func TestAShadowHasNoEffect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		world := newWorld(t)
		world.people[clara].Manager = "p-01h2xcejqtf2nbrexx3vqjhp48"
		looks, fails := world.observe(oneRule(t, curious)), world.observe(oneRule(t, broken))
		world.compare(t)
		finding := world.decide(callOf(anna), reading(document("doc-1"))).Findings[0]
		if !finding.Allowed || !slices.Equal(finding.Rules, []string{teamReads}) {
			t.Errorf("finding %+v", finding)
		}
		synctest.Wait()
		looks.has(t, 1, 0, map[Change]int{})
		fails.has(t, 1, 0, map[Change]int{{Action: "read", Rule: "sales.one"}: 1})
		if len(world.alarms) != 0 || len(world.recorded) != 1 {
			t.Errorf("alarms %v, %d entries", world.alarms, len(world.recorded))
		}
	})
}

func TestAShadowThatK02DoesNotAnswerIsLeftOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		world := newWorld(t)
		looks := world.observe(oneRule(t, curious))
		world.decide(callOf(anna), reading(document("doc-1")))
		world.noFacts = errors.New("K02 does not answer")
		world.compare(t)
		synctest.Wait()
		looks.has(t, 0, 1, nil)
	})
}

func TestTooMuchToCompareIsLeftOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		world := newWorld(t)
		shadow := world.observe()
		resources := make([]Resource, maxWaiting/2)
		for index := range resources {
			resources[index] = document("doc-" + strconv.Itoa(index))
		}
		// Nobody compares yet, and still nobody waits.
		for range 3 {
			world.decide(callOf(anna), reading(resources...))
		}
		shadow.has(t, 0, maxWaiting/2, map[Change]int{})
		world.compare(t)
		synctest.Wait()
		shadow.has(t, maxWaiting, maxWaiting/2, map[Change]int{})
		world.decide(callOf(anna), reading(resources...))
		synctest.Wait()
		shadow.has(t, maxWaiting/2*3, maxWaiting/2, map[Change]int{})
	})
}

func TestTheComparerEndsWithTheUnit(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := newWorld(t).engine.Comparer.Run(ctx); err != nil {
		t.Error(err)
	}
}
