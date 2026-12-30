// Tests of the state that components read, and of its way from the evidence chain (K18 LLD part 2, 4.4
// and 4.5).

package main

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

func TestANewInstallationHasEveryFeatureOff(t *testing.T) {
	catalogue := shipped(t)
	stage := start(t, catalogue)
	features := catalogue.Names()
	for index, name := range features {
		number := int64(index) + 1
		event := stage.hear(number)
		if event.Feature != name || event.Kind != switches.Added || len(event.Areas) != 0 {
			t.Errorf("event of change %d: %+v", number, event)
		}
	}
	got, code := stage.read("k09-retrieval", "k09")
	if code != "" || got.Catalogue != catalogue.Version || got.Version != int64(len(features)) || got.MaxAge != 60 ||
		len(got.States) != 0 {
		t.Errorf("state %+v, %s", got, code)
	}
	if _, code := stage.read("k09-retrieval", "k11"); code != "k18.forbidden.denied" {
		t.Errorf("the features of another component: %q", code)
	}
	stage.run(catalogue)
	if proven := stage.proven(); len(proven) != len(features) {
		t.Errorf("%d entries for %d features after a second start", len(proven), len(features))
	}
}

func TestAChangeInTheChainTakesEffect(t *testing.T) {
	catalogue := shipped(t)
	stage := start(t, catalogue)
	added := int64(len(catalogue.Features))
	stage.write(switches.Entry{
		Feature: booking, Areas: []wire.Area{"trade", "works"}, Kind: switches.Activated, StateVersion: added + 1,
		WarningHash: wire.SHA256([]byte("a warning")), Jurisdictions: []string{"DE", "EE"},
	})
	if event := stage.hear(added + 1); event.Kind != switches.Activated || len(event.Areas) != 2 {
		t.Errorf("event %+v", event)
	}
	stage.write(switches.Entry{
		Feature: booking, Areas: []wire.Area{"trade"}, Kind: switches.Deactivated, StateVersion: added + 2,
	})
	stage.hear(added + 2)
	expected := []switches.Switch{
		{Feature: booking, Area: "trade", State: switches.Off},
		{Feature: booking, Area: "works", State: switches.On},
	}
	stage.Halts.Set(halt.Halt{Scope: halt.Installation})
	if got, code := stage.read("k11", "k11"); code != "" || !slices.Equal(got.States, expected) {
		t.Errorf("state during a halt %+v, %s", got, code)
	}
	if got, code := stage.read("k03", "k03"); code != "" || len(got.States) != 0 || got.Version != added+2 {
		t.Errorf("state of a component that does not enforce the feature %+v, %s", got, code)
	}

	// The next release has no bookings by front agents any more.
	next := *catalogue
	next.Version = "99.0.0"
	next.Features = slices.DeleteFunc(slices.Clone(catalogue.Features), func(one switches.Feature) bool {
		return one.ID == booking
	})
	stage.run(&next)
	proven := stage.proven()
	if last := proven[len(proven)-1]; last.Feature != booking || last.Kind != switches.Deactivated ||
		!slices.Equal(last.Areas, []wire.Area{"works"}) || last.CatalogueVersion != "99.0.0" {
		t.Errorf("last entry %+v", last)
	}
	stage.hear(added + 3)
}

func TestWithoutTheChainNobodyGetsAState(t *testing.T) {
	kernel := trusttest.New(t)
	kernel.Chain.Fail("halted.provider")
	stage := &stage{Kernel: kernel, t: t}
	stage.unit = kernel.Start(component(switches.Shipped), settingsOf(t, kernel.Installation))
	if _, code := stage.read("k11", "k11"); code != "k18.halted.provider" {
		t.Errorf("before the first comparison: %q", code)
	}
	if report := stage.unit.Report(); report.Ready {
		t.Error("the unit is ready although it does not know the state")
	}
	kernel.Chain.Fail("")
	stage.unit.Address()
	kernel.Chain.Fail("halted.provider")
	if got, code := stage.read("k11", "k11"); code != "" || got.Version != int64(len(shipped(t).Features)) {
		t.Errorf("after the first comparison %+v, %q", got, code)
	}
}
