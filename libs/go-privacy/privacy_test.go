// Tests of the library with a real database, a real event transport, a simulated holder and a stand-in
// for K17.

package privacy_test

import (
	"maps"
	"os"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage is the simulated holder, running, with the stand-in for K17.
type stage struct {
	*privacytest.Simulation

	kernel *trusttest.Kernel
	k17    *privacytest.K17
	unit   *trusttest.Unit
}

func start(t *testing.T) *stage {
	t.Helper()
	made := &stage{Simulation: &privacytest.Simulation{}, kernel: trusttest.New(t)}
	carrier := eventstest.Start(t, made.kernel.Installation, privacytest.Publisher, transport.Unit{
		Workload: "k16", Follows: []transport.Follow{{Provider: privacy.Events, Subject: privacy.Subject}},
	})
	made.k17 = privacytest.Start(t, made.kernel.Installation, carrier, "k16")
	settings := storetest.Settings(t, made.kernel.Installation)
	maps.Copy(settings, carrier.Settings())
	maps.Copy(settings, made.k17.Settings())
	settings["TELEMETRY_INTERVAL"] = "1s"
	made.unit = made.kernel.Start(made.Component(), settings)
	made.unit.Address()
	return made
}

func TestAHolderCarriesOutWhatK17Asks(t *testing.T) {
	made := start(t)
	privacytest.Check(t, made.kernel.Installation, made.kernel.Collector, made.k17, privacytest.Component{
		Workload: "k16", Address: made.unit.Address(), Contract: privacytest.Budget,
		Report: made.unit.Report, Give: made.Give, Has: made.Has,
	})
}

// A request that the controller refuses before the component could act is dropped.
func TestARefusedRequestIsDropped(t *testing.T) {
	made, person := start(t), privacytest.Somebody()
	made.Give(t, person)
	made.k17.Fail(true)
	request := made.k17.Open(t, privacy.Erasure, person)
	privacytest.AwaitNotice(t, made.unit.Report, true)
	made.k17.Reject(t, request)
	privacytest.AwaitNotice(t, made.unit.Report, false)
	made.k17.Fail(false)
	if said := made.k17.Confirmed(t, made.k17.Open(t, privacy.Access, person), 1); said.Result != "done" {
		t.Errorf("after the refused erasure there is %q", said.Result)
	}
	if !made.Has(t, person) {
		t.Error("the component carries out what the controller has refused")
	}
}
