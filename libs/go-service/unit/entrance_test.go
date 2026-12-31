// Tests of what other components learn from a unit that does not work yet, and who may ask.

package unit

import (
	"context"
	"crypto/tls"
	"net/http"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

// visited is a unit under test with the others of its installation.
type visited struct {
	*running
	t            *testing.T
	installation *servicetest.Installation
	address      string
}

// visit runs a component and returns as soon as others can come in.
func visit(t *testing.T, build func(ctx context.Context, base *Base) (Handler, error)) *visited {
	t.Helper()
	installation := servicetest.New(t)
	started := launch(t, Component{Enrol: enrolIn(installation), Build: build}, nil)
	address := "https://" + started.log.Attribute(t, "answering other components", "address")
	return &visited{running: started, t: t, installation: installation, address: address}
}

// state asks for the health as another component does.
func (v *visited) state(caller string) (State, error) {
	v.t.Helper()
	calls := v.installation.Client(caller, client.Provider{
		Workload: "k09", Address: v.address, Contract: HealthContract,
	}, nil)
	var said State
	_, err := calls.Call(servicetest.Run(v.t), "getUnitHealth", client.Input{}, &said)
	return said, err
}

// ping calls the component and returns the status and the code of the error, if there is one.
func (v *visited) ping(transport *http.Transport) (status int, code string, err error) {
	v.t.Helper()
	defer transport.CloseIdleConnections()
	request, err := http.NewRequestWithContext(v.t.Context(), http.MethodGet, v.address+"/v1/ping", nil)
	if err != nil {
		v.t.Fatal(err)
	}
	callctx.NewCall("operations").Write(request.Header)
	response, err := (&http.Client{Transport: transport}).Do(request)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < http.StatusBadRequest {
		return response.StatusCode, "", nil
	}
	received, err := problem.Read(response)
	if err != nil {
		v.t.Fatal(err)
	}
	return response.StatusCode, received.Code, nil
}

// stranger returns the connection of somebody without a certificate.
func stranger() *http.Transport {
	return &http.Transport{TLSClientConfig: &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, //nolint:gosec // the test looks only at what the unit asks of the caller
	}}
}

// late builds a component that waits for its database until the database is there.
func late(there <-chan struct{}) func(ctx context.Context, base *Base) (Handler, error) {
	return func(ctx context.Context, base *Base) (Handler, error) {
		err := base.Await(ctx, "database", func(context.Context) error {
			select {
			case <-there:
				return nil
			default:
				return base.Catalogue.New("unavailable.provider", problem.WithProvider("k18-database"))
			}
		})
		if err != nil {
			return nil, err
		}
		return ping(ctx, base)
	}
}

func TestAUnitSaysWhomItWaitsForAtItsStart(t *testing.T) {
	there := make(chan struct{})
	unit := visit(t, late(there))
	unit.report(t, func(report Report) bool { return len(report.WaitsFor) > 0 })
	waiting, err := unit.state("k18-installer")
	want := []Missing{{Component: "k18-database", Code: "k09.unavailable.provider"}}
	if err != nil || waiting.Ready || !slices.Equal(waiting.WaitsFor, want) {
		t.Fatalf("the unit says %+v, %v", waiting, err)
	}
	close(there)
	unit.report(t, ready)
	working, err := unit.state("k15-anomaly")
	if err != nil || !working.Ready || !working.Since.After(waiting.Since.Time) || working.WaitsFor != nil {
		t.Errorf("the unit says %+v, %v", working, err)
	}
}

func TestNobodyGetsThroughBeforeTheComponentIsThere(t *testing.T) {
	there := make(chan struct{})
	unit := visit(t, late(there))
	status, code, err := unit.ping(unit.installation.Identity("k05").Transport("k09"))
	if err != nil || status != http.StatusServiceUnavailable || code != "k09.unavailable.starting" {
		t.Errorf("K05 gets %d, %q, %v", status, code, err)
	}
	if status, _, err := unit.ping(stranger()); err == nil {
		t.Errorf("somebody without a certificate gets %d before the component has said that it lets them in", status)
	}
	close(there)
	unit.report(t, ready)
	if status, code, err := unit.ping(stranger()); err != nil || status != http.StatusNoContent {
		t.Errorf("somebody without a certificate gets %d, %q, %v", status, code, err)
	}
}

func TestOnlyInstallerAndMonitoringLearnTheHealth(t *testing.T) {
	unit := visit(t, nil)
	for _, caller := range []string{"k05", "k09", "k18"} {
		_, err := unit.state(caller)
		if received, found := client.Received(err); !found || received.Code != "k09.forbidden.edge" {
			t.Errorf("%s gets %v", caller, err)
		}
	}
}
