// The programs of K15 as their users see them: the collector takes reports, the stores answer.

package checks

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
)

const (
	// collector is the program that takes the telemetry of all units. It uses every store.
	collector = "k15-collector"
	// metricStore keeps the measurements.
	metricStore = "k15-metrics"
	// maxAnswer bounds what a store may answer.
	maxAnswer = 64 << 20
)

// deliver sends one report to the collector as a unit.
func deliver(ctx context.Context, stand *containers.Stand, unit, kind, report string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, stand.Address(collector)+"/v1/"+kind,
		strings.NewReader(report))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	if _, err = exchange(stand, unit, collector, request); err != nil {
		return fmt.Errorf("send %s to K15: %w", kind, err)
	}
	return nil
}

// measured returns all series of the store for measurements as a text, and who has sent them.
func measured(ctx context.Context, stand *containers.Stand) (string, []string, error) {
	every := url.Values{"match[]": {`{__name__=~".+"}`}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		stand.Address(metricStore)+"/api/v1/series?"+every.Encode(), nil)
	if err != nil {
		return "", nil, err
	}
	content, err := exchange(stand, collector, metricStore, request)
	if err != nil {
		return "", nil, err
	}
	var answer struct {
		Series []map[string]string `json:"data"`
	}
	if err := json.Unmarshal(content, &answer); err != nil {
		return "", nil, fmt.Errorf("read the answer of %s: %w", metricStore, err)
	}
	var senders []string
	for _, each := range answer.Series {
		senders = append(senders, each["service_name"])
	}
	return string(content), senders, nil
}

// exchange sends a request to a program as one of its users and returns the answer.
func exchange(stand *containers.Stand, user, program string, request *http.Request) ([]byte, error) {
	own, err := stand.Identity(request.Context(), user)
	if err != nil {
		return nil, err
	}
	transport := own.Transport(program)
	defer transport.CloseIdleConnections()
	response, err := transport.RoundTrip(request)
	if err != nil {
		return nil, fmt.Errorf("%s does not answer: %w", program, err)
	}
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err == nil && response.StatusCode != http.StatusOK {
		err = fmt.Errorf("%s answers with status %d: %s", program, response.StatusCode, content)
	}
	return content, err
}
