package main

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// The answers of a crossing to a call that is halted, and to every call while it does not know what is.
const (
	halted  = "k09.halted.halt"
	unknown = "k09.halted.halt_state"
)

// An order counts at every crossing within two seconds, whichever instance takes it and whichever one a
// crossing has asked. The test writes down how long it takes, so no other cluster runs beside it.
func TestReach(t *testing.T) {
	const orders, most = 50, 2 * time.Second
	c := newCluster(t, nil)
	crossings := c.follow(9, false)
	var times []time.Duration
	for number := range orders {
		tool := fmt.Sprintf("tool/%d", number)
		reached := make([]time.Duration, len(crossings))
		var waiting sync.WaitGroup
		ordered := time.Now()
		for index, each := range crossings {
			waiting.Go(func() {
				for each.answer(tool) != halted && time.Since(ordered) < 5*most {
					time.Sleep(time.Millisecond)
				}
				reached[index] = time.Since(ordered)
			})
		}
		c.expect([]wire.Pseudonym{anna, bert}[number%2], "orderHalt", "", wish(halts.Tool, tool), "active")
		waiting.Wait()
		times = append(times, reached...)
	}
	slices.Sort(times)
	last := times[len(times)-1].Round(time.Millisecond)
	t.Logf("from an order until a crossing halts, %d orders at %d crossings: half of them within %s, "+
		"99 of 100 within %s, the last after %s", orders, len(crossings),
		times[len(times)/2].Round(time.Millisecond), times[len(times)*99/100].Round(time.Millisecond), last)
	if last > most {
		t.Errorf("a crossing halted only %s after the order, at most %s are allowed", last, most)
	}
}

// Every instance is once gone without a word, and a new one with an empty volume takes its place. No
// crossing halts because of that, every order gets to all of them, and what K03 has allowed once is
// known to the new instances as well.
func TestInstancesLost(t *testing.T) {
	t.Parallel()
	c := newCluster(t, nil)
	crossings := c.follow(6, false)
	c.unharmed(crossings)
	c.insist(anna, "mail/send")
	c.network.Cut("k03", true)
	for _, name := range names {
		c.network.Vanish(name)
		c.reaches(crossings, "tool/"+name)
		c.stop(name)
		c.volumes[name] = t.TempDir()
		c.start(name, nil)
		c.ready(name)
	}
	if found := len(c.state().Halts); found != 1+len(names) {
		t.Errorf("%d halts are left", found)
	}
	c.expect(bert, "orderHalt", "", wish(halts.Tool, "crm/update"), "k14.halted.provider")
}

// Every instance is once cut off from the others, while components still reach it. It takes no order and
// sends its callers to the others, so that they never halt and learn of every order.
func TestInstanceCutOff(t *testing.T) {
	t.Parallel()
	c := newCluster(t, nil)
	crossings := c.follow(6, false)
	c.unharmed(crossings)
	for _, name := range names {
		c.network.Cut(name, true)
		c.reaches(crossings, "tool/"+name)
		c.blind(name)
		c.network.Cut(name, false)
		c.ready(name)
	}
}

// Without a majority nobody can halt anything, so everything halts as soon as the last state is 30
// seconds old. When all instances start again from their volumes, everything is as it was before, and
// that needs no permission.
func TestMajorityLost(t *testing.T) {
	t.Parallel()
	c := newCluster(t, nil)
	crossings := c.follow(6, false)
	c.insist(anna, "mail/send")
	c.answers(crossings, "mail/send", halted)
	c.answers(crossings, "crm/update", "")
	c.stop("1", "2")
	lost := time.Now()
	c.blind("3")
	c.expect(anna, "orderHalt", "", wish(halts.Tool, "crm/update"), "k14.halted.no_majority")
	c.answers(crossings, "crm/update", unknown)
	if took := time.Since(lost); took < 20*time.Second || took > 35*time.Second {
		t.Errorf("without a majority the last crossing halts after %s", took)
	}
	c.stop("3")
	for _, name := range names {
		c.start(name, nil)
	}
	c.ready(names...)
	c.answers(crossings, "crm/update", "")
	c.answers(crossings, "mail/send", halted)
}

// Without K18 only reading goes on, without K13 nothing does. People can halt all the same, also when
// K03 is away with K13. When K13 is back, it gets what it has missed behind a mark that says so, and
// reading goes on during the observation.
func TestKernelGone(t *testing.T) {
	t.Parallel()
	c := newCluster(t, map[string]string{"EVIDENCE_SILENCE": "15s", "KEYS_SILENCE": "15s"})
	reading, acting := c.follow(3, false), c.follow(3, true)
	c.insist(anna, "mail/send")
	c.network.Cut("k18", true)
	c.answers(acting, "crm/update", halted)
	c.answers(reading, "crm/update", "")
	c.network.Cut("k18", false)
	c.eventually("the halt for the keys is observed", func() (bool, any) {
		found := c.changes()
		return len(found) == 3, found
	})

	c.network.Cut("k13", true)
	c.network.Cut("k03", true)
	c.insist(anna, "files/delete")
	ordered := time.Now()
	c.answers(reading, "crm/update", halted)
	time.Sleep(time.Until(ordered.Add(halts.Patience + time.Second)))
	c.network.Cut("k03", false)
	c.network.Cut("k13", false)
	c.answers(reading, "crm/update", "")
	c.answers(acting, "crm/update", halted)
	want := []string{
		"k14.halt active " + string(anna),
		"k14.halt active" + itself, "k14.release observation" + itself,
		"k14.journal.gap " + itself,
		"k14.halt active " + string(anna),
		"k14.halt active" + itself, "k14.release observation" + itself,
	}
	c.eventually("the evidence chain has everything", func() (bool, any) {
		found := c.changes()
		return slices.Equal(found, want), found
	})
}
