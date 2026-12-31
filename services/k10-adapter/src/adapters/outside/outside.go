// Package outside is the way to the providers of models: to hosts on the operator's list, and to model
// servers of the installation behind a companion (K10 LLD 1.1 and 1.2).
package outside

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

const (
	// connectTime bounds each of the two steps to a connection. The calls have their own limit.
	connectTime = 10 * time.Second
	// silence is the time after which a connection is asked whether it is still there. Without it a dead
	// one would take every new call until the system gives it up.
	silence     = 15 * time.Second
	idleTime    = time.Minute
	idlePerHost = 32

	maxHeader = 64 << 10
	maxAnswer = 64 << 20
)

// Identity proves this unit to the companions of the model servers.
type Identity interface {
	Transport(component string) *http.Transport
}

// Ways implements calls.Ways.
type Ways struct {
	hosts     map[string]*http.Client
	identity  Identity
	catalogue *problem.Catalogue

	mu       sync.Mutex
	programs map[string]*http.Client
}

// way leads to one endpoint.
type way struct {
	endpoint, host string
	// program is the workload of a companion, or empty for a host outside.
	program   string
	client    *http.Client
	catalogue *problem.Catalogue
}

// New returns the ways to some hosts and to every model server of the installation. A host is written
// in lower case and with a port only if that is not 443. Its certificate has to come from one of the
// authorities given for it. They are never nil, because then those of the operating system would count.
func New(hosts map[string]*x509.CertPool, identity Identity, catalogue *problem.Catalogue) *Ways {
	made := &Ways{
		identity: identity, catalogue: catalogue,
		hosts: map[string]*http.Client{}, programs: map[string]*http.Client{},
	}
	for host, anchors := range hosts {
		made.hosts[host] = clientWith(&http.Transport{
			DialContext:            (&net.Dialer{Timeout: connectTime}).DialContext,
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: anchors},
			TLSHandshakeTimeout:    connectTime,
			ForceAttemptHTTP2:      true,
			HTTP2:                  &http.HTTP2Config{SendPingTimeout: silence, PingTimeout: silence},
			IdleConnTimeout:        idleTime,
			MaxIdleConnsPerHost:    idlePerHost,
			MaxResponseHeaderBytes: maxHeader,
			DisableCompression:     true,
		})
	}
	return made
}

// clientWith returns a client that never lets a provider send it to another place.
func clientWith(transport http.RoundTripper) *http.Client {
	return &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// To implements calls.Ways.
func (w *Ways) To(target calls.Target) (calls.Way, error) {
	address, err := url.Parse(target.Endpoint)
	if err != nil {
		return nil, w.catalogue.New("invalid.request", problem.WithDetail("the endpoint is not an address"))
	}
	host := strings.TrimSuffix(strings.ToLower(address.Host), ":443")
	found := &way{
		endpoint: strings.TrimRight(target.Endpoint, "/"), host: host, program: target.Program,
		client: w.hosts[host], catalogue: w.catalogue,
	}
	if target.Program != "" {
		found.client = w.programClient(target.Program)
		return found, nil
	}
	if found.client == nil {
		return nil, w.catalogue.New("forbidden.provider_host",
			problem.WithCause(fmt.Errorf("%s is not on the list of the operator", host)))
	}
	return found, nil
}

// programClient returns the client for the companion of a model server. Connections are kept, so there
// is one for each.
func (w *Ways) programClient(program string) *http.Client {
	w.mu.Lock()
	defer w.mu.Unlock()
	known := w.programs[program]
	if known == nil {
		known = clientWith(w.identity.Transport(program))
		w.programs[program] = known
	}
	return known
}

// Send implements calls.Way.
func (w *way) Send(ctx context.Context, request calls.Request) (io.ReadCloser, error) {
	address, body := w.endpoint+request.Path, bytes.NewReader(request.Body)
	outgoing, err := http.NewRequestWithContext(ctx, http.MethodPost, address, body)
	if err != nil {
		return nil, fmt.Errorf("the endpoint of %s and the path make no address", w.host)
	}
	outgoing.Header.Set("Content-Type", "application/json")
	outgoing.Header.Set("User-Agent", "Mycelvion")
	for name, content := range request.Header {
		outgoing.Header.Set(name, content)
	}
	response, err := w.client.Do(outgoing)
	if err != nil && w.program == "" {
		return nil, withoutContent(err)
	}
	if err != nil {
		// A companion is a unit of ours. Why it was not reached or not accepted is said in our own words.
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		defer func() { _ = response.Body.Close() }()
		return nil, w.refused(response)
	}
	return http.MaxBytesReader(nil, response.Body, maxAnswer), nil
}
