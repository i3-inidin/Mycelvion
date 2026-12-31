// Health of a unit: is it ready, since when, and why not. On the loopback interface everybody can ask
// for it, and also whether the unit is alive and which version it is: nothing there is reachable from
// outside the unit, so it needs no certificate. What other components learn is in entrance.go.

package unit

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	healthAddress = "127.0.0.1:8081"
	healthTimeout = 3 * time.Second
	// healthPause is the time between two looks at the conditions when nobody asks.
	healthPause = 10 * time.Second
	// readyPause lies between two looks of somebody who waits until the unit is ready.
	readyPause = 100 * time.Millisecond
)

// Health knows whether a unit can do its work.
type Health struct {
	mu       sync.Mutex
	workload string
	version  string
	starting bool
	// waiting names what the start waits for, and lacking is why; both are empty when it does not wait.
	waiting  string
	lacking  error
	provided []Version
	checks   []check
	notices  []check
	// next is the look at the conditions that begins as soon as the one before it has ended; everybody who
	// asks until then gets its answer.
	next    func() Report
	looking sync.Mutex
	// ready is what the last look has found, and since is when it has found something else than the one
	// before. Only looks use them.
	ready bool
	since time.Time
}

// check is one named condition; it returns nil or the reason why it does not hold.
type check struct {
	name string
	run  func() error
}

// Version names a contract and its version.
type Version struct {
	Contract string `json:"contract"`
	Version  string `json:"version"`
}

// State is what a unit tells other components about its health (contract k18.unit-health.v1).
type State struct {
	Ready bool `json:"ready"`
	// Since is when the unit has noticed that it is ready, or that it is not any more.
	Since wire.Timestamp `json:"since"`
	// WaitsFor are the components without which the unit is not ready. A unit that is not ready and names
	// nobody has a reason of its own.
	WaitsFor []Missing `json:"waits_for,omitempty"`
}

// Missing is a component that a unit waits for.
type Missing struct {
	// Component is the name in its certificate, e.g. k13 or k18-database.
	Component string `json:"component"`
	// Code is what the unit answers its own callers because of that.
	Code string `json:"code"`
}

// Report is the answer to a readiness check on the machine of the unit.
type Report struct {
	Component string `json:"component"`
	Version   string `json:"version"`
	State
	Reasons []string `json:"reasons,omitempty"`
	// Notices are faults that need an administrator although the unit still does its work.
	Notices []string `json:"notices,omitempty"`
}

// newHealth creates the health of a unit that is starting.
func newHealth(component Component) *Health {
	return &Health{
		workload: component.Workload, version: component.Version, starting: true, since: time.Now(),
	}
}

// Add registers a condition for readiness. When the reason is the failure of another component, the error
// holds a problem that names it (problem.WithProvider).
func (h *Health) Add(name string, run func() error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.checks = append(h.checks, check{name, run})
}

// AddNotice registers a condition that does not decide about readiness, e.g. the way to the event
// transport: a unit works without it, but somebody has to know.
func (h *Health) AddNotice(name string, run func() error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.notices = append(h.notices, check{name, run})
}

// started ends the start and records what the unit provides.
func (h *Health) started(provided []*contract.Contract) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.starting = false
	for _, each := range provided {
		h.provided = append(h.provided, Version{each.Name, each.Version})
	}
}

// waitsFor records what the start is waiting for and why; an empty name means nothing.
func (h *Health) waitsFor(name string, lacking error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.waiting, h.lacking = name, lacking
}

// Report checks all conditions. A condition can take seconds when the component that it asks is away, so
// all who ask meanwhile share one more look instead of making one each.
func (h *Health) Report() Report {
	h.mu.Lock()
	if h.next == nil {
		h.next = sync.OnceValue(h.look)
	}
	look := h.next
	h.mu.Unlock()
	return look()
}

// look checks all conditions, when nobody else does.
func (h *Health) look() Report {
	h.looking.Lock()
	defer h.looking.Unlock()
	h.mu.Lock()
	h.next = nil
	checks, notices, starting := slices.Clone(h.checks), slices.Clone(h.notices), h.starting
	report := Report{Component: h.workload, Version: h.version}
	if starting {
		report.Reasons = append(report.Reasons, strings.TrimSpace("starting "+h.waiting))
		report.miss(h.lacking)
	}
	h.mu.Unlock()
	for _, each := range checks {
		if err := each.run(); err != nil {
			report.Reasons = append(report.Reasons, each.name+": "+err.Error())
			report.miss(err)
		}
	}
	for _, each := range notices {
		if err := each.run(); err != nil {
			report.Notices = append(report.Notices, each.name+": "+err.Error())
		}
	}
	report.Ready = len(report.Reasons) == 0
	if report.Ready != h.ready {
		h.ready, h.since = report.Ready, time.Now()
	}
	report.Since = wire.At(h.since)
	return report
}

// miss adds the components whose failure an error tells.
func (r *Report) miss(err error) {
	for _, lacking := range problem.Lacking(err) {
		missing := Missing{Component: lacking.Provider, Code: lacking.Code}
		if !slices.Contains(r.WaitsFor, missing) {
			r.WaitsFor = append(r.WaitsFor, missing)
		}
	}
}

// watch looks at the conditions until the unit ends, so that it knows since when it is ready or not,
// even if nobody asks.
func (h *Health) watch(ctx context.Context) error {
	for {
		h.Report()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(healthPause):
		}
	}
}

// Ready waits until the unit is ready for the first time. A part that works on its own begins then: before
// that it does not know the halt state, and everything it tried would fail.
func (b *Base) Ready(ctx context.Context) error {
	for !b.Health.Report().Ready {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(readyPause):
		}
	}
	return nil
}

// ServeHTTP answers /livez, /readyz and /version.
func (h *Health) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	status, body := http.StatusOK, any(nil)
	switch r.URL.Path {
	case "/livez":
		body = map[string]bool{"alive": true}
	case "/readyz":
		report := h.Report()
		body = report
		if !report.Ready {
			status = http.StatusServiceUnavailable
		}
	case "/version":
		h.mu.Lock()
		body = map[string]any{"component": h.workload, "version": h.version, "contracts": slices.Clone(h.provided)}
		h.mu.Unlock()
	default:
		status, body = http.StatusNotFound, map[string]string{"error": "not found"}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The only reader is on the same machine; when it is gone there is nobody left to tell.
	_ = json.MarshalWrite(w, body, json.Deterministic(true))
}

// serveHealth opens the health listener. It accepts loopback addresses only.
func (b *Base) serveHealth(address string) error {
	host, _, err := net.SplitHostPort(address)
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		return errors.New("the health listener must be on a loopback address")
	}
	listener, err := (&net.ListenConfig{}).Listen(b.ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("open health listener: %w", err)
	}
	b.Log.Info("answering health checks", "address", listener.Addr().String())
	web := &http.Server{Handler: b.Health, ReadTimeout: healthTimeout, WriteTimeout: healthTimeout}
	b.Go("health listener", func(ctx context.Context) error {
		end := context.AfterFunc(ctx, func() { _ = web.Close() })
		defer end()
		return web.Serve(listener)
	})
	return nil
}

// probe asks the running unit whether it is ready.
func probe(ctx context.Context, settings *config.Reader) error {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	address := "http://" + settings.Optional("HEALTH_LISTEN", healthAddress) + "/readyz"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return fmt.Errorf("prepare health check: %w", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("ask for health: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	reasons, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil {
		return fmt.Errorf("read health: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("not ready: %s", strings.TrimSpace(string(reasons)))
	}
	return nil
}
