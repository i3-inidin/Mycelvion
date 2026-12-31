// Tests of the life of a unit: start, waiting, health, and an end that names its reason.

package unit

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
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

// running is a unit under test. It listens on free ports and names them in its log.
type running struct {
	log   *servicetest.Log
	stop  context.CancelFunc
	ended chan error
}

// address returns the address of the contract listener.
func (r *running) address(t *testing.T) string {
	t.Helper()
	return r.log.Attribute(t, "ready", "address")
}

// health returns the address of the health listener.
func (r *running) health(t *testing.T) string {
	t.Helper()
	return r.log.Attribute(t, "answering health checks", "address")
}

// probe asks for the health in the way a container image does.
func (r *running) probe(t *testing.T) error {
	t.Helper()
	return probe(t.Context(), reader(map[string]string{"HEALTH_LISTEN": r.health(t)}))
}

// reader returns settings of k09 with the given values.
func reader(values map[string]string) *config.Reader {
	return config.New("k09", func(name string) (string, bool) {
		value, found := values[strings.TrimPrefix(name, "MYCELVION_K09_")]
		return value, found
	})
}

// launch runs a component on free ports with the settings of its own a test gives it.
func launch(t *testing.T, component Component, own map[string]string) *running {
	t.Helper()
	started := &running{log: servicetest.NewLog(), ended: make(chan error, 1)}
	all := map[string]string{
		"INSTALLATION": "test", "PROFILE": "development",
		"LISTEN": "127.0.0.1:0", "HEALTH_LISTEN": "127.0.0.1:0",
	}
	maps.Copy(all, own)
	component.Workload, component.Version = "k09", "1.2.3"
	if component.Build == nil {
		component.Build = ping
	}
	if component.Enrol == nil {
		component.Enrol = enrolIn(servicetest.New(t))
	}
	ctx, stop := context.WithCancel(context.Background())
	started.stop = stop
	go func() {
		started.ended <- Run(ctx, component, reader(all), slog.New(started.log))
	}()
	t.Cleanup(stop)
	return started
}

// ping builds a component that answers everybody.
func ping(_ context.Context, base *Base) (Handler, error) {
	return base.Serve(server.Settings{Provided: []server.Provided{{
		Contract: contract.MustLoad([]byte(testContract)),
		Handlers: server.Handlers{"ping": func(context.Context, *server.Request) (*server.Answer, error) {
			return server.Empty(http.StatusNoContent), nil
		}},
	}}})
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
		response, err := http.DefaultClient.Get("http://" + r.health(t) + "/readyz")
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
	started := launch(t, Component{Enrol: enrolIn(installation)}, nil)
	report := started.report(t, ready)
	unobserved := len(report.Notices) == 1 && strings.Contains(report.Notices[0], "K15_COLLECTOR_ADDRESS")
	if report.Component != "k09" || report.Version != "1.2.3" || !unobserved {
		t.Errorf("report %+v", report)
	}
	if err := started.probe(t); err != nil {
		t.Errorf("health check of a healthy unit: %v", err)
	}
	transport := installation.Identity("k05").Transport("k09")
	defer transport.CloseIdleConnections()
	response, err := (&http.Client{Transport: transport}).Get("https://" + started.address(t) + "/v1/ping")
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
	if slices.Contains(started.log.Messages(), "answer not sent") {
		t.Error("an answer without a body leaves a warning")
	}
	if err := started.probe(t); err == nil {
		t.Error("health check of an ended unit succeeds")
	}
}

func TestANoticeDoesNotEndReadiness(t *testing.T) {
	health := newHealth(Component{Workload: "k09"})
	health.started(nil)
	health.AddNotice("events", func() error { return errors.New("not connected") })
	if report := health.Report(); !report.Ready || len(report.Notices) != 1 {
		t.Errorf("a unit with a notice reports %+v", report)
	}
	health.Add("database", func() error { return errors.New("not reachable") })
	if report := health.Report(); report.Ready || len(report.Reasons) != 1 {
		t.Errorf("a unit without its database reports %+v", report)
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
	}, nil)
	started.report(t, func(report Report) bool {
		return !report.Ready && strings.Contains(strings.Join(report.Reasons, " "), "starting k22")
	})
	if err := started.probe(t); err == nil {
		t.Error("health check of a waiting unit succeeds")
	}
	close(available)
	started.report(t, ready)
}

// Nobody starts a unit again because something else came an hour later, and its log stays readable.
func TestUnitWaitsForAsLongAsItTakes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log, begun := servicetest.NewLog(), time.Now()
		base := &Base{Log: slog.New(log), Health: newHealth(Component{Workload: "k09"})}
		err := base.Await(t.Context(), "k22", func(context.Context) error {
			if time.Since(begun) < time.Hour {
				return &url.Error{Op: "Get", URL: "https://k22", Err: errors.New("connection refused")}
			}
			return nil
		})
		if err != nil {
			t.Errorf("the unit gives up: %v", err)
		}
		if said := len(log.Messages()); said != 60 {
			t.Errorf("the unit says %d times in an hour that it waits, not once a minute", said)
		}
	})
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
			case err := <-launch(t, component, nil).ended:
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
	}}, nil)
	started.report(t, ready)
	close(broken)
	err := <-started.ended
	if err == nil || !strings.Contains(err.Error(), "forwarder") || !strings.Contains(err.Error(), "lost its queue") {
		t.Errorf("the end does not name its reason: %v", err)
	}
}

func TestAPartWaitsUntilTheUnitIsReady(t *testing.T) {
	base := &Base{Health: newHealth(Component{Workload: "k09"})}
	ended, end := context.WithCancel(t.Context())
	end()
	if err := base.Ready(ended); !errors.Is(err, context.Canceled) {
		t.Errorf("a unit that is starting is ready: %v", err)
	}
	base.Health.started(nil)
	if err := base.Ready(t.Context()); err != nil {
		t.Error(err)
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
