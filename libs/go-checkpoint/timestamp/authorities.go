// Whom a reader trusts.

package timestamp

import (
	"bytes"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/internal/form"
)

// leastRSA is the length in bits of the shortest RSA key whose signatures count.
const leastRSA = 2048

// Authorities are the certificates a reader trusts: those of time-stamping authorities, or of those who
// certify them. Which ones are qualified under eIDAS stands in the trusted lists of the EU; the reader
// takes the certificates from there.
type Authorities struct {
	pool *x509.CertPool
}

// ParseAuthorities reads the certificates that count for time stamps, in PEM form.
func ParseAuthorities(text []byte) (*Authorities, error) {
	pool, err := ParseCertificates(text)
	if err != nil {
		return nil, err
	}
	return &Authorities{pool}, nil
}

// ParseCertificates reads certificates in PEM form, one after the other. Text between them is ignored, but
// a certificate that is damaged is an error: left out, it would only show when its owner is refused.
func ParseCertificates(text []byte) (*x509.CertPool, error) {
	pool, count := x509.NewCertPool(), 0
	for block, rest := pem.Decode(text); block != nil; block, rest = pem.Decode(rest) {
		if block.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("a %.40q is no certificate", block.Type)
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("certificate %d: %w", count+1, err)
		}
		pool.AddCert(certificate)
		count++
	}
	switch begun := bytes.Count(text, []byte("-----BEGIN ")); {
	case begun == 0:
		return nil, errors.New("there is no certificate")
	case begun != count:
		return nil, fmt.Errorf("%d of %d certificates cannot be read", begun-count, begun)
	}
	return pool, nil
}

// vouch checks that a certificate was one for time stamps at a time, and that the reader trusts it or
// somebody who certified it. The others may be links between the two.
func (a *Authorities) vouch(signer *x509.Certificate, others []*x509.Certificate, at time.Time) error {
	if !slices.Equal(signer.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageTimeStamping}) ||
		len(signer.UnknownExtKeyUsage) > 0 || !strict(signer) {
		return fmt.Errorf("the certificate of %q is not one for time stamps alone", signer.Subject)
	}
	if key, isRSA := signer.PublicKey.(*rsa.PublicKey); isRSA && key.N.BitLen() < leastRSA {
		return fmt.Errorf("the key of %q has only %d bits", signer.Subject, key.N.BitLen())
	}
	between := x509.NewCertPool()
	for _, other := range others {
		between.AddCert(other)
	}
	_, err := signer.Verify(x509.VerifyOptions{
		Roots: a.pool, Intermediates: between, CurrentTime: at,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageTimeStamping},
	})
	if err != nil {
		return fmt.Errorf("the certificate of %q: %w", signer.Subject, err)
	}
	return nil
}

// strict reports whether nobody may overlook what the key of a certificate is for (RFC 3161, 2.3).
func strict(certificate *x509.Certificate) bool {
	for _, extension := range certificate.Extensions {
		if extension.Id.Equal(form.ExtendedKeyUsage) {
			return extension.Critical
		}
	}
	return false
}
