// Tests of what K15 can ask the unit about itself.

package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/api"
)

func TestTheStateFollowsTheHealthReport(t *testing.T) {
	broken, noticed := []string{"database: down"}, []string{"events: no connection"}
	for _, each := range []struct {
		report unit.Report
		want   string
	}{
		{unit.Report{Ready: true}, "ready"},
		{unit.Report{Ready: true, Notices: noticed}, "degraded"},
		{unit.Report{Reasons: broken, Notices: noticed}, "halted"},
	} {
		answer, err := api.Health(func() unit.Report { return each.report })["health"](t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if said, _ := answer.Body.(map[string]string); len(said) != 1 || said["state"] != each.want {
			t.Errorf("after %+v the unit says %v", each.report, answer.Body)
		}
	}
}

// how asks the unit how it is, and returns its state or the code of the refusal.
func (s *stage) how(calls *client.Client) string {
	s.t.Helper()
	var said struct {
		State string `json:"state"`
	}
	if _, code := s.send(calls, "health", client.Input{}, &said); code != "" {
		return code
	}
	return said.State
}

func TestOnlyK15LearnsHowTheUnitIs(t *testing.T) {
	stage := start(t)
	// The address is that of a unit that is ready, so nobody can ask for it during the outage.
	provider := client.Provider{Workload: "k05", Address: stage.unit.Address(), Contract: api.Assistant}
	k15 := stage.Client("k15", provider, nil)
	is := func(state string) func() bool { return func() bool { return stage.how(k15) == state } }
	// There is no event transport in these tests.
	stage.wait("a unit that works, but lacks something", is("degraded"))
	if got := stage.how(stage.Client("k01", provider, nil)); got != "forbidden.edge" {
		t.Errorf("K01 gets %q", got)
	}
	stage.Halts.Set(halt.Halt{Scope: halt.Installation})
	stage.wait("the halt", is("halted.halt"))
	stage.Halts.Set()
	stage.wait("the end of the halt", is("degraded"))
	storetest.Outage(t, func() { stage.wait("a unit without its database", is("halted")) })
}
