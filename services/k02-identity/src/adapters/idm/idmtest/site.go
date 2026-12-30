// Package idmtest gives tests an IDM as a customer has one. New returns a small one inside the test
// that says whatever the test wants; StartKeycloak runs a real one in a container. K02 itself never
// has an IDM.
package idmtest

import (
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
)

// Client is how an IDM knows K02.
type Client struct {
	ID        string
	Redirects []string
	// Keys verify the statements with which K02 proves itself.
	Keys jose.KeySet
}

// Person is somebody with an account at an IDM.
type Person struct {
	Subject, User, Display, Email string
	// Groups are identifiers at the small IDM and paths, e.g. /staff/works, at Keycloak.
	Groups []string
}

// Site is an address on this machine that K02 accepts as that of an IDM: TLS with an ML-DSA
// certificate of an authority that exists only for this site.
type Site struct {
	// Address begins with https, Anchor is the certificate of the authority in PEM.
	Address, Anchor string

	server *httptest.Server
	roots  *x509.CertPool
}

// newSite returns a site that does not answer yet. Its address is already known, so that whatever
// will answer there can be told.
func newSite(t *testing.T) *Site {
	t.Helper()
	server := httptest.NewUnstartedServer(nil)
	t.Cleanup(server.Close)
	authority, certificate := certify(t)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS13}
	roots := x509.NewCertPool()
	roots.AddCert(authority)
	return &Site{
		Address: "https://" + server.Listener.Addr().String(),
		Anchor:  string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: authority.Raw})),
		server:  server, roots: roots,
	}
}

// serve lets a handler answer.
func (s *Site) serve(handler http.Handler) {
	s.server.Config.Handler = handler
	s.server.StartTLS()
}

// Stop makes the site unreachable.
func (s *Site) Stop() { s.server.Close() }

// Way returns the transport over which a browser reaches the site, by the host of its address.
func (s *Site) Way() map[string]http.RoundTripper {
	return map[string]http.RoundTripper{
		s.server.Listener.Addr().String(): &http.Transport{
			TLSClientConfig:   &tls.Config{RootCAs: s.roots, MinVersion: tls.VersionTLS13},
			DisableKeepAlives: true,
		},
	}
}

// certify returns a new authority and a certificate of it for this machine.
func certify(t *testing.T) (*x509.Certificate, tls.Certificate) {
	t.Helper()
	root := sign(t, &x509.Certificate{
		Subject: pkix.Name{CommonName: "Test authority of an IDM"}, KeyUsage: x509.KeyUsageCertSign,
		BasicConstraintsValid: true, IsCA: true,
	}, nil)
	leaf := sign(t, &x509.Certificate{
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
	}, &root)
	return root.Leaf, leaf
}

// sign returns a certificate with a new key, signed by an issuer or, without one, by itself.
func sign(t *testing.T, template *x509.Certificate, issuer *tls.Certificate) tls.Certificate {
	t.Helper()
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	template.NotBefore, template.NotAfter = time.Now().Add(-time.Minute), time.Now().Add(time.Hour)
	parent, signer := template, any(key)
	if issuer != nil {
		parent, signer = issuer.Leaf, issuer.PrivateKey
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, key.PublicKey(), signer)
	if err != nil {
		t.Fatal(err)
	}
	made, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: made}
}
