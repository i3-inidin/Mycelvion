// Stand-in for the collector of K15: it keeps what the units report, so that a test sees what leaves
// a unit and what does not.

package trusttest

import (
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
)

// Collector takes measurements, steps and log lines.
type Collector struct {
	// Address is where the stand-in listens.
	Address string

	mu      sync.Mutex
	reports map[string]*strings.Builder
}

// startCollector starts the stand-in.
func startCollector(kernel *Kernel) *Collector {
	kernel.t.Helper()
	collector := &Collector{reports: map[string]*strings.Builder{}}
	collector.Address = kernel.Listen("k15-collector", true, collector)
	return collector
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
