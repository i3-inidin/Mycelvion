package main

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/revocations/revocationstest"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// The answers of a crossing to a call that is halted, and to every call while it does not know what is.
const (
	halted  = "k09.halted.halt"
	unknown = "k09.halted.halt_state"
)

// most is how long an order may take to have its effect (K14 LLD 3.2).
const most = 2 * time.Second

// An order counts at every crossing within two seconds, whichever instance takes it and whichever one a
// crossing has asked, and K19 has revoked the action tokens as soon. The test writes down how long it
// takes, so no other cluster runs beside it.
func TestReach(t *testing.T) {
	const orders = 50
	c := planCluster(t, nil)
	k19 := revocationstest.Start(t, c.kernel)
	c.special["K19_ADDRESS"] = k19.Address
	c.form()
	crossings := c.follow(9, false)
	var refused, revoked []time.Duration
	for number := range orders {
		tool := fmt.Sprintf("tool-%d", number)
		reached := make([]time.Duration, len(crossings)+1)
		var waiting sync.WaitGroup
		ordered := time.Now()
		for index, each := range crossings {
			waiting.Go(func() { reached[index] = passed(ordered, func() bool { return each.answer(tool) == halted }) })
		}
		waiting.Go(func() {
			reached[len(crossings)] = passed(ordered, func() bool { return len(k19.Orders()) > number })
		})
		c.expect([]wire.Pseudonym{anna, bert}[number%2], "orderHalt", "", wish(halts.Tool, tool), "active")
		waiting.Wait()
		refused = append(refused, reached[:len(crossings)]...)
		revoked = append(revoked, reached[len(crossings)])
	}
	c.within(fmt.Sprintf("%d orders until each of %d crossings halts", orders, len(crossings)), refused)
	c.within(fmt.Sprintf("%d orders until K19 has revoked", orders), revoked)
}

// passed waits until something holds, and returns how long that is after the start. It gives up when that
// is far too late.
func passed(start time.Time, holds func() bool) time.Duration {
	for !holds() && time.Since(start) < 5*most {
		time.Sleep(time.Millisecond)
	}
	return time.Since(start)
}

// within writes down how long something took and checks that it was never too long.
func (c *cluster) within(what string, times []time.Duration) {
	c.Helper()
	slices.Sort(times)
	last := times[len(times)-1].Round(time.Millisecond)
	c.Logf("%s: half within %s, 99 of 100 within %s, the last after %s", what,
		times[len(times)/2].Round(time.Millisecond), times[len(times)*99/100].Round(time.Millisecond), last)
	if last > most {
		c.Errorf("%s: the last after %s, at most %s are allowed", what, last, most)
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
	c.insist(anna, "mail-gateway")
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
	c.expect(bert, "orderHalt", "", wish(halts.Tool, "crm-gateway"), "k14.halted.provider")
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
	c.insist(anna, "mail-gateway")
	c.answers(crossings, "mail-gateway", halted)
	c.answers(crossings, "crm-gateway", "")
	c.stop("1", "2")
	lost := time.Now()
	c.blind("3")
	c.expect(anna, "orderHalt", "", wish(halts.Tool, "crm-gateway"), "k14.halted.no_majority")
	c.answers(crossings, "crm-gateway", unknown)
	if took := time.Since(lost); took < 20*time.Second || took > 35*time.Second {
		t.Errorf("without a majority the last crossing halts after %s", took)
	}
	c.stop("3")
	for _, name := range names {
		c.start(name, nil)
	}
	c.ready(names...)
	c.answers(crossings, "crm-gateway", "")
	c.answers(crossings, "mail-gateway", halted)
}

// Without K02 components keep getting the halts, because that needs only certificates. People can halt
// for one more minute: as long as K14 knows what K02 has revoked, and with a remembered role, because
// K03 cannot be asked for anybody. K21 and the watchers halt all the same.
func TestIdentityGone(t *testing.T) {
	t.Parallel()
	c := newCluster(t, map[string]string{"EVIDENCE_SILENCE": "15s"})
	crossings := c.follow(6, false)
	c.unharmed(crossings)
	c.insist(anna, "mail-gateway")
	c.network.Cut("k02", true)
	gone := time.Now()
	c.expect(anna, "orderHalt", "", wish(halts.Tool, "file-gateway"), "active")
	c.expect(bert, "orderHalt", "", wish(halts.Tool, "crm-gateway"), "k14.halted.provider")
	time.Sleep(time.Until(gone.Add(time.Minute)))
	c.expect(anna, "orderHalt", "", wish(halts.Tool, "crm-gateway"), "k14.halted.provider")
	c.rule("crm-export")
	c.answers(crossings, "crm-export", halted)
	c.answers(crossings, "crm-gateway", "")

	c.network.Cut("k13", true)
	c.answers(crossings, "crm-gateway", halted)
	c.network.Cut("k13", false)
	c.network.Cut("k02", false)
	c.answers(crossings, "crm-gateway", "")
	c.insist(bert, "crm-gateway")
}

// K14 waits for nobody: it starts while all others are away. Every component gets the halts, and K14 stops
// by itself what cannot work, until the others are there.
func TestFirstOfAll(t *testing.T) {
	t.Parallel()
	c := planCluster(t, map[string]string{"EVIDENCE_SILENCE": "15s", "KEYS_SILENCE": "15s"})
	others := []string{"k02", "k03", "k13", "k18"}
	for _, name := range others {
		c.network.Cut(name, true)
	}
	c.form()
	reading, acting := c.follow(3, false), c.follow(3, true)
	c.answers(reading, "crm-gateway", halted)
	for _, name := range others {
		c.network.Cut(name, false)
	}
	c.answers(reading, "crm-gateway", "")
	c.answers(acting, "crm-gateway", halted)
	c.insist(anna, "mail-gateway")
	c.answers(reading, "mail-gateway", halted)
}

// Without K18 only reading goes on, without K13 nothing does. People can halt all the same, also when
// K03 is away with K13. When K13 is back, it gets what it has missed behind a mark that says so, and
// reading goes on during the observation.
func TestKernelGone(t *testing.T) {
	t.Parallel()
	c := newCluster(t, map[string]string{"EVIDENCE_SILENCE": "15s", "KEYS_SILENCE": "15s"})
	reading, acting := c.follow(3, false), c.follow(3, true)
	c.insist(anna, "mail-gateway")
	c.network.Cut("k18", true)
	c.answers(acting, "crm-gateway", halted)
	c.answers(reading, "crm-gateway", "")
	c.network.Cut("k18", false)
	c.eventually("the halt for the keys is observed", func() (bool, any) {
		found := c.changes()
		return len(found) == 3, found
	})

	c.network.Cut("k13", true)
	c.network.Cut("k03", true)
	gone := time.Now()
	c.insist(anna, "file-gateway")
	ordered := time.Now()
	c.answers(reading, "crm-gateway", halted)
	took := time.Since(gone).Round(100 * time.Millisecond)
	if t.Logf("without K13 every crossing halts after %s", took); took > 20*time.Second {
		t.Error("K14 should have waited for 15 s, and 3 s more at most")
	}
	time.Sleep(time.Until(ordered.Add(halts.Patience + time.Second)))
	c.network.Cut("k03", false)
	c.network.Cut("k13", false)
	c.answers(reading, "crm-gateway", "")
	c.answers(acting, "crm-gateway", halted)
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
