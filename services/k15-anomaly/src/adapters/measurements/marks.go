// The marks that the collector leaves where it has taken something away (K15 LLD 2).

package measurements

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/domain/drops"
)

const (
	// markedLines asks k15-logs, and markedSteps k15-traces, which units have sent records with the mark.
	markedLines = `sum by (service_name) (count_over_time({service_name=~".+"} | dropped!="" [%s]))`
	markedSteps = `{ span.dropped > 0 } | count_over_time() by (resource.service.name)`
)

// Marks are the stores for lines and steps.
type Marks struct{ logs, traces program }

// Place is the address of a store, with the transport that proves who asks.
type Place struct {
	Address   string
	Transport http.RoundTripper
}

// NewMarks returns the two stores.
func NewMarks(logs, traces Place) *Marks {
	return &Marks{
		logs:   reach("k15-logs", logs.Address, logs.Transport),
		traces: reach("k15-traces", traces.Address, traces.Transport),
	}
}

// Dropped implements drops.Source. It asks both stores, also when the first one does not answer.
func (m *Marks) Dropped(ctx context.Context, until time.Time, length time.Duration) ([]drops.Drop, error) {
	lines, linesErr := m.logs.count(ctx, "/loki/api/v1/query", until, fmt.Sprintf(markedLines, seconds(length)))
	var found []drops.Drop
	for _, each := range lines {
		found = append(found, drops.Drop{Unit: each.labels["service_name"], Kind: drops.Line, Records: each.number})
	}
	steps, stepsErr := m.steps(ctx, until, length)
	return append(found, steps...), errors.Join(linesErr, stepsErr)
}

// counted is what k15-traces says to a question about one length of time. It leaves the status out when the
// answer is whole.
type counted struct {
	Series []struct {
		Labels []struct {
			Value struct {
				Text string `json:"stringValue"`
			} `json:"value"`
		} `json:"labels"`
		Value float64 `json:"value"`
	} `json:"series"`
	Status string `json:"status"`
}

// steps asks k15-traces. That store leaves the last half minute out, because steps may still be on their way.
func (m *Marks) steps(ctx context.Context, until time.Time, length time.Duration) ([]drops.Drop, error) {
	question := url.Values{
		"q": {markedSteps}, "start": {strconv.FormatInt(until.Add(-length).Unix(), 10)},
		"end": {strconv.FormatInt(until.Unix(), 10)},
	}
	request, err := http.NewRequestWithContext(
		ctx, http.MethodGet, m.traces.address+"/api/metrics/query?"+question.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("ask k15-traces: %w", err)
	}
	text, err := m.traces.answered(request)
	if err != nil {
		return nil, err
	}
	var said counted
	if err := json.Unmarshal(text, &said); err != nil {
		return nil, fmt.Errorf("answer of k15-traces: %w", err)
	}
	if said.Status != "" && said.Status != "COMPLETE" {
		return nil, fmt.Errorf("answer of k15-traces: it is %s", said.Status)
	}
	var found []drops.Drop
	for _, each := range said.Series {
		if len(each.Labels) != 1 {
			return nil, fmt.Errorf("answer of k15-traces: a number has %d labels", len(each.Labels))
		}
		if each.Value > 0 {
			found = append(found, drops.Drop{Unit: each.Labels[0].Value.Text, Kind: drops.Step, Records: each.Value})
		}
	}
	return found, nil
}
