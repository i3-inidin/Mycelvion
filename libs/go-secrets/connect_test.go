// Tests of the connection of a unit, with the stand-in for K18 and a real event transport.

package secrets_test

import (
	"context"
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-secrets"
	"github.com/i3-inidin/Mycelvion/libs/go-secrets/secretstest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
)

const (
	workload = "k10-adapter"
	mainRef  = "secret/k10-adapter/main"
	patience = 20 * time.Second
	// none is the answer to a call that needs a credential which K18 does not have.
	none = "k10.unavailable.credential"
)

// watching is a unit with credentials, with its rights on the event transport.
var watching = transport.Unit{Workload: workload, Watches: []transport.Follow{secrets.Watched}}

// catalogue has the errors of a component that holds credentials.
func catalogue(t *testing.T) *problem.Catalogue {
	t.Helper()
	entries := append(problem.Shared("k10").Entries(), problem.Entry{
		Code: "unavailable.credential", Status: 503, Title: "Not available at the moment", Reaction: "abort",
	})
	text, err := json.Marshal(map[string]any{"contract": "k10.errors.v1", "errors": entries})
	if err != nil {
		t.Fatal(err)
	}
	return problem.MustLoad("k10", text)
}

// holder is what a unit under test keeps.
type holder struct {
	t      *testing.T
	store  *secrets.Store
	health *unit.Health
}

// run starts a unit that holds credentials and returns the error that ended its start.
func run(
	t *testing.T, installation *servicetest.Installation, failures *problem.Catalogue, settings ...map[string]string,
) (*holder, error) {
	t.Helper()
	all := map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"}
	for _, each := range settings {
		maps.Copy(all, each)
	}
	made := &holder{t: t}
	_, err := unittest.Run(t, installation, workload, all, func(_ context.Context, base *unit.Base) error {
		base.Catalogue, made.health = failures, base.Health
		bus, err := events.Connect(base, nil)
		if err != nil {
			return err
		}
		made.store, err = secrets.Connect(base, bus)
		return err
	})
	return made, err
}

// get returns a credential for a new call, or the code of the problem.
func (h *holder) get(ref string) string {
	h.t.Helper()
	value, err := h.store.Value(servicetest.Run(h.t), ref)
	if failure, known := problem.As(err); known {
		return failure.Code
	}
	if err != nil {
		h.t.Errorf("no problem of the component: %v", err)
	}
	return value
}

// connected reports whether the unit hears the events of K18.
func (h *holder) connected() bool {
	return !slices.ContainsFunc(h.health.Report().Notices, func(notice string) bool {
		return strings.HasPrefix(notice, "events: ")
	})
}

// eventually waits until something is the case.
func eventually(t *testing.T, what string, holds func() bool) {
	t.Helper()
	for end := time.Now().Add(patience); !holds(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not there: %s", what)
		}
	}
}

func TestAUnitFollowsItsCredential(t *testing.T) {
	installation := servicetest.New(t)
	carrier := eventstest.Start(t, installation, secretstest.Publisher, watching)
	k18 := secretstest.New(t, installation)
	k18.Announce(carrier)
	k18.Set(mainRef, "first")
	made, err := run(t, installation, catalogue(t), carrier.Settings(), k18.Settings())
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "a connection to the events", made.connected)
	if first, second := made.get(mainRef), made.get(mainRef); first != "first" || second != first || k18.Reads() != 1 {
		t.Errorf("%q and %q after %d reads", first, second, k18.Reads())
	}
	k18.Set(mainRef, "second")
	eventually(t, "the new value", func() bool { return made.get(mainRef) == "second" })
	k18.Destroy(mainRef)
	eventually(t, "the end of the credential", func() bool { return made.get(mainRef) == none })
	k18.Set(mainRef, "third")
	eventually(t, "a value after the end", func() bool { return made.get(mainRef) == "third" })
}

func TestAUnitWorksWithoutK18(t *testing.T) {
	installation := servicetest.New(t)
	k18 := secretstest.New(t, installation)
	k18.Set(mainRef, "first")
	k18.Set("secret/k11-adapter-http/crm", "of somebody else")
	k18.Fail("halted.evidence")
	made, err := run(t, installation, catalogue(t), k18.Settings())
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "a unit that is ready", func() bool { return made.health.Report().Ready })
	if got := made.get(mainRef); got != "k10.halted.keys" {
		t.Errorf("without K18: %q", got)
	}
	k18.Fail("")
	eventually(t, "the value after the halt", func() bool { return made.get(mainRef) == "first" })
	for _, each := range []string{"secret/k10-adapter/unknown", "secret/k11-adapter-http/crm"} {
		if got := made.get(each); got != none {
			t.Errorf("%s: %q", each, got)
		}
	}
}

func TestAMistakeEndsTheStart(t *testing.T) {
	installation := servicetest.New(t)
	_, err := run(t, installation, catalogue(t))
	if err == nil || !strings.Contains(err.Error(), "K18_SECRETS_ADDRESS") {
		t.Errorf("without the address of k18: %v", err)
	}
	_, err = run(t, installation, problem.Shared("k10"), secretstest.New(t, installation).Settings())
	if err == nil || !strings.Contains(err.Error(), "unavailable.credential") {
		t.Errorf("a component without the error: %v", err)
	}
}
