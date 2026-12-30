// Tests of TLS between components over real connections, and of every peer that must be refused.

package identity_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-identity/localca"
)

func newAuthority(t *testing.T, installation string) *localca.Authority {
	t.Helper()
	authority, err := localca.New(installation, "https://k22.test")
	if err != nil {
		t.Fatal(err)
	}
	return authority
}

func newIdentity(t *testing.T, authority *localca.Authority, component string) *identity.Identity {
	t.Helper()
	created, err := authority.Identity(context.Background(), component)
	if err != nil {
		t.Fatal(err)
	}
	return created
}

// listen opens a port for a server.
func listen(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return listener
}

// serve starts a server that answers with the name of its peer and returns its address.
func serve(t *testing.T, settings *tls.Config) string {
	t.Helper()
	return serveOn(t, listen(t), settings)
}

// serveOn does the same at a port that is open already.
func serveOn(t *testing.T, listener net.Listener, settings *tls.Config) string {
	t.Helper()
	server := &http.Server{
		TLSConfig:         settings,
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			peer, _ := identity.Peer(r.TLS)
			w.Header().Set("Group", r.TLS.CurveID.String())
			_, _ = io.WriteString(w, peer.Component)
		}),
	}
	go func() { _ = server.ServeTLS(listener, "", "") }()
	t.Cleanup(func() { _ = server.Close() })
	return "https://" + listener.Addr().String()
}

// get calls a server on a new connection and returns the body.
func get(address string, transport *http.Transport) (string, http.Header, error) {
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second}
	response, err := client.Get(address)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	return string(body), response.Header, err
}

func TestComponentsProveTheirNames(t *testing.T) {
	authority := newAuthority(t, "test")
	server := newIdentity(t, authority, "k13")
	client := newIdentity(t, authority, "k09-connector-graph")
	address := serve(t, server.ServerTLS(true))
	body, header, err := get(address, client.Transport("k13"))
	if err != nil {
		t.Fatal(err)
	}
	if body != "k09-connector-graph" {
		t.Errorf("the server saw %q", body)
	}
	if group := header.Get("Group"); group != "X25519MLKEM768" {
		t.Errorf("key exchange with %s", group)
	}
	if _, _, err := get(address, client.Transport("k02")); !errors.Is(err, identity.ErrWrongPeer) {
		t.Errorf("k13 was accepted as k02: %v", err)
	}
}

func TestOnlyPostQuantumPeersConnect(t *testing.T) {
	authority := newAuthority(t, "test")
	server := newIdentity(t, authority, "k13")
	address := serve(t, server.ServerTLS(false))
	classical := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		CurvePreferences:   []tls.CurveID{tls.X25519, tls.CurveP256},
		InsecureSkipVerify: true, //nolint:gosec // the test expects the handshake to fail before any check
	}
	if _, _, err := get(address, &http.Transport{TLSClientConfig: classical}); err == nil {
		t.Error("a client with classical groups connected")
	}
	old := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		MaxVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, //nolint:gosec // the test expects the handshake to fail before any check
	}
	if _, _, err := get(address, &http.Transport{TLSClientConfig: old}); err == nil {
		t.Error("a client with TLS 1.2 connected")
	}
}

func TestPeersWithoutACertificateOfTheInstallationAreRefused(t *testing.T) {
	authority, other := newAuthority(t, "test"), newAuthority(t, "test")
	server := newIdentity(t, authority, "k13")
	strict, open := serve(t, server.ServerTLS(true)), serve(t, server.ServerTLS(false))

	anonymous := newIdentity(t, authority, "k02").Transport("k13")
	anonymous.TLSClientConfig.GetClientCertificate = nil
	if _, _, err := get(strict, anonymous); err == nil {
		t.Error("a client without a certificate connected where one is required")
	}
	if body, _, err := get(open, anonymous); err != nil || body != "" {
		t.Errorf("an anonymous client got %q, %v", body, err)
	}
	stranger := newIdentity(t, other, "k02")
	if _, _, err := get(open, stranger.Transport("k13")); !errors.Is(err, identity.ErrUntrusted) {
		t.Errorf("the client trusted a server of another authority: %v", err)
	}
	mixed := newIdentity(t, authority, "k02").Transport("k13")
	mixed.TLSClientConfig.GetClientCertificate = stranger.ClientTLS("k13").GetClientCertificate
	if _, _, err := get(open, mixed); err == nil {
		t.Error("the server trusted a client of another authority")
	}
}

func TestRevokedPeerIsRefused(t *testing.T) {
	ctx := context.Background()
	authority := newAuthority(t, "test")
	server, client := newIdentity(t, authority, "k13"), newIdentity(t, authority, "k09")
	address := serve(t, server.ServerTLS(true))
	if _, _, err := get(address, client.Transport("k13")); err != nil {
		t.Fatal(err)
	}
	if err := authority.Revoke(client.Certificate().SerialNumber.Text(16)); err != nil {
		t.Fatal(err)
	}
	if err := server.Trust().RefreshLists(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := get(address, client.Transport("k13")); err == nil {
		t.Error("a revoked component connected")
	}
	_, err := server.Trust().Check([]*x509.Certificate{client.Certificate()}, x509.ExtKeyUsageClientAuth)
	if !errors.Is(err, identity.ErrRevoked) {
		t.Errorf("got %v, want ErrRevoked", err)
	}
	if err := client.Renew(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := get(address, client.Transport("k13")); err != nil {
		t.Errorf("a component with a new certificate is refused: %v", err)
	}
}

// brokenSource stands for a K22 that cannot be reached.
type brokenSource struct{}

var errUnreachable = errors.New("not reachable")

func (brokenSource) Bundle(context.Context) (identity.SignedBundle, error) {
	return identity.SignedBundle{}, errUnreachable
}

func (brokenSource) RevocationList(context.Context, string, int) ([]byte, error) {
	return nil, errUnreachable
}

func TestWithoutAFreshListOnlyKnownPeersAreAccepted(t *testing.T) {
	authority := newAuthority(t, "test")
	trust := newIdentity(t, authority, "k13").Trust()
	known := []*x509.Certificate{newIdentity(t, authority, "k09").Certificate()}
	unknown := []*x509.Certificate{newIdentity(t, authority, "k10").Certificate()}
	if _, err := trust.Check(known, x509.ExtKeyUsageClientAuth); err != nil {
		t.Fatal(err)
	}
	trust.SetSource(brokenSource{})
	trust.SetClock(func() time.Time { return time.Now().Add(30 * time.Minute) })
	if trust.Degraded() == nil {
		t.Error("30 minutes without K22 are not reported")
	}
	trust.SetClock(func() time.Time { return time.Now().Add(2 * time.Hour) })
	if _, err := trust.Check(known, x509.ExtKeyUsageClientAuth); err != nil {
		t.Errorf("a peer checked while the list was fresh is refused: %v", err)
	}
	if _, err := trust.Check(unknown, x509.ExtKeyUsageClientAuth); !errors.Is(err, identity.ErrNoFreshList) {
		t.Errorf("got %v for a new peer, want ErrNoFreshList", err)
	}
	trust.SetClock(func() time.Time { return time.Now().Add(25 * time.Hour) })
	if _, err := trust.Check(known, x509.ExtKeyUsageClientAuth); !errors.Is(err, identity.ErrUntrusted) {
		t.Errorf("got %v for an expired certificate, want ErrUntrusted", err)
	}
}

// slowSource counts the lists it hands out and takes its time for each.
type slowSource struct {
	identity.Source
	lists atomic.Int32
}

func (s *slowSource) RevocationList(ctx context.Context, authority string, partition int) ([]byte, error) {
	s.lists.Add(1)
	time.Sleep(100 * time.Millisecond)
	return s.Source.RevocationList(ctx, authority, partition)
}

func TestConnectionsAtTheSameTimeShareOneLoadOfTheList(t *testing.T) {
	authority := newAuthority(t, "test")
	source := &slowSource{Source: authority}
	server := newIdentity(t, authority, "k13")
	server.Trust().SetSource(source)
	peer := newIdentity(t, authority, "k05").Certificate()
	refused := make(chan error, 20)
	for range cap(refused) {
		go func() {
			_, err := server.Trust().Check([]*x509.Certificate{peer}, x509.ExtKeyUsageClientAuth)
			refused <- err
		}()
	}
	for range cap(refused) {
		if err := <-refused; err != nil {
			t.Error(err)
		}
	}
	if lists := source.lists.Load(); lists != 1 {
		t.Errorf("the list was loaded %d times", lists)
	}
}

func TestRequestForAnotherNameIsRefused(t *testing.T) {
	authority := newAuthority(t, "test")
	name, err := identity.NewName("test", "k09")
	if err != nil {
		t.Fatal(err)
	}
	other, err := identity.NewName("test", "k18")
	if err != nil {
		t.Fatal(err)
	}
	trust := newIdentity(t, authority, "k09").Trust()
	_, err = identity.New(context.Background(), name, trust,
		func(_ context.Context, request string) (identity.Issued, error) {
			return authority.Issue(other, request)
		})
	if !errors.Is(err, localca.ErrRequest) {
		t.Errorf("k09 got a certificate for k18: %v", err)
	}
}

func TestNames(t *testing.T) {
	for text, valid := range map[string]bool{
		"spiffe://acme/k13":                 true,
		"spiffe://acme.example/k09-graph-1": true,
		"spiffe://acme/k00":                 false,
		"spiffe://acme/k23":                 false,
		"spiffe://acme/k13/extra":           false,
		"spiffe://acme/K13":                 false,
		"https://acme/k13":                  false,
		"spiffe://user@acme/k13":            false,
		"spiffe://acme/k13?x=1":             false,
		"spiffe:///k13":                     false,
	} {
		uri, err := url.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		name, err := identity.ParseName(uri)
		if (err == nil) != valid {
			t.Errorf("%s: %v", text, err)
		}
		if err == nil && name.String() != text {
			t.Errorf("%s became %s", text, name)
		}
	}
}
