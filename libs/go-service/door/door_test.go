// Tests of a door as callers from outside see it.

package door_test

import (
	"context"
	"crypto/tls"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/door"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
)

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
	outside := servicetest.NewOutside(t, "door.example.org")
	address, _ := open(t, outside.File)
	browser, asked := outside.Browser(address), false
	browser.Transport.(*http.Transport).TLSClientConfig.GetClientCertificate = func(
		*tls.CertificateRequestInfo,
	) (*tls.Certificate, error) {
		asked = true
		return &tls.Certificate{}, nil
	}
	response, err := browser.Get("https://door.example.org")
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
	address, log := open(t, servicetest.NewOutside(t, "door.example.org").File)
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
