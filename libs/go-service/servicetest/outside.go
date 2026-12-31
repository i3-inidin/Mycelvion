// The world outside an installation, for tests of units with an outer door (package door): a host that
// browsers know, and the browsers.

package servicetest

import (
	"context"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// Outside is a host of the outside world with an authority that only its browsers trust.
type Outside struct {
	// File has the certificate for the host with its key, as an operator gives it to a unit.
	File string

	t       *testing.T
	host    string
	trusted *x509.CertPool
}

// NewOutside makes a host; its certificate is good for a year.
func NewOutside(t *testing.T, host string) *Outside {
	t.Helper()
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{host},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(1, 0, 0),
		IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, private.Public(), private)
	if err != nil {
		t.Fatal(err)
	}
	own, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	outside := &Outside{
		File: filepath.Join(t.TempDir(), "outside.pem"), t: t, host: host, trusted: x509.NewCertPool(),
	}
	outside.trusted.AddCert(own)
	content := slices.Concat(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}),
	)
	if err := os.WriteFile(outside.File, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return outside
}

// Browser returns a browser that keeps cookies. All its connections go to the network address of a
// door, whatever the host in an address is, and the door must show the certificate of the host.
func (o *Outside) Browser(door string) *http.Client {
	o.t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		o.t.Fatal(err)
	}
	transport := &http.Transport{
		TLSClientConfig:   &tls.Config{RootCAs: o.trusted, ServerName: o.host, MinVersion: tls.VersionTLS13},
		ForceAttemptHTTP2: true,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, door)
		},
	}
	o.t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Jar: jar, Transport: transport, Timeout: time.Minute}
}
