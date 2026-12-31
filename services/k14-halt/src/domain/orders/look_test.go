package orders

import (
	"fmt"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// list returns the targets of the halts that a person sees.
func (f *fixture) list(person wire.Pseudonym, page Page) (map[string]bool, error) {
	f.Helper()
	ctx, call := f.call(person)
	found, err := f.List(ctx, call, page)
	targets := map[string]bool{}
	for _, halt := range found {
		targets[string(halt.Scope)+"/"+halt.Target] = true
		if halt.Release != nil && halt.Release.Statement != nil {
			f.Error("the list has a signed release")
		}
	}
	return targets, err
}

// sees checks which halts a person sees.
func (f *fixture) sees(what string, person wire.Pseudonym, want ...string) {
	f.Helper()
	found, err := f.list(person, Page{Limit: 10})
	if err != nil || len(found) != len(want) {
		f.Errorf("%s: %v, %v; want %v", what, found, err, want)
	}
	for _, target := range want {
		if !found[target] {
			f.Errorf("%s: %v without %s", what, found, target)
		}
	}
}

// People see the halts that they may order or release. Those of K14 itself concern everybody who may do
// anything with halts.
func TestWhoSeesWhat(t *testing.T) {
	f := newFixture(t)
	tool := f.halted(cleo, halts.Tool, "mail-gateway")
	installation := f.halted(cleo, halts.Installation, "")
	f.ledger.apply(halts.Command{Signal: &halts.Signal{
		ID: wire.NewID(), Reason: halts.KeysUnavailable, Effect: halts.ReadOnly, Missing: true,
	}})
	f.allow(func(person wire.Pseudonym, question Question) bool {
		return (person == anna && question.Action == ToOrder && question.Subject.Scope == halts.Tool) ||
			(person == bert && question == Question{ToRelease, Subject{halts.Installation, ""}, false})
	})
	f.sees("whoever may halt tools", anna, "tool/mail-gateway", "system/")
	f.sees("whoever may release the installation", bert, "installation/", "system/")
	_, err := f.list(cleo, Page{Limit: 10})
	f.refused("whoever may do nothing", err, true)

	ctx, call := f.call(anna)
	if halt, err := f.Get(ctx, call, tool.ID); err != nil || halt.ID != tool.ID {
		t.Errorf("halt %+v, %v", halt, err)
	}
	_, err = f.Get(ctx, call, installation.ID)
	f.refused("a halt that the person may not see", err, true)
	_, err = f.Get(ctx, call, wire.NewID())
	f.fails("a halt that does not exist", err, halts.Unknown)

	f.rules.fault = errAway
	f.sees("whoever may halt tools, without K03", anna, "tool/mail-gateway", "system/")
	_, err = f.Get(ctx, call, installation.ID)
	f.fails("a halt that no role covers", err, errAway)
	_, err = f.list(bert, Page{Limit: 10})
	f.fails("whoever has no role", err, errAway)
}

// One look at the halts teaches K14 what a person may halt while K03 is away; another one changes
// nothing as long as K03 says the same.
func TestLookTeaches(t *testing.T) {
	f := newFixture(t)
	operator := func(_ wire.Pseudonym, question Question) bool { return question.Subject.Scope != halts.Installation }
	f.allow(operator)
	f.sees("nothing is halted", anna)
	f.sees("nothing is halted", anna)
	if len(f.ledger.taught) != 1 || len(f.ledger.taught[0].Allowed) != len(halts.Orderable)-1 ||
		len(f.ledger.taught[0].Denied) != 0 {
		t.Fatalf("roles %+v", f.ledger.taught)
	}
	f.rules.fault = errAway
	f.halted(anna, halts.Task, string(wire.NewID()))

	f.rules.fault = nil
	f.allow(func(person wire.Pseudonym, question Question) bool {
		return operator(person, question) && question.Subject.Scope != halts.Task
	})
	f.sees("the role for tasks is gone", anna)
	taught := f.ledger.taught
	if len(taught) != 2 || len(taught[1].Allowed) != 0 || !slices.Equal(taught[1].Denied, []halts.Scope{halts.Task}) {
		t.Errorf("roles %+v", taught)
	}
}

// A list has the newest halts that the person may see, however many others there are.
func TestList(t *testing.T) {
	f := newFixture(t)
	old := f.halted(cleo, halts.Agent, string(agent))
	for number := range portion + 10 {
		f.halted(cleo, halts.Tool, fmt.Sprintf("tool-%d", number))
	}
	newest := fmt.Sprintf("tool/tool/%d", portion+9)
	if found, err := f.list(anna, Page{Limit: 3}); err != nil || len(found) != 3 || !found[newest] {
		t.Errorf("%v, %v without %s", found, err, newest)
	}
	f.allow(func(_ wire.Pseudonym, question Question) bool {
		return question == Question{ToRelease, Subject{halts.Agent, old.Target}, false}
	})
	f.sees("the only halt behind many others", anna, "agent/"+old.Target)
}

// With the last halt of a page the list goes on, also when that halt has changed since, until there are
// none left.
func TestPages(t *testing.T) {
	f := newFixture(t)
	for number := range 5 {
		f.halted(cleo, halts.Tool, fmt.Sprintf("tool-%d", number))
	}
	ctx, call := f.call(anna)
	page := Page{Phase: halts.Active, Limit: 2}
	var seen []string
	for range 3 {
		found, err := f.List(ctx, call, page)
		if err != nil || len(found) == 0 {
			t.Fatalf("after %v: %+v, %v", seen, found, err)
		}
		for _, halt := range found {
			seen = append(seen, halt.Target)
		}
		page.Before = found[len(found)-1].ID
		if _, err := f.release(anna, page.Before, 0); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"tool/4", "tool/3", "tool/2", "tool/1", "tool/0"}; !slices.Equal(seen, want) {
		t.Errorf("pages %v", seen)
	}
	if left, err := f.List(ctx, call, page); err != nil || len(left) != 0 {
		t.Errorf("after the last page: %+v, %v", left, err)
	}
	page.Before = wire.NewID()
	_, err := f.List(ctx, call, page)
	f.fails("after a halt that is not there", err, halts.Unknown)
}

// A page says nothing about halts that the person may not see. Whoever may see only the halt with which
// a page has ended gets an empty one, and no refusal.
func TestPageOfAnother(t *testing.T) {
	f := newFixture(t)
	agents := f.halted(cleo, halts.Agent, string(agent))
	tool := f.halted(cleo, halts.Tool, "mail-gateway")
	f.allow(func(_ wire.Pseudonym, question Question) bool {
		return question == Question{ToRelease, Subject{halts.Tool, tool.Target}, false}
	})
	if found, err := f.list(anna, Page{Before: tool.ID, Limit: 10}); err != nil || len(found) != 0 {
		t.Errorf("after the only halt: %v, %v", found, err)
	}
	_, err := f.list(anna, Page{Before: agents.ID, Limit: 10})
	f.refused("after a halt that the person may not see", err, true)
}

// People learn what they may halt and release. Without K03 the remembered roles say what they may halt,
// and nobody releases anything.
func TestScopes(t *testing.T) {
	f := newFixture(t)
	f.allow(func(person wire.Pseudonym, question Question) bool {
		if question.Subject.Scope == halts.Area && question.Subject.Target != "sales" {
			return false
		}
		return (person == anna && question.Subject.Scope != halts.Installation) ||
			(person == bert && question == Question{ToRelease, Subject{halts.Installation, ""}, false})
	})
	check := func(what string, person wire.Pseudonym, want Scopes) {
		t.Helper()
		ctx, call := f.call(person)
		found, err := f.Scopes(ctx, call)
		if err != nil || found.Decided != want.Decided ||
			!slices.Equal(found.Order, want.Order) || !slices.Equal(found.Release, want.Release) {
			t.Errorf("%s: %+v, %v; want %+v", what, found, err, want)
		}
	}
	below := halts.Orderable[1:]
	check("an operator", anna, Scopes{true, below, below})
	check("whoever may only release", bert, Scopes{true, nil, []halts.Scope{halts.Installation}})
	ctx, call := f.call(cleo)
	_, err := f.Scopes(ctx, call)
	f.refused("whoever may do nothing", err, true)

	f.rules.fault = errAway
	check("an operator without K03", anna, Scopes{false, below, nil})
	ctx, call = f.call(bert)
	_, err = f.Scopes(ctx, call)
	f.fails("whoever has no role, without K03", err, errAway)
}
