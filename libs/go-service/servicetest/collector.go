// Stand-in for the collector of K15: it keeps what the units report, so that a test sees what leaves
// a unit and what does not.

package servicetest

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
)

const (
	collectorWorkload = "k15-collector"
	reportTime        = 20 * time.Second
)

// Collector takes measurements, steps and log lines.
type Collector struct {
	// Address is where the stand-in listens.
	Address string

	mu      sync.Mutex
	reports map[string]*strings.Builder
}

// StartCollector starts the stand-in. A unit with these settings reports to it every second.
func (i *Installation) StartCollector() (*Collector, map[string]string) {
	i.t.Helper()
	collector := &Collector{reports: map[string]*strings.Builder{}}
	collector.Address = i.Listen(collectorWorkload, true, collector)
	return collector, map[string]string{"K15_COLLECTOR_ADDRESS": collector.Address, "TELEMETRY_INTERVAL": "1s"}
}

// ServeHTTP implements http.Handler: it answers as OTLP over HTTP asks for.
func (c *Collector) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	peer, _ := identity.Peer(r.TLS)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reports[peer.Component] == nil {
		c.reports[peer.Component] = &strings.Builder{}
	}
	if _, err := io.Copy(c.reports[peer.Component], r.Body); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	_, _ = io.WriteString(w, "{}")
}

// Reported returns everything a workload has reported so far, in the JSON form of OTLP.
func (c *Collector) Reported(workload string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reports[workload] == nil {
		return ""
	}
	return c.reports[workload].String()
}

// Await waits until a workload has reported every part, such as the name of a measurement.
func (c *Collector) Await(t *testing.T, workload string, parts ...string) {
	t.Helper()
	for end := time.Now().Add(reportTime); ; time.Sleep(50 * time.Millisecond) {
		said := c.Reported(workload)
		missing := slices.DeleteFunc(slices.Clone(parts), func(part string) bool {
			return strings.Contains(said, part)
		})
		if len(missing) == 0 {
			return
		}
		if time.Now().After(end) {
			t.Errorf("%s did not report %q", workload, missing)
			return
		}
	}
}
