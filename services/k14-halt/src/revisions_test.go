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

// Two people release the installation at the same time, at different instances and with the same page. One consent
// counts. The other person learns that there is one now, looks at it and agrees: nobody blocks anybody.
func TestTwoReleasesAtOnce(t *testing.T) {
	t.Parallel()
	c := newCluster(t, nil)
	instances := c.each()
	pending := instances[0].expect(anna, "orderHalt", "", wish(halts.Installation, ""), "pending")
	page := instances[1].expect(bert, "confirmHalt", pending.ID, seen(pending), "active")

	people := []wire.Pseudonym{anna, bert}
	codes := make([]string, len(people))
	var both sync.WaitGroup
	for index, person := range people {
		both.Go(func() {
			codes[index] = instances[index+1].ask(person, "releaseHalt", page.ID, consent(page), nil)
		})
	}
	both.Wait()
	late := slices.Index(codes, "k14.conflict.halt_changed")
	if late < 0 || codes[1-late] != "" {
		t.Fatalf("codes %q", codes)
	}

	now := c.expect(people[late], "getHalt", page.ID, nil, "active")
	if now.Release == nil || len(now.Release.Approvals) != 1 || now.Release.Approvals[0].Author != people[1-late] {
		t.Fatalf("release %+v", now.Release)
	}
	done := instances[0].expect(people[late], "releaseHalt", page.ID, consent(now), "observation")
	if len(done.Release.Approvals) != len(people) {
		t.Errorf("release %+v", done.Release)
	}
}
