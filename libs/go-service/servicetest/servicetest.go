// Package servicetest gives tests an installation inside the process: a certificate authority,
// components with real identities, servers and clients with real TLS, and the shared error codes.
// It contains no component of the platform and stands in for none.
package servicetest

import (
	"context"
	_ "embed"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-identity/localca"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

//go:embed generated/errors.reasons.v1.json
var reasons string

// Installation is a certificate authority with the components a test starts.
type Installation struct {
	Authority *localca.Authority

	t *testing.T
}

// New creates an installation that ends with the test.
func New(t *testing.T) *Installation {
	t.Helper()
	authority, err := localca.New("test", "https://k22.test")
	if err != nil {
		t.Fatal(err)
	}
	return &Installation{Authority: authority, t: t}
}

// Identity gives a component its certificate.
func (i *Installation) Identity(component string) *identity.Identity {
	i.t.Helper()
	own, err := i.Authority.Identity(i.t.Context(), component)
	if err != nil {
		i.t.Fatal(err)
	}
	return own
}

// Catalogue returns the shared error codes as the catalogue of a component.
func Catalogue(t *testing.T, component string) *problem.Catalogue {
	t.Helper()
	text := strings.Replace(reasons, `"errors.reasons.v1"`, `"`+component+`.errors.v1"`, 1)
	catalogue, err := problem.Load(component, []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return catalogue
}

// Serve starts a server as a component and returns its address.
func (i *Installation) Serve(component string, settings server.Settings) string {
	i.t.Helper()
	if settings.Log == nil {
		settings.Log = slog.New(slog.DiscardHandler)
	}
	handler, err := server.New(settings)
	if err != nil {
		i.t.Fatal(err)
	}
	return i.Listen(component, !handler.AllowsAnonymous(), handler)
}

// Listen serves any handler as a component and returns its address; tests use it to play a provider
// that breaks its contract.
func (i *Installation) Listen(component string, certificateRequired bool, handler http.Handler) string {
	i.t.Helper()
	settings := i.Identity(component).ServerTLS(certificateRequired)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		i.t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- server.Listen(ctx, listener, settings, handler, slog.New(slog.DiscardHandler)) }()
	i.t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			i.t.Errorf("server of %s: %v", component, err)
		}
	})
	return "https://" + listener.Addr().String()
}

// Client returns a client with which one component calls another.
func (i *Installation) Client(component string, provider client.Provider, tokens client.Tokens) *client.Client {
	i.t.Helper()
	number, _, _ := strings.Cut(component, "-")
	transport := i.Identity(component).Transport(provider.Workload)
	i.t.Cleanup(transport.CloseIdleConnections)
	return client.New(provider, transport, Catalogue(i.t, number), tokens)
}

// Run returns a context with a new call that ends with the test.
func Run(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall("operations"))
	t.Cleanup(cancel)
	return ctx
}
