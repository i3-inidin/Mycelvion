package main

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/announcements"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/revocations/revocationstest"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/signals"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// K19 revokes the open action tokens of what is halted. As long as it cannot, the halt and the health
// report say so.
func TestRevocations(t *testing.T) {
	kernel := trusttest.New(t)
	k19 := revocationstest.Start(t, kernel)
	i := startWith(t, kernel, map[string]string{"K19_ADDRESS": k19.Address})
	k19.Fail("unavailable.not_built")
	id := i.expect(anna, "orderHalt", "", wish(halts.Tool, "mail-gateway"), "active").ID
	i.reports([]string{"revocations"}, "revocations: 1 wait for k19, the oldest for ")
	if found := i.expect(anna, "getHalt", id, nil, "active"); !open(found) {
		t.Errorf("follow-ups without K19: %+v", found.FollowUps)
	}
	k19.Fail("")
	i.reports([]string{"revocations"})
	if found := i.expect(anna, "getHalt", id, nil, "active"); open(found) {
		t.Errorf("follow-ups with K19: %+v", found.FollowUps)
	}
	orders := k19.Orders()
	if len(orders) != 1 {
		t.Fatalf("K19 was asked for %+v", orders)
	}
	want := revocationstest.Order{
		Scope: "tool", Target: "mail-gateway", Reason: "halt", Run: orders[0].Run, Caller: "k14",
	}
	if orders[0] != want {
		t.Errorf("K19 was asked for %+v, expected %+v", orders[0], want)
	}
}

// Every change gets into the evidence chain and on the event transport. What happens while K13 is away
// gets there afterwards, and the health report says how much waits.
func TestJournal(t *testing.T) {
	kernel := trusttest.New(t)
	carrier := eventstest.Start(t, kernel.Installation, transport.Unit{
		Workload: "k14", Publishes: announcements.Contract,
		Watches: []transport.Follow{{Provider: signals.EvidenceEvents, Subject: signals.Heartbeats}},
		Follows: []transport.Follow{{Provider: signals.QualityEvents, Subject: signals.Findings}},
	})
	i := startWith(t, kernel, carrier.Settings())
	first := i.expect(anna, "orderHalt", "", wish(halts.Tool, "mail-gateway"), "active")
	i.expect(bert, "releaseHalt", first.ID, consent(first), "observation")
	i.chained("k14.halt active "+string(anna), "k14.release observation "+string(bert))
	i.eventually("both events are on the transport", func() (bool, any) {
		stored := carrier.Stored(t, "k14")
		return stored == 2, stored
	})

	kernel.Chain.Fail("halted.provider")
	i.expect(anna, "orderHalt", "", wish(halts.Tool, "crm-gateway"), "active")
	i.reports([]string{"journal"}, "journal: ")
	kernel.Chain.Fail("")
	i.chained("k14.halt active "+string(anna), "k14.release observation "+string(bert),
		"k14.halt active "+string(anna))
	i.reports([]string{"journal"})
}

// itself is the end of a change that K14 has made without people.
const itself = " " + string(halts.Itself)

// chained waits until the evidence chain has these changes by people, in this order.
func (i *installation) chained(want ...string) {
	i.Helper()
	i.eventually("the entries "+strings.Join(want, ", "), func() (bool, any) {
		found := slices.DeleteFunc(i.changes(), func(change string) bool {
			return strings.HasSuffix(change, itself)
		})
		return slices.Equal(found, want), found
	})
}

// changes returns the entries of K14 in the evidence chain: their types, what changed, and who did it.
func (i *installation) changes() []string {
	i.Helper()
	var found []string
	for _, entry := range i.kernel.Chain.Entries("") {
		var fields struct {
			Change string `json:"change"`
		}
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			i.Fatal(err)
		}
		if entry.Source == "k14" {
			found = append(found, entry.Type+" "+fields.Change+" "+string(entry.Principal))
		}
	}
	return found
}

// open reports whether the only follow-up of a halt is not done yet.
func open(halt halts.Halt) bool {
	return len(halt.FollowUps) != 1 || halt.FollowUps[0].Done.IsZero()
}
