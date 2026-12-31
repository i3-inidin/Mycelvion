// Tests of the library with a real database, a real event transport, a simulated holder and a stand-in
// for K17.

package privacy_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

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

	kernel   *trusttest.Kernel
	k17      *privacytest.K17
	unit     *trusttest.Unit
	settings map[string]string
}

func start(t *testing.T) *stage {
	t.Helper()
	return play(t, &privacytest.Simulation{})
}

// play runs a simulated holder that the test has made.
func play(t *testing.T, simulation *privacytest.Simulation) *stage {
	t.Helper()
	made := &stage{Simulation: simulation, kernel: trusttest.New(t)}
	carrier := eventstest.Start(t, made.kernel.Installation, privacytest.Publisher, transport.Unit{
		Workload: "k16", Follows: []transport.Follow{{Provider: privacy.Events, Subject: privacy.Subject}},
	})
	made.k17 = privacytest.Start(t, made.kernel.Installation, carrier, "k16")
	settings := storetest.Settings(t, made.kernel.Installation)
	maps.Copy(settings, carrier.Settings())
	maps.Copy(settings, made.k17.Settings())
	settings["TELEMETRY_INTERVAL"] = "1s"
	made.settings = settings
	made.unit = made.kernel.Start(made.Component(), settings)
	made.unit.Address()
	return made
}

func TestAHolderCarriesOutWhatK17Asks(t *testing.T) {
	for name, open := range map[string]string{
		"which finds everything":       "",
		"which cannot look for a part": "nobody has looked for the person in letters",
	} {
		t.Run(name, func(t *testing.T) {
			made := play(t, &privacytest.Simulation{Open: open})
			privacytest.Check(t, made.kernel.Installation, made.kernel.Collector, made.k17, privacytest.Component{
				Workload: "k16", Address: made.unit.Address(), Contract: privacytest.Budget,
				Report: made.unit.Report, Give: made.Give, Has: made.Has, LeavesOpen: open != "",
			})
		})
	}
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

// A request that K17 does not know any more can have been refused as well as not. So nothing is erased, and the health
// report says that it waits.
func TestNothingIsErasedForARequestThatK17DoesNotKnow(t *testing.T) {
	made, person := start(t), privacytest.Somebody()
	made.Give(t, person)
	made.k17.OpenUnknown(t, privacy.Erasure, person)
	privacytest.AwaitNotice(t, made.unit.Report, true)
	if said := made.k17.Confirmed(t, made.k17.Open(t, privacy.Access, person), 1); said.Result != "done" {
		t.Errorf("after the unknown erasure there is %q", said.Result)
	}
	if !made.Has(t, person) {
		t.Error("the component erases for a request that K17 does not know")
	}
}

// A unit that tells people how their requests have ended hears of every end once it can note it, also of
// a request that it had nothing to do with.
func TestAUnitHearsHowRequestsEnd(t *testing.T) {
	heard, failed := make(chan privacy.End, 2), false
	made := play(t, &privacytest.Simulation{Ended: func(_ context.Context, _ pgx.Tx, end privacy.End) error {
		if !failed {
			failed = true
			return errors.New("the first time fails")
		}
		heard <- end
		return nil
	}})
	person := privacytest.Somebody()
	completed, rejected := made.k17.Open(t, privacy.Access, person), made.k17.Open(t, privacy.Objection, person)
	made.k17.Complete(t, completed)
	made.k17.Reject(t, rejected)
	for _, wanted := range []privacy.End{
		{Request: completed, Kind: privacy.Access, Subject: person},
		{Request: rejected, Kind: privacy.Objection, Subject: person, Rejected: true},
	} {
		select {
		case got := <-heard:
			if got.Event == "" || time.Since(got.At).Abs() > time.Minute {
				t.Errorf("the end %+v has no event or a wrong time", got)
			}
			wanted.Event, wanted.At = got.Event, got.At
			if got != wanted {
				t.Errorf("heard %+v instead of %+v", got, wanted)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("nobody says how the request %s has ended", wanted.Request)
		}
	}
}
