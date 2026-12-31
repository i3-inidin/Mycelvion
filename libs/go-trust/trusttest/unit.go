// Units under test: a component runs as it does in production, only with free ports, an identity
// from the test's authority, and the stand-ins as its trust kernel.

package trusttest

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

// readyWait bounds how long a test waits until a unit is ready.
const readyWait = 30 * time.Second

// Unit is a running component.
type Unit struct {
	// Log keeps the messages of the unit.
	Log *servicetest.Log

	t     *testing.T
	stop  context.CancelFunc
	ended chan error
}

// Start runs a component until the test ends. It gets the settings every unit has, the addresses of
// the stand-ins, and the given ones, by their names without the prefix.
func (k *Kernel) Start(component unit.Component, settings map[string]string) *Unit {
	k.t.Helper()
	all := map[string]string{
		"INSTALLATION": "test", "PROFILE": "development", "LISTEN": "127.0.0.1:0", "HEALTH_LISTEN": "127.0.0.1:0",
		"K02_ADDRESS": k.Issuer.Address, "K03_ADDRESS": k.Rules.Address, "K13_ADDRESS": k.Chain.Address,
		"K14_ADDRESS": k.Halts.Address, "K18_ADDRESS": k.Vault.Address, "ISSUER": k.Issuer.Address,
		"K15_COLLECTOR_ADDRESS": k.Collector.Address,
	}
	maps.Copy(all, settings)
	if component.Enrol == nil {
		component.Enrol = func(_ context.Context, name identity.Name, _ *config.Reader) (*identity.Identity, error) {
			return k.Authority.Identity(k.t.Context(), name.Component)
		}
	}
	prefix := "MYCELVION_" + strings.ToUpper(component.Number()) + "_"
	reader := config.New(component.Number(), func(name string) (string, bool) {
		value, found := all[strings.TrimPrefix(name, prefix)]
		return value, found
	})
	ctx, stop := context.WithCancel(context.Background())
	started := &Unit{Log: servicetest.NewLog(), t: k.t, stop: stop, ended: make(chan error, 1)}
	go func() { started.ended <- unit.Run(ctx, component, reader, slog.New(started.Log)) }()
	k.t.Cleanup(stop)
	return started
}

// Address waits until the unit is ready and returns where it serves its contracts.
func (u *Unit) Address() string {
	u.t.Helper()
	address := u.Log.Attribute(u.t, "ready", "address")
	var last unit.Report
	for end := time.Now().Add(readyWait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if last = u.Report(); last.Ready {
			return "https://" + address
		}
	}
	u.t.Fatalf("the unit does not get ready: %v", last.Reasons)
	return ""
}

// Report returns what the unit says about its readiness.
func (u *Unit) Report() unit.Report {
	u.t.Helper()
	var report unit.Report
	response, err := http.Get("http://" + u.Log.Attribute(u.t, "answering health checks", "address") + "/readyz")
	if err != nil {
		u.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if err := json.UnmarshalRead(response.Body, &report); err != nil {
		u.t.Fatal(err)
	}
	return report
}

// Stop ends the unit and returns the error it ended with.
func (u *Unit) Stop() error {
	u.stop()
	return u.Wait()
}

// Wait returns the error a unit ends with by itself.
func (u *Unit) Wait() error {
	u.t.Helper()
	select {
	case err := <-u.ended:
		return err
	case <-time.After(readyWait):
		u.t.Fatal("the unit still runs")
		return nil
	}
}
