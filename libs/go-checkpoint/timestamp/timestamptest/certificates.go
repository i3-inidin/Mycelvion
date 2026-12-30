// The keys and certificates with which an authority signs.

package timestamptest

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/internal/form"
)

// forTimeStamps is the purpose of a key in ExtendedKeyUsage.
var forTimeStamps = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 3, 8}

// New returns the authority of a test, with a root of its own. It signs with ECDSA.
func New(t *testing.T) *Authority {
	t.Helper()
	rootKey, key := newKey(t), newKey(t)
	template := &x509.Certificate{
		Subject: pkix.Name{CommonName: "Root in a test"}, NotBefore: years(1990), NotAfter: years(2100),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	root := sign(t, template, template, rootKey.Public(), rootKey)
	made := &Authority{root: root, rootKey: rootKey}
	made.Trusted = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root.Raw})
	made.signer = Identity{
		Certificate: made.Certify(t, key.Public(), nil), Key: key,
		Algorithm: form.ECDSAWithSHA256, Options: crypto.SHA256, Digest: form.SHA256,
	}
	return made
}

// With returns an authority that signs with a certificate for time stamps from somebody else, and with
// its key for ML-DSA-65, both as tls.LoadX509KeyPair reads them. It is for a program that plays an
// authority where no test runs, such as the one of tools/stand.
func With(signer tls.Certificate) (*Authority, error) {
	key, isMLDSA := signer.PrivateKey.(*mldsa.PrivateKey)
	if !isMLDSA || key.PublicKey().Parameters() != mldsa.MLDSA65() {
		return nil, fmt.Errorf("a %T is no key for ML-DSA-65", signer.PrivateKey)
	}
	if signer.Leaf == nil {
		return nil, errors.New("there is no certificate")
	}
	return &Authority{signer: Identity{
		Certificate: signer.Leaf, Key: key,
		Algorithm: form.MLDSA65, Options: crypto.Hash(0), Digest: form.SHA512,
	}}, nil
}

// Template returns what a certificate for time stamps says. Whoever makes one can change it first, for
// example the time in which it is valid.
func Template() *x509.Certificate {
	return &x509.Certificate{
		Subject:   pkix.Name{CommonName: "Time stamps in a test"},
		NotBefore: years(1990), NotAfter: years(2100), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtraExtensions: []pkix.Extension{{
			Id: form.ExtendedKeyUsage, Critical: true, Value: marshal([]asn1.ObjectIdentifier{forTimeStamps}, ""),
		}},
	}
}

// Certify returns a certificate for time stamps from the root of an authority that New has made. A test
// can change what it says before it is signed.
func (a *Authority) Certify(
	t *testing.T, key crypto.PublicKey, change func(*x509.Certificate),
) *x509.Certificate {
	t.Helper()
	template := Template()
	if change != nil {
		change(template)
	}
	return sign(t, template, a.root, key, a.rootKey)
}

// years returns the beginning of a year.
func years(year int) time.Time { return time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC) }

// newKey returns a key for ECDSA.
func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// sign makes a certificate.
func sign(
	t *testing.T, template, by *x509.Certificate, key crypto.PublicKey, with crypto.Signer,
) *x509.Certificate {
	t.Helper()
	raw, err := x509.CreateCertificate(rand.Reader, template, by, key, with)
	if err != nil {
		t.Fatal(err)
	}
	made, err := x509.ParseCertificate(raw)
	if err != nil {
		t.Fatal(err)
	}
	return made
}
