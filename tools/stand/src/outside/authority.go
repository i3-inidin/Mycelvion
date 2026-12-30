// The authority whose word browsers and units take for the addresses of the outside world. K22 has
// nothing to do with it.

package outside

import (
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// life is how long a certificate is good. No stand runs longer.
const life = 24 * time.Hour

// authority issues certificates with ML-DSA keys, which is all that units accept.
type authority struct {
	key         *mldsa.PrivateKey
	certificate *x509.Certificate
}

// newAuthority returns an authority that nobody knew before.
func newAuthority() (*authority, error) {
	template := &x509.Certificate{
		Subject:  pkix.Name{CommonName: "Outside world of the stand"},
		KeyUsage: x509.KeyUsageCertSign, IsCA: true, BasicConstraintsValid: true,
	}
	made := &authority{certificate: template}
	key, certificate, err := made.sign(template)
	if err != nil {
		return nil, err
	}
	made.key = key
	made.certificate, err = x509.ParseCertificate(certificate)
	return made, err
}

// sign returns a certificate for a new key, and the key. The first one is that of the authority itself.
func (a *authority) sign(template *x509.Certificate) (*mldsa.PrivateKey, []byte, error) {
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		return nil, nil, err
	}
	signer := a.key
	if signer == nil {
		signer = key
	}
	template.NotBefore, template.NotAfter = time.Now().Add(-time.Minute), time.Now().Add(life)
	certificate, err := x509.CreateCertificate(rand.Reader, template, a.certificate, key.PublicKey(), signer)
	return key, certificate, err
}

// certify returns key and certificate of a program that answers for hosts, as one PEM text.
func (a *authority) certify(hosts ...string) ([]byte, error) {
	return a.issue(&x509.Certificate{
		DNSNames: hosts, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
}

// issue returns a new key and a certificate for it as one PEM text.
func (a *authority) issue(template *x509.Certificate) ([]byte, error) {
	key, certificate, err := a.sign(template)
	if err != nil {
		return nil, err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return append(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), certificateText(certificate)...),
		nil
}

// anchor returns the certificate of the authority in PEM.
func (a *authority) anchor() []byte {
	return certificateText(a.certificate.Raw)
}

func certificateText(certificate []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate})
}

// Trust returns the TLS settings of somebody who knows the outside world, such as a browser. They allow
// what the whole platform allows, TLS 1.3 with a post-quantum key exchange.
func Trust(directory string) (*tls.Config, error) {
	text, err := fs.ReadFile(os.DirFS(directory), anchorFile)
	if err != nil {
		return nil, err
	}
	anchors := x509.NewCertPool()
	if !anchors.AppendCertsFromPEM(text) {
		return nil, errors.New("the authority of the outside world has no certificate")
	}
	settings := modern()
	settings.RootCAs = anchors
	return settings, nil
}

// shown returns the TLS settings of a program with its certificate.
func shown(directory string) (*tls.Config, error) {
	certificate, err := issued(directory, identityFile)
	if err != nil {
		return nil, err
	}
	settings := modern()
	settings.Certificates = []tls.Certificate{certificate}
	return settings, nil
}

// issued returns a key with its certificate from one file.
func issued(directory, file string) (tls.Certificate, error) {
	name := filepath.Join(directory, file)
	return tls.LoadX509KeyPair(name, name)
}

func modern() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519MLKEM768}}
}
