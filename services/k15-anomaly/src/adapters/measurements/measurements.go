// Package measurements asks the store of K15, the program k15-metrics, what the units have reported.
package measurements

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/domain/deviations"
)

const (
	// answerTime bounds a question, largest the bytes of its answer.
	answerTime = 20 * time.Second
	largest    = 16 << 20
	// remembered is how long before a window the store looks for the last report of a unit. After a longer
	// silence everything a unit has counted since its start would seem to be new.
	remembered = 6 * time.Hour
)

// The measurements of all units (contract k15.telemetry.v1) by the names they have in the store.
const (
	requests = `{__name__=~"mycelvion_k.._requests_duration_seconds_count",code!="ok"}`
	refusals = `{__name__=~"mycelvion_k.._refusals_total"}`
	ready    = `{__name__=~"mycelvion_k.._ready"}`
)

// Store is the program k15-metrics behind its companion.
type Store struct {
	address string
	calls   *http.Client
}

// New returns the store at an address. The transport proves who asks.
func New(address string, transport http.RoundTripper) *Store {
	return &Store{address: address, calls: &http.Client{
		Transport: transport, Timeout: answerTime,
		// The store never sends its caller to another place.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Errors implements deviations.Source. For a component they are the errors with which it has answered, for
// the other dimensions what agents did not get.
func (s *Store) Errors(
	ctx context.Context, until time.Time, length time.Duration,
) ([]deviations.Tally, error) {
	var found []deviations.Tally
	add := func(each sample, dimension deviations.Dimension, label string) {
		// An agent, a tool or a type of actions is empty where the unit does not know it.
		if name := each.labels[label]; name != "" {
			found = append(found, deviations.Tally{
				Dimension: dimension, Name: name, Code: each.labels["code"], Events: each.number,
			})
		}
	}
	answers, err := s.ask(ctx, until, fresh(requests, "service_name, code", length))
	if err != nil {
		return nil, err
	}
	for _, each := range answers {
		add(each, deviations.Component, "service_name")
	}
	if answers, err = s.ask(ctx, until, fresh(refusals, "agent, tool, action_type, code", length)); err != nil {
		return nil, err
	}
	for _, each := range answers {
		for _, dimension := range []deviations.Dimension{deviations.Agent, deviations.Tool, deviations.ActionType} {
			add(each, dimension, string(dimension))
		}
	}
	return found, nil
}

// Heard implements deviations.Source.
func (s *Store) Heard(ctx context.Context, until time.Time, length time.Duration) (bool, error) {
	answers, err := s.ask(ctx, until, fmt.Sprintf("count(last_over_time(%s[%s]))", ready, seconds(length)))
	return len(answers) > 0, err
}

// fresh returns the question by how much counters have grown in a length of time. A counter begins anew with
// every start of a unit, and then it has other labels: one that was not there before has grown from zero.
func fresh(counters, by string, length time.Duration) string {
	window := seconds(length)
	last := fmt.Sprintf("last_over_time(%s[%s])", counters, window)
	return fmt.Sprintf("sum by (%s) (%s - (last_over_time(%s[%s] offset %s) or %s * 0)) > 0",
		by, last, counters, seconds(remembered), window, last)
}

// seconds writes a length of time as the store reads it.
func seconds(length time.Duration) string {
	return strconv.Itoa(int(length.Seconds())) + "s"
}

// sample is one number of an answer with its labels.
type sample struct {
	labels map[string]string
	number float64
}

// answer is what the store says to a question about one moment.
type answer struct {
	Data struct {
		Result []struct {
			Metric map[string]string `json:"metric"`
			// Value has the time and the number, which is a text.
			Value [2]jsontext.Value `json:"value"`
		} `json:"result"`
	} `json:"data"`
}

// ask puts a question about a moment to the store.
func (s *Store) ask(ctx context.Context, at time.Time, question string) ([]sample, error) {
	form := url.Values{"query": {question}, "time": {strconv.FormatInt(at.Unix(), 10)}}
	request, err := http.NewRequestWithContext(
		ctx, http.MethodPost, s.address+"/api/v1/query", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("ask k15-metrics: %w", err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := s.calls.Do(request)
	if err != nil {
		return nil, fmt.Errorf("ask k15-metrics: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	text, err := io.ReadAll(io.LimitReader(response.Body, largest))
	if err != nil {
		return nil, fmt.Errorf("answer of k15-metrics: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("k15-metrics answers with status %d: %.300s", response.StatusCode, text)
	}
	samples, err := read(text)
	if err != nil {
		return nil, fmt.Errorf("answer of k15-metrics: %w", err)
	}
	return samples, nil
}

// read reads the numbers of an answer.
func read(text []byte) ([]sample, error) {
	var said answer
	if err := json.Unmarshal(text, &said); err != nil {
		return nil, err
	}
	samples := make([]sample, 0, len(said.Data.Result))
	for _, each := range said.Data.Result {
		var number string
		if err := json.Unmarshal(each.Value[1], &number); err != nil {
			return nil, err
		}
		value, err := strconv.ParseFloat(number, 64)
		if err != nil {
			return nil, err
		}
		samples = append(samples, sample{each.Metric, value})
	}
	return samples, nil
}
