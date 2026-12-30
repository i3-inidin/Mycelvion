// Tests of a door as callers from outside see it.

package door_test

import (
	"context"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/door"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
)

// host is the name of the door in its certificate.
const host = "door.example.org"

// certify writes a certificate that nobody of the installation knows into a file.
func certify(t *testing.T) (file string, trusted *x509.CertPool) {
	t.Helper()
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{host},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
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
	trusted = x509.NewCertPool()
	trusted.AddCert(own)
	file = filepath.Join(t.TempDir(), "outside.pem")
	if err := os.WriteFile(file, door.Bundle(t, der, private), 0o600); err != nil {
		t.Fatal(err)
	}
	return file, trusted
}

// open runs a unit with a door that answers everybody, and returns the address of the door.
func open(t *testing.T, file string) (address string, log *servicetest.Log) {
	t.Helper()
	log = servicetest.NewLog()
	settings := map[string]string{"OUTSIDE_LISTEN": "127.0.0.1:0", "OUTSIDE_CERTIFICATE_FILE": file}
	_, err := unittest.Run(t, servicetest.New(t), "k01", settings, func(ctx context.Context, base *unit.Base) error {
		base.Log = slog.New(log)
		opened, err := door.Open(ctx, base)
		if err != nil {
			return err
		}
		opened.Serve(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return log.Attribute(t, "outer door open", "address"), log
}

func TestAStrangerComesInWithoutACertificate(t *testing.T) {
	file, trusted := certify(t)
	address, _ := open(t, file)
	asked := false
	transport := &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs: trusted, ServerName: host, MinVersion: tls.VersionTLS13,
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			asked = true
			return &tls.Certificate{}, nil
		},
	}}
	defer transport.CloseIdleConnections()
	response, err := (&http.Client{Transport: transport}).Get("https://" + address)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent || asked {
		t.Errorf("status %d, asked for a certificate: %t", response.StatusCode, asked)
	}
	if response.TLS.CurveID != tls.X25519MLKEM768 {
		t.Errorf("key exchange %s", response.TLS.CurveID)
	}
}

func TestTheLogHasNoAddressOfADevice(t *testing.T) {
	file, _ := certify(t)
	address, log := open(t, file)
	device, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := device.Write([]byte("no TLS at all\n\n")); err != nil {
		t.Fatal(err)
	}
	said := log.Attribute(t, "connection failed", "error")
	_ = device.Close()
	if !strings.Contains(said, "[address]") || strings.Contains(said, "127.0.0.1") {
		t.Errorf("the log says %q", said)
	}
}

func TestADoorNeedsItsCertificate(t *testing.T) {
	broken := filepath.Join(t.TempDir(), "broken.pem")
	if err := os.WriteFile(broken, []byte("nothing"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, file := range map[string]string{"no setting": "", "no file": broken + "x", "no certificate": broken} {
		_, err := unittest.Run(t, servicetest.New(t), "k01", map[string]string{"OUTSIDE_CERTIFICATE_FILE": file},
			func(ctx context.Context, base *unit.Base) error {
				_, err := door.Open(ctx, base)
				return err
			})
		if err == nil {
			t.Errorf("%s: the unit starts", name)
		}
	}
}
