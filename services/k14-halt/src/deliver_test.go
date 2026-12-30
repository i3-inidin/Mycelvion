package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/revocations/revocationstest"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// K19 revokes the open action tokens of what is halted. As long as it cannot, the halt and the health
// report say so.
func TestRevocations(t *testing.T) {
	kernel := trusttest.New(t)
	k19 := revocationstest.Start(t, kernel)
	i := startWith(t, kernel, map[string]string{"K19_ADDRESS": k19.Address})
	k19.Fail("unavailable.not_built")
	id := i.expect(anna, "orderHalt", "", wish(halts.Tool, "mail/send"), "active").ID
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
		Scope: "tool", Target: "mail/send", Reason: "halt", Run: orders[0].Run, Purpose: "system.revocations",
	}
	if orders[0] != want {
		t.Errorf("K19 was asked for %+v, expected %+v", orders[0], want)
	}
}

// open reports whether the only follow-up of a halt is not done yet.
func open(halt halts.Halt) bool {
	return len(halt.FollowUps) != 1 || halt.FollowUps[0].Done.IsZero()
}
