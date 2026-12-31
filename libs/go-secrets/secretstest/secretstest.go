// Package secretstest plays the credentials of K18 for the tests of a component. It serves the real
// contract over real connections; which credentials there are is up to the test. Nothing here runs outside
// of tests.
package secretstest

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-secrets"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	component, workload = "k18", "k18-secrets"
	// keep is the number of seconds for which a unit may keep a value.
	keep     = 3600
	patience = 20 * time.Second
)

// Publisher is the unit whose rights the stand-in needs to tell changes.
var Publisher = transport.Unit{Workload: workload, Publishes: secrets.Events}

// stored is a credential. Without a value it is destroyed.
type stored struct {
	version int
	value   string
}

// Vault stands in for K18. It has no credential until the test stores one.
type Vault struct {
	// Address is where units ask for their credentials.
	Address string

	t            *testing.T
	installation *servicetest.Installation
	bus          *events.Bus

	mu      sync.Mutex
	known   map[string]stored
	failure string
	reads   int
}

// New starts the stand-in. It ends with the test.
func New(t *testing.T, installation *servicetest.Installation) *Vault {
	t.Helper()
	made := &Vault{t: t, installation: installation, known: map[string]stored{}}
	made.Address = installation.Serve(workload, server.Settings{
		Catalogue: servicetest.Catalogue(t, component),
		Provided: []server.Provided{{
			Contract: secrets.Contract, Handlers: server.Handlers{"readSecretValue": made.read},
		}},
		Verifier: &callctx.Verifier{Keys: noKeys},
	})
	return made
}

// noKeys lets the stand-in refuse every token: nobody administers credentials here.
func noKeys(context.Context) (jose.KeySet, error) {
	return jose.KeySet{}, nil
}

// Settings returns the setting with which a unit finds the stand-in.
func (v *Vault) Settings() map[string]string {
	return map[string]string{"K18_SECRETS_ADDRESS": v.Address}
}

// Announce tells every later change over an event transport, as K18 does. The transport must know the unit
// Publisher. Without it a unit learns of a change when it reads the credential again.
func (v *Vault) Announce(carrier *eventstest.Transport) {
	v.t.Helper()
	connect := func(_ context.Context, base *unit.Base) (err error) {
		v.bus, err = events.Connect(base, secrets.Events)
		return err
	}
	if _, err := unittest.Run(v.t, v.installation, workload, carrier.Settings(), connect); err != nil {
		v.t.Fatal(err)
	}
	for end := time.Now().Add(patience); v.bus.Fault() != nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			v.t.Fatalf("the stand-in cannot tell changes: %v", v.bus.Fault())
		}
	}
}

// Set stores a new value under a reference, secret/<unit>/<name>.
func (v *Vault) Set(ref, value string) {
	v.t.Helper()
	v.mu.Lock()
	next := stored{v.known[ref].version + 1, value}
	change := "rotated"
	if v.known[ref].value == "" {
		change = "created"
	}
	v.known[ref] = next
	v.mu.Unlock()
	v.tell(ref, next.version, change)
}

// Destroy ends a credential. Nobody gets its value any more.
func (v *Vault) Destroy(ref string) {
	v.t.Helper()
	v.mu.Lock()
	last := v.known[ref].version
	v.known[ref] = stored{version: last}
	v.mu.Unlock()
	v.tell(ref, last, "destroyed")
}

// Fail lets every question fail with a reason such as halted.evidence; an empty reason ends that.
func (v *Vault) Fail(reason string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.failure = reason
}

// Reads returns how often a unit has asked for a value.
func (v *Vault) Reads() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.reads
}

// tell publishes a change, if the stand-in is connected to an event transport.
func (v *Vault) tell(ref string, version int, change string) {
	v.t.Helper()
	parts := strings.Split(ref, "/")
	if len(parts) != 3 || parts[0] != "secret" {
		v.t.Fatalf("%q is no reference to a credential", ref)
	}
	if v.bus == nil {
		return
	}
	event, err := v.bus.New(wire.NewID(), "k18.secret.changed", map[string]any{
		"owner": parts[1], "name": parts[2], "version": version, "change": change,
	})
	if err != nil {
		v.t.Fatal(err)
	}
	if err := v.bus.Publish(v.t.Context(), event); err != nil {
		v.t.Fatal(err)
	}
}

// read gives a unit its own credential. Everybody else gets the answer for one that does not exist.
func (v *Vault) read(_ context.Context, request *server.Request) (*server.Answer, error) {
	failures := servicetest.Catalogue(v.t, component)
	v.mu.Lock()
	defer v.mu.Unlock()
	v.reads++
	if v.failure != "" {
		return nil, failures.New(v.failure)
	}
	ref := "secret/" + request.Path["owner"] + "/" + request.Path["name"]
	found := v.known[ref]
	if found.value == "" || request.Path["owner"] != request.Call.Caller {
		return nil, failures.New("invalid.not_found")
	}
	return server.JSON(http.StatusOK, map[string]any{
		"ref": ref + "@" + strconv.Itoa(found.version), "kind": "other", "value": found.value, "cache_max_s": keep,
	}), nil
}
