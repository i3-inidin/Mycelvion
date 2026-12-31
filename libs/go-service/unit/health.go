// Health of a unit on the loopback interface: is it alive, is it ready, and which version is it.
// Nothing here is reachable from outside the unit, so it needs no certificate.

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
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

const (
	healthAddress = "127.0.0.1:8081"
	healthTimeout = 3 * time.Second
	// readyPause lies between two looks at whether a unit is ready.
	readyPause = 100 * time.Millisecond
)

// Health knows whether a unit can do its work.
type Health struct {
	mu       sync.Mutex
	workload string
	version  string
	starting bool
	waiting  string
	provided []Version
	checks   []check
	notices  []check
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

// Report is the answer to a readiness check.
type Report struct {
	Component string   `json:"component"`
	Version   string   `json:"version"`
	Ready     bool     `json:"ready"`
	Reasons   []string `json:"reasons,omitempty"`
	// Notices are faults that need an administrator although the unit still does its work.
	Notices []string `json:"notices,omitempty"`
}

// newHealth creates the health of a unit that is starting.
func newHealth(component Component) *Health {
	return &Health{workload: component.Workload, version: component.Version, starting: true}
}

// Add registers a condition for readiness.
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

// waitsFor records the component the start is waiting for; empty means none.
func (h *Health) waitsFor(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.waiting = name
}

// Report checks all conditions.
func (h *Health) Report() Report {
	h.mu.Lock()
	checks, notices, starting, waiting := slices.Clone(h.checks), slices.Clone(h.notices), h.starting, h.waiting
	h.mu.Unlock()
	report := Report{Component: h.workload, Version: h.version}
	if starting {
		report.Reasons = append(report.Reasons, strings.TrimSpace("starting "+waiting))
	}
	report.Reasons = append(report.Reasons, failing(checks)...)
	report.Notices = failing(notices)
	report.Ready = len(report.Reasons) == 0
	return report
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

// failing returns the reasons of all conditions that do not hold.
func failing(checks []check) []string {
	var reasons []string
	for _, each := range checks {
		if err := each.run(); err != nil {
			reasons = append(reasons, each.name+": "+err.Error())
		}
	}
	return reasons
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
