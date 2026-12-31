// The way to a store of K15, and the form in which k15-metrics and k15-logs answer.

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
)

const (
	// answerTime bounds a question, largest the bytes of its answer.
	answerTime = 20 * time.Second
	largest    = 16 << 20
)

// program is a store behind its companion.
type program struct {
	name, address string
	calls         *http.Client
}

// reach returns a store at an address. The transport proves who asks.
func reach(name, address string, transport http.RoundTripper) program {
	return program{name: name, address: address, calls: &http.Client{
		Transport: transport, Timeout: answerTime,
		// A store never sends its caller to another place.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// answered puts a question to a path of the store, as a form, and returns the text of the answer.
func (p program) answered(ctx context.Context, method, path string, question url.Values) ([]byte, error) {
	target, body := p.address+path, question.Encode()
	if method == http.MethodGet {
		target, body = target+"?"+body, ""
	}
	request, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("ask %s: %w", p.name, err)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	response, err := p.calls.Do(request)
	if err != nil {
		return nil, fmt.Errorf("ask %s: %w", p.name, err)
	}
	defer func() { _ = response.Body.Close() }()
	text, err := io.ReadAll(io.LimitReader(response.Body, largest))
	if err != nil {
		return nil, fmt.Errorf("answer of %s: %w", p.name, err)
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answers with status %d: %.300s", p.name, response.StatusCode, text)
	}
	return text, nil
}

// count asks at a path for the numbers of a moment.
func (p program) count(ctx context.Context, path string, at time.Time, question string) ([]sample, error) {
	text, err := p.answered(ctx, http.MethodPost, path,
		url.Values{"query": {question}, "time": {strconv.FormatInt(at.Unix(), 10)}})
	if err != nil {
		return nil, err
	}
	samples, err := read(text)
	if err != nil {
		return nil, fmt.Errorf("answer of %s: %w", p.name, err)
	}
	return samples, nil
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
