// A test against the collector of OpenTelemetry itself: it must understand what a unit sends.

package telemetry_test

import (
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/containertest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
)

const (
	collectorImage = "otel/opentelemetry-collector:0.167.0@sha256:" +
		"5aa3a4501ec3748a48ec7bc1558ce8803d8250f3f859cd8fbc789f3f771dac83"
	// configuration lets the collector write everything it understands into its log.
	configuration = `{
	  "receivers": {"otlp": {"protocols": {"http": {"endpoint": "0.0.0.0:4318"}}}},
	  "exporters": {"debug": {"verbosity": "detailed"}},
	  "service": {
	    "telemetry": {"metrics": {"level": "none"}},
	    "pipelines": {
	      "metrics": {"receivers": ["otlp"], "exporters": ["debug"]},
	      "traces": {"receivers": ["otlp"], "exporters": ["debug"]},
	      "logs": {"receivers": ["otlp"], "exporters": ["debug"]}
	    }
	  }
	}`
)

func TestCollectorUnderstandsAllMessages(t *testing.T) {
	collector, err := containertest.Run(containertest.Program{
		Image: collectorImage, Port: 4318, Files: map[string][]byte{"configuration.json": []byte(configuration)},
		Arguments: []string{"--config=/input/configuration.json"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := collector.Remove(); err != nil {
			t.Error(err)
		}
	})
	reporter, call := newReporter(), callctx.NewCall("answer-question")
	reporter.Counter("answers.given", "{answer}", telemetry.Outcome).Add(41, "evidenced")
	trace := call.Trace.Next()
	reporter.Served(telemetry.Step{
		Operation: "askQuestion", Peer: "k01", Run: string(call.Run), Trace: trace, Started: time.Now(),
		Duration: 300 * time.Millisecond, Code: "k05.unavailable.provider",
	})
	log := slog.New(reporter.Handler(slog.NewJSONHandler(io.Discard, nil)))
	log.Warn("request answered", "status", 503, "trace", trace.ID)
	expected := []string{
		"mycelvion.k05.answers.given", "Value: 41", "Str(evidenced)", "Cumulative",
		"mycelvion.k05.requests.duration", "Count: 1", "Sum: 0.3", "ExplicitBounds #12: 60",
		trace.ID, trace.Span, call.Trace.Span, "askQuestion", "Server", "k05.unavailable.provider",
		"Str(request answered)", "Warn(13)", "Int(503)", "Str(k05-assistant)",
	}
	deliver := telemetry.Over(&http.Client{Timeout: 5 * time.Second}, "http://"+collector.Address)
	go reporter.Run(t.Context(), time.Second, deliver)
	missing := expected
	for range 150 {
		understood := collector.Log()
		missing = slices.DeleteFunc(slices.Clone(expected), func(part string) bool {
			return strings.Contains(understood, part)
		})
		if len(missing) == 0 {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Errorf("the collector did not understand %q (failure %v); its log:\n%s",
		missing, reporter.Failure(), collector.Log())
}
