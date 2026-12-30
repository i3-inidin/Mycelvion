// Tests of what a unit reports about itself, up to the reason of its end.

package unit

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

// collected stands in for the collector and keeps what it gets.
type collected struct {
	mu   sync.Mutex
	text strings.Builder
}

// ServeHTTP implements http.Handler.
func (c *collected) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, err := io.Copy(&c.text, r.Body); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	_, _ = io.WriteString(w, "{}")
}

func TestUnitReportsUntilItsEnd(t *testing.T) {
	installation, reports, broken := servicetest.New(t), &collected{}, make(chan struct{})
	build := func(_ context.Context, base *Base) (Handler, error) {
		base.Go("forwarder", func(context.Context) error {
			<-broken
			return errors.New("lost its queue")
		})
		return base.Serve(server.Settings{})
	}
	started := launch(t, Component{Enrol: enrolIn(installation), Build: build}, map[string]string{
		"K15_COLLECTOR_ADDRESS": installation.Listen(collectorWorkload, true, reports),
	})
	if report := started.report(t, ready); len(report.Notices) > 0 {
		t.Errorf("a unit with a collector reports %+v", report)
	}
	transport := installation.Identity("k05").Transport("k09")
	defer transport.CloseIdleConnections()
	response, err := (&http.Client{Transport: transport}).Get("https://" + started.address(t) + "/v1/nothing")
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	close(broken)
	if err := <-started.ended; err == nil || !strings.Contains(err.Error(), "lost its queue") {
		t.Errorf("the unit ended with %v", err)
	}
	reports.mu.Lock()
	defer reports.mu.Unlock()
	for _, part := range []string{
		`"mycelvion.k09.ready"`, `"mycelvion.k09.certificate.remaining"`, `"mycelvion.k09.process.memory"`,
		`"mycelvion.k09.requests.duration"`, "ended with an error", "lost its queue",
		`"k09.invalid.not_found"}},{"key":"alert","value":{"stringValue":"none"}}`,
	} {
		if !strings.Contains(reports.text.String(), part) {
			t.Errorf("the unit did not report %s", part)
		}
	}
}

func TestUnitWithoutItsCollectorWorksAndSaysSo(t *testing.T) {
	started := launch(t, Component{}, map[string]string{
		"K15_COLLECTOR_ADDRESS": "https://127.0.0.1:1", "TELEMETRY_INTERVAL": "1s",
	})
	started.report(t, func(report Report) bool {
		said := strings.Join(report.Notices, " ")
		return report.Ready && strings.Contains(said, "telemetry: the collector does not answer")
	})
}
