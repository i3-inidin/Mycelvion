// Package servicetest gives tests an installation inside the process: a certificate authority,
// components with real identities, servers and clients with real TLS, and the shared error codes.
// It contains no component of the platform and stands in for none.
package servicetest

import (
	"context"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-identity/localca"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/companion"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

// authority is one for all tests of a process, so that they can share a program in a container that
// trusts it, e.g. a database.
var authority = sync.OnceValues(func() (*localca.Authority, error) {
	return localca.New("test", "https://k22.test")
})

// Installation is a certificate authority with the components a test starts.
type Installation struct {
	Authority *localca.Authority

	t *testing.T
}

// New creates an installation that ends with the test.
func New(t *testing.T) *Installation {
	t.Helper()
	shared, err := authority()
	if err != nil {
		t.Fatal(err)
	}
	return &Installation{Authority: shared, t: t}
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

// Files are certificate, key and trust anchor in PEM form, for programs that are not ours.
type Files struct {
	Certificate, Key, Anchor []byte
}

// Files gives a program that is not ours, such as a database, a certificate of the installation.
func (i *Installation) Files(workload string) Files {
	i.t.Helper()
	name, err := identity.NewName("test", workload)
	if err != nil {
		i.t.Fatal(err)
	}
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		i.t.Fatal(err)
	}
	template := &x509.CertificateRequest{URIs: []*url.URL{name.URI()}}
	request, err := x509.CreateCertificateRequest(rand.Reader, template, private)
	if err != nil {
		i.t.Fatal(err)
	}
	text := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: request})
	issued, err := i.Authority.Issue(name, string(text))
	if err != nil {
		i.t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		i.t.Fatal(err)
	}
	return Files{
		Certificate: []byte(issued.Certificate),
		Key:         pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}),
		Anchor:      []byte(strings.Join(issued.Chain, "")),
	}
}

// Catalogue returns the shared error codes as the catalogue of a component.
func Catalogue(t *testing.T, component string) *problem.Catalogue {
	t.Helper()
	return problem.Shared(component)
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

// Program puts a companion in front of a program that is not ours, as in a real installation, and
// returns the address of the companion. The program listens on http://<address>.
func (i *Installation) Program(workload, address string, callers ...string) string {
	i.t.Helper()
	number, _, _ := strings.Cut(workload, "-")
	front, err := companion.New(companion.Settings{
		Workload: workload, Target: &url.URL{Scheme: "http", Host: address}, Callers: callers,
		Catalogue: Catalogue(i.t, number), Log: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		i.t.Fatal(err)
	}
	return i.Listen(workload, true, front)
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
