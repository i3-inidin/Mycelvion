// The messages of the OpenTelemetry protocol in their JSON form: whole numbers of 64 bits are texts,
// identifiers of traces and steps are hexadecimal.

package telemetry

import (
	"strconv"
	"time"
)

// The numbers the protocol uses for kinds and states.
const (
	sinceStart  = 2
	servedKind  = 2
	calledKind  = 3
	failedState = 2
)

type attribute struct {
	Name  string `json:"key"`
	Value value  `json:"value"`
}

type value struct {
	Text  *string `json:"stringValue,omitzero"`
	Whole *string `json:"intValue,omitzero"`
	Bool  *bool   `json:"boolValue,omitzero"`
}

type resource struct {
	Attributes []attribute `json:"attributes"`
}

type scope struct {
	Name string `json:"name"`
}

type metricMessage struct {
	Resources []metricResource `json:"resourceMetrics"`
}

type metricResource struct {
	Resource resource      `json:"resource"`
	Scopes   []metricScope `json:"scopeMetrics"`
}

type metricScope struct {
	Scope   scope    `json:"scope"`
	Metrics []metric `json:"metrics"`
}

type metric struct {
	Name      string     `json:"name"`
	Unit      string     `json:"unit,omitzero"`
	Sum       *sum       `json:"sum,omitzero"`
	Gauge     *gauge     `json:"gauge,omitzero"`
	Histogram *histogram `json:"histogram,omitzero"`
}

type sum struct {
	Points      []numberPoint `json:"dataPoints"`
	Temporality int           `json:"aggregationTemporality"`
	Monotonic   bool          `json:"isMonotonic"`
}

type gauge struct {
	Points []numberPoint `json:"dataPoints"`
}

type histogram struct {
	Points      []rangePoint `json:"dataPoints"`
	Temporality int          `json:"aggregationTemporality"`
}

type numberPoint struct {
	Attributes []attribute `json:"attributes"`
	Started    string      `json:"startTimeUnixNano,omitzero"`
	Taken      string      `json:"timeUnixNano"`
	Whole      string      `json:"asInt,omitzero"`
	Decimal    *float64    `json:"asDouble,omitzero"`
}

type rangePoint struct {
	Attributes []attribute `json:"attributes"`
	Started    string      `json:"startTimeUnixNano"`
	Taken      string      `json:"timeUnixNano"`
	Count      string      `json:"count"`
	Sum        float64     `json:"sum"`
	Ranges     []string    `json:"bucketCounts"`
	Bounds     []float64   `json:"explicitBounds"`
}

type spanMessage struct {
	Resources []spanResource `json:"resourceSpans"`
}

type spanResource struct {
	Resource resource    `json:"resource"`
	Scopes   []spanScope `json:"scopeSpans"`
}

type spanScope struct {
	Scope scope  `json:"scope"`
	Spans []span `json:"spans"`
}

type span struct {
	Trace      string      `json:"traceId"`
	ID         string      `json:"spanId"`
	Parent     string      `json:"parentSpanId,omitzero"`
	Name       string      `json:"name"`
	Kind       int         `json:"kind"`
	Started    string      `json:"startTimeUnixNano"`
	Ended      string      `json:"endTimeUnixNano"`
	Attributes []attribute `json:"attributes"`
	Status     status      `json:"status"`
}

type status struct {
	State  int    `json:"code,omitzero"`
	Reason string `json:"message,omitzero"`
}

type logMessage struct {
	Resources []logResource `json:"resourceLogs"`
}

type logResource struct {
	Resource resource   `json:"resource"`
	Scopes   []logScope `json:"scopeLogs"`
}

type logScope struct {
	Scope   scope       `json:"scope"`
	Records []logRecord `json:"logRecords"`
}

type logRecord struct {
	Taken      string      `json:"timeUnixNano"`
	Severity   int         `json:"severityNumber"`
	Level      string      `json:"severityText"`
	Message    value       `json:"body"`
	Attributes []attribute `json:"attributes"`
	Trace      string      `json:"traceId,omitzero"`
}

// text returns a value that is a text.
func text(content string) value {
	return value{Text: &content}
}

// whole returns a number of 64 bits as the protocol writes it.
func whole(number int64) string {
	return strconv.FormatInt(number, 10)
}

// wholes returns several numbers as the protocol writes them.
func wholes(numbers []int64) []string {
	written := make([]string, len(numbers))
	for index, number := range numbers {
		written[index] = whole(number)
	}
	return written
}

// nanoseconds returns a point in time as the protocol writes it.
func nanoseconds(when time.Time) string {
	return whole(when.UnixNano())
}
