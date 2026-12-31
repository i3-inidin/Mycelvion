// Package unit runs a component in the same way everywhere: it reads the settings every unit has,
// gets the identity from K22, serves the contracts, answers health checks and ends in order. What
// is special about a component is in its Build function.
package unit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
)

const (
	// awaitPause is the time between two attempts while a unit waits for another one at its start.
	awaitPause = time.Second
	// awaitReport is how often a unit that waits for the same reason all the time says so in its log.
	awaitReport = time.Minute
	// authority gives the unit its certificate and says which ones are revoked.
	authority = "k22"
)

// errPartMissing is the reason a unit ends when one of its parts ended before it.
var errPartMissing = errors.New("a part of the unit ended")

// Component describes a unit.
type Component struct {
	// Workload is the name in certificates, e.g. k13 or k09-connector-graph.
	Workload string
	Version  string
	// Catalogue has the errors of the component; without one the unit has only those of every component.
	Catalogue *problem.Catalogue
	// Build reads the unit's own settings, connects what the unit needs and returns its handler,
	// normally with Base.Serve.
	Build func(ctx context.Context, base *Base) (Handler, error)
	// Enrol replaces the enrolment at K22 with a credential. Only K22 itself and tests need it.
	Enrol func(ctx context.Context, name identity.Name, settings *config.Reader) (*identity.Identity, error)
}

// Number returns the number of the component, e.g. k09 for the workload k09-connector-graph.
func (c Component) Number() string {
	number, _, _ := strings.Cut(c.Workload, "-")
	return number
}

// Handler answers the requests of a unit. server.Server is one; K22 has its own, because its errors
// are those of Catenarch.
type Handler interface {
	http.Handler
	// AllowsAnonymous reports whether an operation can be called without a certificate.
	AllowsAnonymous() bool
	// Provides returns the contracts the unit serves.
	Provides() []*contract.Contract
}

// Base is what every unit has when Build runs.
type Base struct {
	Name      identity.Name
	Profile   string
	Settings  *config.Reader
	Identity  *identity.Identity
	Catalogue *problem.Catalogue
	Log       *slog.Logger
	Health    *Health
	// Telemetry takes the unit's own measurements; it may be nil, which its methods accept. Requests
	// and calls are measured without it.
	Telemetry *telemetry.Reporter

	ctx   context.Context
	stop  context.CancelCauseFunc
	tasks sync.WaitGroup
	// lastReport sends what the unit still has to tell when everything else of it has ended.
	lastReport func()
}

// Main runs a component as a process and returns its exit code. With the argument -health it asks
// the running process for its health instead; container images use that as their health check.
func Main(component Component, arguments []string) int {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).
		With("component", component.Workload, "version", component.Version)
	settings := config.New(component.Number(), os.LookupEnv)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(arguments) > 0 && arguments[0] == "-health" {
		if err := probe(ctx, settings); err != nil {
			log.Error("not healthy", "error", err)
			return 1
		}
		return 0
	}
	if err := Run(ctx, component, settings, log); err != nil {
		return 1
	}
	return 0
}

// Run starts a component and serves until the context ends or a part of the unit fails. When it ends
// with an error, the last line of its log says why.
func Run(ctx context.Context, component Component, settings *config.Reader, log *slog.Logger) error {
	if component.Catalogue == nil {
		component.Catalogue = problem.Shared(component.Number())
	}
	ctx, stop := context.WithCancelCause(ctx)
	base := &Base{
		Settings: settings, Catalogue: component.Catalogue, Log: log, Health: newHealth(component),
		ctx: ctx, stop: stop, lastReport: func() {},
	}
	err := base.serve(ctx, component)
	stop(err)
	base.tasks.Wait()
	if cause := context.Cause(ctx); errors.Is(cause, errPartMissing) {
		err = cause
	}
	if err != nil {
		base.Log.Error("ended with an error", "error", err)
	}
	base.lastReport()
	return err
}

// serve goes through the start of a unit and then answers requests.
func (b *Base) serve(ctx context.Context, component Component) error {
	installation := b.Settings.Text("INSTALLATION")
	b.Profile = b.Settings.Text("PROFILE")
	address := b.Settings.Optional("LISTEN", ":8443")
	health := b.Settings.Optional("HEALTH_LISTEN", healthAddress)
	collector := b.collector()
	if err := b.Settings.Err(); err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	name, err := identity.NewName(installation, component.Workload)
	if err != nil {
		return err
	}
	b.Name = name
	ctx = b.observe(ctx, component, collector)
	if err := b.serveHealth(health); err != nil {
		return err
	}
	b.Go("health", b.Health.watch)
	if err := b.enrol(ctx, component); err != nil {
		return err
	}
	b.report(collector)
	return b.answer(ctx, component, address)
}

// answer lets other components in, first to the health of the unit and then to the component as well. It
// ends with the unit.
func (b *Base) answer(ctx context.Context, component Component, address string) error {
	entrance, err := b.newEntrance()
	if err != nil {
		return err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("open listener: %w", err)
	}
	address = listener.Addr().String()
	b.Log.Info("answering other components", "address", address)
	// From here on the base belongs to the build function, so the entrance does not look at it any more.
	settings, log, ended := entrance.tlsSettings(b.Identity), b.Log, make(chan error, 1)
	b.tasks.Go(func() {
		err := server.Listen(ctx, listener, settings, entrance, log)
		b.stop(err)
		ended <- err
	})
	handler, err := component.Build(ctx, b)
	if err := errors.Join(err, b.Settings.Err()); err != nil {
		return fmt.Errorf("start %s: %w", component.Workload, err)
	}
	entrance.open(handler)
	b.Health.started(handler.Provides())
	b.Log.Info("ready", "address", address, "profile", b.Profile)
	return <-ended
}

// Serve returns the server for the unit's contracts, with its catalogue and its measurements, and with
// its log unless the settings have one of their own.
func (b *Base) Serve(settings server.Settings) (Handler, error) {
	settings.Catalogue = b.Catalogue
	if settings.Log == nil {
		settings.Log = b.Log
	}
	catalogue, reports := b.Catalogue, b.Telemetry
	settings.Observe = func(record server.Record) {
		known, _ := catalogue.Entry(record.Code)
		if known.Code == starting {
			// The callers report these calls. Reported by the unit, too, they would make a fault of its start.
			return
		}
		reports.Served(telemetry.Step{
			Operation: record.Operation, Peer: record.Caller, Run: record.Run, Trace: record.Trace,
			Started: record.Started, Duration: record.Duration, Code: record.Code, Origin: record.Origin,
			Alert: known.Alert, Agent: record.Agent,
		})
	}
	return server.New(settings)
}

// enrol gets the unit's identity and keeps it current.
func (b *Base) enrol(ctx context.Context, component Component) error {
	enrol := component.Enrol
	if enrol == nil {
		enrol = enrolAtAuthority
	}
	err := b.Await(ctx, authority, func(ctx context.Context) error {
		own, err := enrol(ctx, b.Name, b.Settings)
		b.Identity = own
		return err
	})
	if err != nil {
		return err
	}
	b.Health.Add("identity", func() error {
		if err := b.Identity.Degraded(); err != nil {
			return b.Catalogue.New("halted.provider", problem.WithProvider(authority), problem.WithCause(err))
		}
		return nil
	})
	b.Go("identity", func(ctx context.Context) error {
		b.Identity.Run(ctx, func(err error) { b.Log.Warn("identity not refreshed", "error", err) })
		return nil
	})
	return nil
}

// Go runs a part of the unit beside the server until the unit ends. A part that ends earlier ends
// the unit: without one of its parts a component must not look healthy.
func (b *Base) Go(name string, part func(ctx context.Context) error) {
	b.tasks.Go(func() {
		if err := part(b.ctx); b.ctx.Err() == nil {
			b.stop(fmt.Errorf("%s: %w", name, errors.Join(errPartMissing, err)))
		}
	})
}

// Await waits at the start until another component can be reached, however long that takes: nobody has to
// start a unit again because something else came later. Only a missing connection or a provider that says
// it is not available yet is waited for; a refusal ends the start at once. The health check shows what the
// unit is waiting for.
func (b *Base) Await(ctx context.Context, name string, attempt func(ctx context.Context) error) error {
	var said string
	var last time.Time
	for {
		err := attempt(ctx)
		if err == nil {
			b.Health.waitsFor("", nil)
			return nil
		}
		if !canPass(err) {
			return fmt.Errorf("%s is needed to start: %w", name, err)
		}
		b.Health.waitsFor(name, err)
		if reason := err.Error(); reason != said || time.Since(last) >= awaitReport {
			said, last = reason, time.Now()
			b.Log.Info("waiting for another component", "waits_for", name, "error", err)
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(awaitPause):
		}
	}
}

// canPass reports whether an error can be over soon without anybody changing something.
func canPass(err error) bool {
	for _, final := range []error{
		identity.ErrUntrusted, identity.ErrRevoked, identity.ErrWrongPeer, identity.ErrBundle, identity.ErrAuthority,
	} {
		if errors.Is(err, final) {
			return false
		}
	}
	if known, isProblem := problem.As(err); isProblem {
		return known.Retryable
	}
	var connection *url.Error
	return errors.As(err, &connection)
}
