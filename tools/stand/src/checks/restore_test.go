package checks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

func TestTheTrustKernelStartsBeforeTheOthers(t *testing.T) {
	units, err := installation.Load(os.DirFS("../../../.."))
	if err != nil {
		t.Fatal(err)
	}
	r := &restoring{callers: callers{units: units}}
	names := func(first bool) (found []string) {
		for _, each := range r.keepers(first) {
			found = append(found, each.Workload)
		}
		return found
	}
	first, others := names(true), names(false)
	if len(first) != len(kernel) {
		t.Errorf("the first ones are %s and not %s", first, kernel)
	}
	for _, needed := range []string{"k01", "k05", "k09", "k09-ingest", "k18-features", "k18-secrets", "k19"} {
		if !slices.Contains(others, needed) {
			t.Errorf("%s does not start again: %s", needed, others)
		}
	}
	if slices.Contains(others, "k14") {
		t.Error("K14 has no database, and its state is never put back")
	}
}

func TestEveryChangeIsJudged(t *testing.T) {
	away := errors.New("no answer")
	for name, each := range map[string]struct {
		// done has what the looks at the change find, one after the other.
		done          []bool
		fault         error
		repeated      bool
		again         int
		state, reason string
	}{
		"repeated by the platform":     {done: []bool{true}, repeated: true, state: "has repeated it"},
		"not repeated":                 {done: []bool{false}, repeated: true, state: "**Undone**", reason: "undone"},
		"undone, as the document says": {done: []bool{false, true}, again: 1, state: "people do it again"},
		"people cannot do it again":    {done: []bool{false, false}, again: 1, reason: "not in effect"},
		"in effect without a reason":   {done: []bool{true}, reason: "although nothing repeats it"},
		"nobody knows":                 {fault: away, repeated: true, state: "Nobody knows", reason: "no answer"},
	} {
		again := 0
		one := afterBackup{name: "something happens", repeated: each.repeated}
		one.do = func(context.Context) error { again++; return nil }
		one.done = func(context.Context) (bool, error) {
			if each.fault != nil {
				return false, each.fault
			}
			found := each.done[0]
			each.done = each.done[1:]
			return found, nil
		}
		r := &restoring{changes: []afterBackup{one}}
		err := r.judge(t.Context(), "the databases", func(one afterBackup) bool { return one.repeated })
		switch {
		case each.reason == "" && err != nil, each.reason != "" && !strings.Contains(errorText(err), each.reason):
			t.Errorf("%s: %v", name, err)
		case !strings.Contains(r.table.String(), each.state):
			t.Errorf("%s: the table says %s", name, r.table.String())
		case again != each.again:
			t.Errorf("%s: people do it %d times again", name, again)
		}
	}
}

func TestWhatIsNotLockedStopsTheRelease(t *testing.T) {
	looked := 0
	one := afterBackup{name: "a ring is destroyed", locked: func(context.Context) error { looked++; return nil }}
	r := &restoring{changes: []afterBackup{{name: "somebody signs out"}, one}}
	if err := r.locked(t.Context()); err != nil || looked != 1 {
		t.Errorf("looked %d times: %v", looked, err)
	}
	open := errors.New("the unit did what was asked")
	r.changes[1].locked = func(context.Context) error { return open }
	if err := r.locked(t.Context()); !errors.Is(err, open) || !strings.HasPrefix(errorText(err), one.name) {
		t.Error(err)
	}
}

func TestTheFirstFaultEndsTheRestore(t *testing.T) {
	var tried []string
	one := func(what string, err error) step {
		return step{what, func(context.Context) error { tried = append(tried, what); return err }}
	}
	fault := errors.New("the disk is full")
	err := inOrder(t.Context(), one("first", nil), one("second", fault), one("third", nil))
	if !errors.Is(err, fault) || !strings.HasPrefix(errorText(err), "second: ") ||
		!slices.Equal(tried, []string{"first", "second"}) {
		t.Errorf("tried %s, %v", tried, err)
	}
	if err := inOrder(t.Context(), one("alone", nil)); err != nil {
		t.Error(err)
	}
}

func TestAnErrorOfTheStandIsNotTakenForOneOfAUnit(t *testing.T) {
	own := problem.Shared("k02").New("internal.unexpected")
	if err := blamesCaller(fmt.Errorf("use a key: %w", own)); !errors.Is(err, own) ||
		!strings.Contains(errorText(err), "an error of the stand, which has called as K02") {
		t.Error(err)
	}
	for name, err := range map[string]error{
		"no error":                 nil,
		"the answer of a unit":     failed(t, "k10", "internal.unexpected"),
		"something without a code": errors.New("the disk is full"),
	} {
		if said := blamesCaller(err); errorText(said) != errorText(err) {
			t.Errorf("%s: %v", name, said)
		}
	}
}

// errorText returns the text of an error, or nothing.
func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
