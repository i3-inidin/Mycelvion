// Tests of the certificate of a door and of what it leaves out of the log.

package door

import (
	"crypto/mldsa"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// issue returns the content of a file with a certificate that has a number and ends after a time.
func issue(t *testing.T, number int64, life time.Duration) []byte {
	t.Helper()
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(number), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(life),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, private.Public(), private)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})...)
}

func TestADoorFollowsItsCertificate(t *testing.T) {
	shown := &certificate{file: filepath.Join(t.TempDir(), "outside.pem"), log: slog.New(slog.DiscardHandler)}
	put := func(content []byte) {
		if err := os.WriteFile(shown.file, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(issue(t, 1, 90*24*time.Hour))
	if err := errors.Join(shown.load(), shown.state()); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		name    string
		content []byte
		serial  int64
		state   string
	}{
		{"a file that is broken", []byte("nothing"), 1, "use the certificate"},
		{"a new certificate", issue(t, 2, 90*24*time.Hour), 2, ""},
		{"one that ends soon", issue(t, 3, 24*time.Hour), 3, "ends on"},
		{"one that has ended", issue(t, 4, -time.Minute), 4, "ended on"},
	} {
		put(step.content)
		shown.refresh()
		if serial := shown.current.Load().Leaf.SerialNumber.Int64(); serial != step.serial {
			t.Errorf("%s: the door shows certificate %d", step.name, serial)
		}
		state := shown.state()
		if (state == nil) != (step.state == "") || (state != nil && !strings.Contains(state.Error(), step.state)) {
			t.Errorf("%s: the health report says %v", step.name, state)
		}
	}
}

func TestTextsHaveNoAddresses(t *testing.T) {
	harmless := "a bad face at 12:30:15, version 1.27.5, k01.halted.log"
	for given, want := range map[string]string{
		"TLS handshake error from 203.0.113.7:51234: EOF":    "TLS handshake error from [address]: EOF",
		"TLS handshake error from [2001:db8::7]:51234: EOF":  "TLS handshake error from [address]: EOF",
		"write tcp 10.0.0.1:443->203.0.113.7:5: broken pipe": "write tcp [address]->[address]: broken pipe",
		"read [fe80::1%eth0]:443, then 2001:db8::7.":         "read [address], then [address].",
		harmless: harmless,
	} {
		if got := withoutAddresses(given); got != want {
			t.Errorf("%q becomes %q", given, got)
		}
	}
}

func TestALogLineHasNoAddresses(t *testing.T) {
	var written strings.Builder
	log := slog.New(discreet{slog.NewTextHandler(&written, nil)})
	cause := errors.New("dial 203.0.113.7:1: refused")
	log.With("target", "203.0.113.7").Warn("answer not sent", "error", cause, "status", 200,
		slog.Group("more", "peer", "203.0.113.7:51234"))
	if line := written.String(); strings.Contains(line, "203.0.113") || strings.Count(line, "[address]") != 3 ||
		!strings.Contains(line, "status=200") {
		t.Errorf("line %s", line)
	}
}
