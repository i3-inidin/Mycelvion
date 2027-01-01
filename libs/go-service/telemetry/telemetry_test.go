// Tests of what leaves a unit and, above all, of what does not.

package telemetry_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
)

const person = "p-01hv5w7q3k8y2m4n6r9t0b1c2d"

// newReporter returns the reporter of a unit of K05.
func newReporter() *telemetry.Reporter {
	return telemetry.New(telemetry.Source{Installation: "test", Workload: "k05-assistant", Version: "1.2.3"})
}

// send lets a reporter send everything it holds. The answer to each message is the given error.
func send(t *testing.T, reporter *telemetry.Reporter, answer error) map[string]string {
	t.Helper()
	ended, end := context.WithCancel(t.Context())
	end()
	messages := map[string]string{}
	reporter.Run(ended, time.Hour, func(_ context.Context, path string, message []byte) error {
		messages[path] += string(message)
		return answer
	})
	return messages
}

// contains checks that a message holds all parts.
func contains(t *testing.T, message string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(message, part) {
			t.Errorf("%s is missing in %s", part, message)
		}
	}
}

func TestMeasurementsCarryTheirNameAndValues(t *testing.T) {
	reporter := newReporter()
	actions := reporter.Counter("actions.executed", "{action}", telemetry.Tool, telemetry.Outcome)
	actions.Add(2, "mail", "done")
	actions.Add(1, "mail", "done")
	reporter.Gauge("waiting", "{message}").Set(7)
	reporter.Timer("thinking", telemetry.Model).Record(200*time.Millisecond, "small-1")
	contains(t, send(t, reporter, nil)["/v1/metrics"],
		`{"key":"service.name","value":{"stringValue":"k05-assistant"}}`, `"mycelvion.k05.actions.executed"`,
		`"asInt":"3"`, `{"key":"tool","value":{"stringValue":"mail"}}`, `"mycelvion.k05.waiting"`, `"asDouble":7`,
		`"mycelvion.k05.thinking"`, `"count":"1"`, `"sum":0.2`,
		`"bucketCounts":["0","0","0","0","0","0","0","0","1","0"`)
}

func TestNobodyRepeatsAnOldLevel(t *testing.T) {
	reporter := newReporter()
	waiting := reporter.Gauge("waiting", "{message}", telemetry.Kind)
	waiting.Set(7, "mail")
	waiting.Forget()
	if message := send(t, reporter, nil)["/v1/metrics"]; strings.Contains(message, "waiting") {
		t.Errorf("a level that nobody knows is in %s", message)
	}
	waiting.Set(8, "mail")
	contains(t, send(t, reporter, nil)["/v1/metrics"], `"mycelvion.k05.waiting"`, `"asDouble":8`)
}

func TestTextsAndPeopleAreNoValues(t *testing.T) {
	reporter := newReporter()
	for _, value := range []string{"What does the contract say?", person, "jo@example.org", strings.Repeat("a", 200)} {
		reporter.Counter("questions", "{question}", telemetry.TaskType).Add(1, value)
	}
	reporter.Counter("questions", "{question}", telemetry.TaskType).Add(1, "too", "many")
	reporter.Counter("questions", "{question}", telemetry.Area).Add(1, "other-attributes")
	message := send(t, reporter, nil)["/v1/metrics"]
	contains(t, message, `"mycelvion.k05.telemetry.lost"`, `"asInt":"6"`)
	for _, never := range []string{"contract say", person, "example.org", "aaaa", "mycelvion.k05.questions"} {
		if strings.Contains(message, never) {
			t.Errorf("%q left the unit", never)
		}
	}
}

// K15 has alerts and dashboards that rely on what the contract says about a measurement.
func TestAMeasurementIsWhatTheContractSays(t *testing.T) {
	reporter := newReporter()
	reporter.Gauge("outbox.age", "ms", telemetry.Kind).Set(1, "events")
	reporter.Counter("notices", "{notice}").Add(1)
	reporter.Gauge("database.connections", "{connection}").Set(1)
	reporter.Gauge("ready", "{unit}").Set(1)
	message := send(t, reporter, nil)["/v1/metrics"]
	contains(t, message, `"mycelvion.k05.telemetry.lost"`, `"asInt":"3"`, `"mycelvion.k05.ready"`)
	for _, never := range []string{"outbox.age", "notices", "database.connections"} {
		if strings.Contains(message, never) {
			t.Errorf("%s has left the unit although it is not what the contract says", never)
		}
	}
}

func TestStepsFormOneTrace(t *testing.T) {
	reporter := newReporter()
	call := callctx.NewCall("answer-question")
	reporter.Served(telemetry.Step{
		Operation: "askQuestion", Peer: "k01", Run: string(call.Run), Trace: call.Trace, Started: time.Now(),
		Duration: time.Second, Code: "k05.unavailable.provider", Origin: "k09.internal.unexpected", Alert: "warning",
	})
	next := call.Trace.Next()
	reporter.Called(telemetry.Step{
		Operation: "search", Peer: "k09", Run: string(call.Run), Trace: next, Started: time.Now(),
	})
	reporter.Served(telemetry.Step{Operation: "unknown", Started: time.Now(), Code: "k05.invalid.not_found"})
	messages := send(t, reporter, nil)
	if strings.Contains(messages["/v1/metrics"], "refusals") {
		t.Error("an error without an agent counts as the refusal of one")
	}
	contains(t, messages["/v1/traces"],
		`"traceId":"`+call.Trace.ID+`","spanId":"`+call.Trace.Span+`","name":"askQuestion","kind":2`,
		`"spanId":"`+next.Span+`","parentSpanId":"`+call.Trace.Span+`","name":"search","kind":3`,
		`"status":{"code":2,"message":"k05.unavailable.provider"}`, "k09.internal.unexpected")
	contains(t, messages["/v1/metrics"], `"mycelvion.k05.requests.duration"`, `"mycelvion.k05.calls.duration"`,
		`{"key":"code","value":{"stringValue":"ok"}}`,
		`"k05.unavailable.provider"}},{"key":"alert","value":{"stringValue":"warning"}}`,
		`"k05.invalid.not_found"}},{"key":"alert","value":{"stringValue":"page"}}`)
}

func TestWhatAgentsDidNotGetIsCounted(t *testing.T) {
	const agent = "a-01hv5w7q3k8y2m4n6r9t0b1c2d"
	reporter := newReporter()
	reporter.Served(telemetry.Step{Operation: "askQuestion", Agent: agent})
	reporter.Served(telemetry.Step{Operation: "askQuestion", Agent: agent, Code: "k05.forbidden.denied"})
	reporter.Refused(agent, "mail", "mail.send", "k05.forbidden.denied")
	reporter.Refused(agent, "mail", "mail.send", "k05.forbidden.denied")
	named := func(tool, kind string) string {
		pair := func(name, value string) string {
			return `{"key":"` + name + `","value":{"stringValue":"` + value + `"}}`
		}
		return `[` + strings.Join([]string{
			pair("agent", agent), pair("tool", tool), pair("action_type", kind), pair("code", "k05.forbidden.denied"),
		}, ",") + `]`
	}
	message := send(t, reporter, nil)["/v1/metrics"]
	contains(t, message, `"mycelvion.k05.refusals"`, named("", ""), named("mail", "mail.send"))
	if strings.Count(message, `"asInt":"1"`) != 1 || strings.Count(message, `"asInt":"2"`) != 1 {
		t.Errorf("not one refusal without a tool and two with one: %s", message)
	}
}

func TestLogKeepsToTheListAndCoversPeople(t *testing.T) {
	reporter, written := newReporter(), &bytes.Buffer{}
	log := slog.New(reporter.Handler(slog.NewJSONHandler(written, nil))).
		With("component", "k05", "question", "private words")
	log.Warn("request answered", "operation", "askQuestion", "status", 503, "answer", "more private words",
		"error", fmt.Errorf("nobody like %s, ask jo.doe@example.org", person))
	for where, line := range map[string]string{
		"container": written.String(), "collector": send(t, reporter, nil)["/v1/logs"],
	} {
		contains(t, line, "request answered", "askQuestion", "503", "nobody like [person], ask [person]",
			`"question,answer"`)
		for _, never := range []string{"private words", person, "example.org"} {
			if strings.Contains(line, never) {
				t.Errorf("%q is in the line for the %s: %s", never, where, line)
			}
		}
	}
}

func TestUnitWithoutACollectorWorksTheSame(t *testing.T) {
	reporter := telemetry.From(t.Context())
	reporter.Counter("actions.executed", "{action}").Add(1)
	waiting := reporter.Gauge("waiting", "{message}")
	waiting.Set(1)
	waiting.Forget()
	reporter.Served(telemetry.Step{Operation: "askQuestion"})
	reporter.Before(func() { t.Error("a report was prepared") })
	written := &bytes.Buffer{}
	slog.New(reporter.Handler(slog.NewJSONHandler(written, nil))).Info("ready", "question", "private words")
	if line := written.String(); !strings.Contains(line, "ready") || strings.Contains(line, "private words") {
		t.Errorf("the log says %s", line)
	}
	if err := reporter.Failure(); err != nil {
		t.Error(err)
	}
}

func TestWhatDidNotArriveIsSentAgain(t *testing.T) {
	reporter, down := newReporter(), errors.New("not reachable")
	slog.New(reporter.Handler(slog.NewJSONHandler(io.Discard, nil))).Info("ready")
	send(t, reporter, down)
	if err := reporter.Failure(); !errors.Is(err, down) {
		t.Errorf("the failure is %v", err)
	}
	contains(t, send(t, reporter, telemetry.ErrRefused)["/v1/logs"], "ready")
	if send(t, reporter, nil)["/v1/logs"] != "" {
		t.Error("a line that the collector refuses is sent again")
	}
	if err := reporter.Failure(); err != nil {
		t.Errorf("the failure stays: %v", err)
	}
}

func TestTheAnswerSaysWhetherToSendAgain(t *testing.T) {
	for status, again := range map[int]bool{
		http.StatusBadRequest: false, http.StatusForbidden: false, http.StatusInternalServerError: false,
		http.StatusTooManyRequests: true, http.StatusBadGateway: true, http.StatusServiceUnavailable: true,
		http.StatusGatewayTimeout: true,
	} {
		collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		}))
		err := telemetry.Over(collector.Client(), collector.URL)(t.Context(), "/v1/logs", nil)
		if err == nil || errors.Is(err, telemetry.ErrRefused) == again {
			t.Errorf("status %d gives %v", status, err)
		}
		collector.Close()
	}
}

func TestFullQueueLosesAndCounts(t *testing.T) {
	reporter := newReporter()
	for range 5010 {
		reporter.Served(telemetry.Step{Operation: "askQuestion", Trace: callctx.Trace{ID: "a", Span: "b"}})
	}
	messages := send(t, reporter, nil)
	if sent := strings.Count(messages["/v1/traces"], "spanId"); sent != 5000 {
		t.Errorf("%d steps were sent", sent)
	}
	contains(t, messages["/v1/metrics"], `"mycelvion.k05.telemetry.lost"`, `"asInt":"10"`, `"count":"5010"`)
}
