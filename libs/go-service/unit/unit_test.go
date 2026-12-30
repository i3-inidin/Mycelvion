// Tests of the life of a unit: start, waiting, health, and an end that names its reason.

package unit

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

const testContract = `{"contract": "k09.test.v1", "version": "0.1.0", "consumers": ["all"], "operations": [
 {"id": "ping", "method": "GET", "path": "/v1/ping", "security": [], "parameters": [], "request": null,
  "responses": {"204": {}}}]}`

// running is a unit under test with its two addresses.
type running struct {
	address, health string
	settings        *config.Reader
	stop            context.CancelFunc
	ended           chan error
}

// freeAddress returns a loopback address nobody listens on.
func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().String()
}

// launch runs a component with its own addresses.
func launch(t *testing.T, component Component) *running {
	t.Helper()
	started := &running{address: freeAddress(t), health: freeAddress(t), ended: make(chan error, 1)}
	values := map[string]string{
		"MYCELVION_K09_INSTALLATION": "test", "MYCELVION_K09_PROFILE": "development",
		"MYCELVION_K09_LISTEN": started.address, "MYCELVION_K09_HEALTH_LISTEN": started.health,
		"MYCELVION_K09_START_WAIT": "20s",
	}
	started.settings = config.New("k09", func(name string) (string, bool) {
		value, found := values[name]
		return value, found
	})
	component.Workload, component.Version, component.Catalogue = "k09", "1.2.3", servicetest.Catalogue(t, "k09")
	if component.Build == nil {
		component.Build = func(_ context.Context, base *Base) (Handler, error) {
			return base.Serve(server.Settings{Provided: []server.Provided{{
				Contract: contract.MustLoad([]byte(testContract)),
				Handlers: server.Handlers{"ping": func(context.Context, *server.Request) (*server.Answer, error) {
					return server.Empty(http.StatusNoContent), nil
				}},
			}}})
		}
	}
	if component.Enrol == nil {
		component.Enrol = enrolIn(servicetest.New(t))
	}
	ctx, stop := context.WithCancel(context.Background())
	started.stop = stop
	go func() {
		started.ended <- Run(ctx, component, started.settings, slog.New(slog.DiscardHandler))
	}()
	t.Cleanup(stop)
	return started
}

// enrolment is the type of Component.Enrol.
type enrolment = func(context.Context, identity.Name, *config.Reader) (*identity.Identity, error)

// enrolIn returns an enrolment at the authority of a test installation.
func enrolIn(installation *servicetest.Installation) enrolment {
	return func(_ context.Context, name identity.Name, _ *config.Reader) (*identity.Identity, error) {
		return installation.Identity(name.Component), nil
	}
}

// report asks for the readiness until a condition holds.
func (r *running) report(t *testing.T, holds func(Report) bool) Report {
	t.Helper()
	var last Report
	for range 100 {
		response, err := http.DefaultClient.Get("http://" + r.health + "/readyz")
		if err == nil {
			err = json.UnmarshalRead(response.Body, &last)
			_ = response.Body.Close()
		}
		if err == nil && holds(last) {
			return last
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the unit never reached the expected state, last report %+v", last)
	return last
}

func ready(report Report) bool { return report.Ready }

func TestUnitServesAndEndsInOrder(t *testing.T) {
	installation := servicetest.New(t)
	started := launch(t, Component{Enrol: enrolIn(installation)})
	report := started.report(t, ready)
	if report.Component != "k09" || report.Version != "1.2.3" {
		t.Errorf("report %+v", report)
	}
	if err := probe(t.Context(), Component{}, started.settings, nil); err != nil {
		t.Errorf("health check of a healthy unit: %v", err)
	}
	transport := installation.Identity("k05").Transport("k09")
	defer transport.CloseIdleConnections()
	response, err := (&http.Client{Transport: transport}).Get("https://" + started.address + "/v1/ping")
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Errorf("status %d", response.StatusCode)
	}
	started.stop()
	if err := <-started.ended; err != nil {
		t.Errorf("ordered end gave %v", err)
	}
	if err := probe(t.Context(), Component{}, started.settings, nil); err == nil {
		t.Error("health check of an ended unit succeeds")
	}
}

func TestUnitWaitsForAMissingComponentAndSaysSo(t *testing.T) {
	installation, attempts, available := servicetest.New(t), 0, make(chan struct{})
	started := launch(t, Component{
		Enrol: func(ctx context.Context, name identity.Name, settings *config.Reader) (*identity.Identity, error) {
			attempts++
			if attempts == 1 {
				return nil, &url.Error{Op: "Get", URL: "https://k22", Err: errors.New("connection refused")}
			}
			<-available
			return enrolIn(installation)(ctx, name, settings)
		},
	})
	started.report(t, func(report Report) bool {
		return !report.Ready && strings.Contains(strings.Join(report.Reasons, " "), "starting k22")
	})
	if err := probe(t.Context(), Component{}, started.settings, nil); err == nil {
		t.Error("health check of a waiting unit succeeds")
	}
	close(available)
	started.report(t, ready)
}

func TestRefusedStartEndsAtOnce(t *testing.T) {
	for name, component := range map[string]Component{
		"enrolment refused": {Enrol: func(context.Context, identity.Name, *config.Reader) (*identity.Identity, error) {
			return nil, identity.ErrAuthority
		}},
		"settings missing": {Build: func(_ context.Context, base *Base) (Handler, error) {
			base.Settings.Text("SOMETHING")
			return base.Serve(server.Settings{})
		}},
		"build fails": {Build: func(context.Context, *Base) (Handler, error) {
			return nil, errors.New("no database")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			select {
			case err := <-launch(t, component).ended:
				if err == nil {
					t.Error("the unit ended without an error")
				}
			case <-time.After(10 * time.Second):
				t.Error("the unit still runs")
			}
		})
	}
}

func TestUnitEndsWhenOneOfItsPartsEnds(t *testing.T) {
	broken := make(chan struct{})
	started := launch(t, Component{Build: func(_ context.Context, base *Base) (Handler, error) {
		base.Go("forwarder", func(context.Context) error {
			<-broken
			return errors.New("lost its queue")
		})
		return base.Serve(server.Settings{})
	}})
	started.report(t, ready)
	close(broken)
	err := <-started.ended
	if err == nil || !strings.Contains(err.Error(), "forwarder") || !strings.Contains(err.Error(), "lost its queue") {
		t.Errorf("the end does not name its reason: %v", err)
	}
}

func TestHealthStaysOnTheLoopbackInterface(t *testing.T) {
	base := &Base{ctx: t.Context(), Health: newHealth(Component{})}
	for _, address := range []string{"0.0.0.0:0", "192.0.2.1:80", "localhost:0", "8081"} {
		if err := base.serveHealth(address); err == nil {
			t.Errorf("health is served on %s", address)
		}
	}
}
