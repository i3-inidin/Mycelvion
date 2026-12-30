// Package companion stands between a program that is not ours and the installation. Most such programs
// cannot take part in the TLS of the installation, because they know no certificates with ML-DSA
// (K18 LLD 5.1). The companion has the identity of the program, lets in only the workloads that use
// it, and passes their requests on over a way that no other unit can reach. In the other direction it
// takes the calls of the program to the workloads that its description names.
package companion

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

// The standard limits of a program.
const (
	standardInFlight = 64
	standardBody     = 64 << 20
	standardTime     = 2 * time.Minute
	probeTime        = 2 * time.Second
)

// CallerHeader tells the program which workload sends a request. The companion takes the name from the
// certificate of the caller and replaces whatever the caller has written there.
const CallerHeader = "Mycelvion-Caller"

// Settings describe one program, who may use it and whom it may call.
type Settings struct {
	// Workload is the name in the certificate of the program, e.g. k09-search.
	Workload string
	// Target is where the program listens, e.g. http://127.0.0.1:9200. Whoever runs the program makes
	// sure that only the companion reaches this address.
	Target *url.URL
	// Paths are other addresses of the program. A request whose path begins with one of the keys goes
	// there, to the address with the longest of them.
	Paths map[string]*url.URL
	// Callers are the workloads that use the program.
	Callers []string
	// Reaches are the https addresses of the workloads that the program calls, by their names. Connect
	// returns the connection to one of them with the certificate of the program (identity.Transport).
	Reaches   map[string]*url.URL
	Connect   func(workload string) *http.Transport
	Catalogue *problem.Catalogue
	// Recorder writes into the evidence chain who was refused; without one only the log has it.
	Recorder server.Recorder
	Log      *slog.Logger
	// InFlight bounds the requests at a time in each direction, BodyLimit the size of one and Time how
	// long one may take; zero means the standard value.
	InFlight  int
	BodyLimit int64
	Time      time.Duration
}

// Companion is the handler of the unit in front of the program.
type Companion struct {
	settings  Settings
	transport *http.Transport
	proxy     http.Handler
	in        *passage
	out       *Outbound
}

// New checks the settings and prepares the ways to the program and from it.
func New(settings Settings) (*Companion, error) {
	for _, each := range append(slices.Collect(maps.Values(settings.Paths)), settings.Target) {
		if !isPlain(each, "http") {
			return nil, errors.New("an address of the program is not of the form http://host:port")
		}
	}
	if len(settings.Callers) == 0 {
		return nil, errors.New("no unit uses the program")
	}
	if settings.InFlight == 0 {
		settings.InFlight = standardInFlight
	}
	if settings.BodyLimit == 0 {
		settings.BodyLimit = standardBody
	}
	if settings.Time == 0 {
		settings.Time = standardTime
	}
	made := &Companion{settings: settings, transport: &http.Transport{
		MaxIdleConnsPerHost: settings.InFlight, DisableCompression: true,
	}}
	made.in = newPassage(&made.settings, inward)
	made.proxy = made.in.proxy(made.transport, func(request *httputil.ProxyRequest) {
		request.SetURL(made.settings.target(request.In.URL.Path))
		// The signature of a request to an S3 store covers the name that the caller has used.
		request.Out.Host = request.In.Host
		request.Out.Header.Set(CallerHeader, tripOf(request.In).caller)
	})
	if len(settings.Reaches) == 0 {
		return made, nil
	}
	var err error
	made.out, err = newOutbound(&made.settings)
	return made, err
}

// isPlain reports whether an address has only a scheme, a host and a port.
func isPlain(address *url.URL, scheme string) bool {
	return address != nil && address.Scheme == scheme && address.Host != "" && address.Path == "" &&
		address.User == nil
}

// target returns where the program answers a path.
func (s *Settings) target(path string) *url.URL {
	target, length := s.Target, 0
	for beginning, address := range s.Paths {
		if len(beginning) > length && strings.HasPrefix(path, beginning) {
			target, length = address, len(beginning)
		}
	}
	return target
}

// AllowsAnonymous implements unit.Handler: every caller needs a certificate.
func (c *Companion) AllowsAnonymous() bool { return false }

// Provides implements unit.Handler: what the program answers is not a contract of ours.
func (c *Companion) Provides() []*contract.Contract { return nil }

// Outbound returns the handler for the calls of the program, or nil if the program calls nobody.
func (c *Companion) Outbound() *Outbound { return c.out }

// Probe returns a condition for the health of the unit: the program answers a request for the path,
// and not with an error of its own.
func (c *Companion) Probe(path string) func() error {
	question := *c.settings.Target
	question.Path = path
	address := question.String()
	return func() error {
		ctx, cancel := context.WithTimeout(context.Background(), probeTime)
		defer cancel()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return fmt.Errorf("prepare the question to the program: %w", err)
		}
		response, err := c.transport.RoundTrip(request)
		if err != nil {
			return fmt.Errorf("the program does not answer: %w", err)
		}
		defer func() { _ = response.Body.Close() }()
		if response.StatusCode >= http.StatusInternalServerError {
			return fmt.Errorf("the program answers with status %d", response.StatusCode)
		}
		return nil
	}
}

// ServeHTTP implements http.Handler for the workloads that use the program.
func (c *Companion) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	peer, known := identity.Peer(r.TLS)
	var next http.Handler
	if known && slices.Contains(c.settings.Callers, peer.Component) {
		next = c.proxy
	}
	c.in.carry(w, r, &trip{caller: peer.Component, provider: c.settings.Workload}, next)
}
