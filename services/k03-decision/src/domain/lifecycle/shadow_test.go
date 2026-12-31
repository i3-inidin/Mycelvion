// Tests of the shadow mode as a step: it leaves the rules in force alone.

package lifecycle

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
)

func TestShadowModeLeavesTheRulesInForce(t *testing.T) {
	world, next := newWorld(t), proposal()
	next.BasedOn = 1
	world.versions = []Version{world.stored(next, 2, Approved), world.stored(proposal(), 1, Active)}
	before, err := world.InForce("sales")
	if err != nil {
		t.Fatal(err)
	}
	observed, err := world.activate("sales", 2, ToShadow)
	if err != nil {
		t.Fatal(err)
	}
	// Nobody waits for the instances, and nothing is signed.
	if !slices.Equal(world.order, []string{"prove"}) || len(observed.Signature) != 0 {
		t.Errorf("order %q, signature %s", world.order, observed.Signature)
	}
	if states := world.states("sales"); !slices.Equal(states, []State{Shadow, Active}) {
		t.Errorf("states %v", states)
	}
	step := world.steps[0]
	if step.Change != ToShadow || step.Change.Switches() || step.PolicyVersion != before.Version {
		t.Errorf("step %+v", step)
	}
	if after, err := world.InForce("sales"); err != nil || after.Version != before.Version {
		t.Errorf("the rules have changed: %v", err)
	}
}

func TestASetHasOneVersionInShadowMode(t *testing.T) {
	world, other, late := newWorld(t), proposal(), proposal()
	other.Set, other.Policies = "desk", strings.Replace(readers, "sales.read", "desk.read", 1)
	late.BasedOn = 1
	world.versions = []Version{
		world.stored(proposal(), 1, Approved), world.stored(proposal(), 2, Approved), world.stored(late, 3, Approved),
		world.stored(other, 1, Approved),
	}
	for _, step := range []struct {
		set      string
		number   int
		expected error
	}{{"sales", 3, ErrVersion}, {"sales", 1, nil}, {"sales", 2, ErrState}, {"desk", 1, nil}} {
		if _, err := world.activate(step.set, step.number, ToShadow); !errors.Is(err, step.expected) {
			t.Errorf("version %d of %s: %v", step.number, step.set, err)
		}
	}
	if err := world.reject(gina, "sales", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := world.activate("sales", 2, ToShadow); err != nil {
		t.Errorf("after the first version was rejected: %v", err)
	}
}

func TestAShadowThatCannotBeProvenDoesNotBegin(t *testing.T) {
	broken := errors.New("does not answer")
	world := newWorld(t)
	world.versions = []Version{world.stored(proposal(), 1, Approved)}
	world.noEvidence = broken
	if _, err := world.activate("sales", 1, ToShadow); !errors.Is(err, broken) || len(world.steps) != 0 {
		t.Errorf("%d steps, %v", len(world.steps), err)
	}
}

func TestAReportIsForReadersOfTheArea(t *testing.T) {
	broken := errors.New("does not answer")
	own, foreign := &Report{Area: "sales", Number: 2}, &Report{Area: "support", Number: 2}
	for name, test := range map[string]struct {
		call     callctx.Call
		report   *Report
		failure  error
		expected error
	}{
		"a reader":                     {by(dora), own, nil, nil},
		"without the right":            {by(bob), own, nil, ErrDenied},
		"a set without shadow mode":    {by(dora), nil, nil, ErrUnknown},
		"a set of another area":        {by(dora), foreign, nil, ErrUnknown},
		"a store that does not answer": {by(dora), nil, broken, broken},
	} {
		world := newWorld(t)
		world.report, world.noStore = test.report, test.failure
		found, err := world.admin.Report(t.Context(), test.call, "sales")
		if !errors.Is(err, test.expected) || (err == nil) != (found == own) {
			t.Errorf("%s: %+v, %v", name, found, err)
		}
	}
}
