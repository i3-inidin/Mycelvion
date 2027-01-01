// Releases by people who look at different instances, or at a page from before (K14 LLD 3.4).

package main

import (
	"slices"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// each returns one installation per instance of a cluster: its people talk to that instance only.
func (c *cluster) each() []*installation {
	c.Helper()
	var all []*installation
	for _, name := range names {
		all = append(all, answering(c.T, c.kernel, c.units[name].Address()))
	}
	return all
}

// A halt that has come back from its observation is released on no instance by somebody with an old page.
// The halt says why it came back, and whoever has read that can release it.
func TestOldPage(t *testing.T) {
	t.Parallel()
	c := newCluster(t, nil)
	instances := c.each()
	page := instances[0].expect(anna, "orderHalt", "", wish(halts.Tool, "mail-gateway"), "active")
	instances[1].expect(bert, "releaseHalt", page.ID, consent(page), "observation")
	other := instances[2].expect(bert, "orderHalt", "", wish(halts.Tool, "mail-gateway"), "active")

	var back halts.Halt
	for _, each := range instances {
		each.expect(anna, "releaseHalt", page.ID, consent(page), "k14.conflict.halt_changed")
		back = each.expect(anna, "getHalt", page.ID, nil, "active")
		if back.Revision <= page.Revision || !back.Since.After(page.Since.Time) || back.Returned == nil ||
			*back.Returned != (halts.Return{Cause: halts.ByHalt, Halt: other.ID}) {
			t.Errorf("halt %+v, returned %+v", back, back.Returned)
		}
	}
	var found []halts.Halt
	if code := c.ask(anna, "listHalts", "", nil, &found); code != "" || len(found) != 2 ||
		found[1].Revision != back.Revision || found[1].Returned == nil {
		t.Errorf("list %+v, %s", found, code)
	}
	instances[2].expect(anna, "releaseHalt", page.ID, consent(back), "observation")
}

// Two people release the installation at the same time, at different instances and with the same page. Both
// consents count.
func TestTwoReleasesAtOnce(t *testing.T) {
	t.Parallel()
	c := newCluster(t, nil)
	instances := c.each()
	pending := instances[0].expect(anna, "orderHalt", "", wish(halts.Installation, ""), "pending")
	page := instances[1].expect(bert, "confirmHalt", pending.ID, seen(pending), "active")

	people := []wire.Pseudonym{anna, bert}
	answers := make([]halts.Halt, len(people))
	var both sync.WaitGroup
	for index, person := range people {
		both.Go(func() {
			code := instances[index+1].ask(person, "releaseHalt", page.ID, consent(page), &answers[index])
			if code != "" {
				t.Errorf("the release by %s: %q", person, code)
			}
		})
	}
	both.Wait()
	states := []halts.Phase{answers[0].State, answers[1].State}
	slices.Sort(states)
	if !slices.Equal(states, []halts.Phase{halts.Active, halts.Observation}) {
		t.Errorf("states %q", states)
	}
	done := c.expect(anna, "getHalt", page.ID, nil, "observation")
	if len(done.Release.Approvals) != len(people) {
		t.Errorf("release %+v", done.Release)
	}
}
