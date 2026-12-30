// Package providertest plays providers of models for tests: a site outside of the installation, and a
// provider with the interface of OpenAI that can also do what providers do wrong. No provider is ever
// called in a test, and nothing here runs in an installation.
package providertest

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
)

// Site is a host that does not belong to the installation. Its certificate has ML-DSA and comes from an
// authority that exists only for this site.
type Site struct {
	// Host is the address with the port, as the list of the operator has it.
	Host string
	// Anchor is the certificate of the authority in PEM form.
	Anchor []byte
}

// Start lets a handler answer on a free port of this machine until the test ends.
func Start(t *testing.T, handler http.Handler) *Site {
	t.Helper()
	authority, certificate := certify(t)
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS13}
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)
	return &Site{
		Host:   server.Listener.Addr().String(),
		Anchor: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: authority.Raw}),
	}
}

// certify returns a new authority and a certificate of it for this machine.
func certify(t *testing.T) (*x509.Certificate, tls.Certificate) {
	t.Helper()
	root := sign(t, &x509.Certificate{
		Subject: pkix.Name{CommonName: "Test authority of a provider"}, KeyUsage: x509.KeyUsageCertSign,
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
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	template.NotBefore, template.NotAfter = time.Now().Add(-time.Minute), time.Now().Add(time.Hour)
	parent, signer := template, any(private)
	if issuer != nil {
		parent, signer = issuer.Leaf, issuer.PrivateKey
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, private.PublicKey(), signer)
	if err != nil {
		t.Fatal(err)
	}
	made, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: private, Leaf: made}
}
