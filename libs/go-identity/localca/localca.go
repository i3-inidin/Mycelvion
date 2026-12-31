// Package localca is a certificate authority inside one process. Tests use it to give components
// certificates, and the development stand-in of K22 (ADR-0021) serves it over the K22 contract. It
// keeps its key in memory or in a file, so it must never run outside the profile development; K22 in
// every other profile is Catenarch.
package localca

import (
	"context"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
)

// ID names the authority in certificates and addresses.
const ID = "development"

// Lifetimes of K22 LLD 3 and 4; the root of a stand-in needs no more than a year.
const (
	lifetime     = 24 * time.Hour
	backdate     = 5 * time.Minute
	rootLifetime = 365 * 24 * time.Hour
	listLifetime = 24 * time.Hour
)

// ErrRequest is wrapped when a certificate request does not meet the profile.
var ErrRequest = errors.New("certificate request refused")

// Authority issues, lists and revokes component certificates of one installation.
type Authority struct {
	installation string
	address      string
	key          *mldsa.PrivateKey
	root         *x509.Certificate

	mu        sync.Mutex
	version   int
	number    int64
	revoked   map[string]time.Time
	withdrawn []identity.ManifestEntry
}

// New creates an authority with a new key. The address is the one components reach it at; it goes
// into certificates as the address of the revocation list.
func New(installation, address string) (*Authority, error) {
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		return nil, fmt.Errorf("create authority key: %w", err)
	}
	now := time.Now()
	template := &x509.Certificate{
		Subject:               pkix.Name{CommonName: "Mycelvion development root " + installation},
		NotBefore:             now.Add(-backdate),
		NotAfter:              now.Add(rootLifetime),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.PublicKey(), key)
	if err != nil {
		return nil, fmt.Errorf("create authority certificate: %w", err)
	}
	return open(installation, address, key, der)
}

// open builds an authority from its key and certificate.
func open(installation, address string, key *mldsa.PrivateKey, der []byte) (*Authority, error) {
	root, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("read authority certificate: %w", err)
	}
	return &Authority{
		installation: installation,
		address:      address,
		key:          key,
		root:         root,
		version:      1,
		revoked:      map[string]time.Time{},
	}, nil
}

// BundleKey returns the key that verifies the trust bundle. An installer hands it to components.
func (a *Authority) BundleKey() *mldsa.PublicKey {
	return a.key.PublicKey()
}

// Issue creates a certificate for a name from a PEM certificate request. The request must carry an
// ML-DSA-65 key, be signed with it, and ask for exactly this name.
func (a *Authority) Issue(name identity.Name, request string) (identity.Issued, error) {
	public, err := check(name, request)
	if err != nil {
		return identity.Issued{}, err
	}
	now := time.Now()
	template := &x509.Certificate{
		NotBefore:             now.Add(-backdate),
		NotAfter:              now.Add(lifetime),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		URIs:                  []*url.URL{name.URI()},
		CRLDistributionPoints: []string{
			fmt.Sprintf("%s/v1/tenants/%s/authorities/%s/lists/0", a.address, a.installation, ID),
		},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, a.root, public, a.key)
	if err != nil {
		return identity.Issued{}, fmt.Errorf("sign certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return identity.Issued{}, fmt.Errorf("read signed certificate: %w", err)
	}
	return identity.Issued{
		Issuer:         ID,
		Serial:         leaf.SerialNumber.Text(16),
		Certificate:    encode("CERTIFICATE", der),
		Chain:          []string{encode("CERTIFICATE", a.root.Raw)},
		Profile:        identity.Profile,
		ProfileVersion: 1,
		NotBefore:      leaf.NotBefore,
		NotAfter:       leaf.NotAfter,
	}, nil
}

// check reads a request and returns its key when the request meets the profile.
func check(name identity.Name, request string) (*mldsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(request))
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		return nil, fmt.Errorf("not a PEM request: %w", ErrRequest)
	}
	parsed, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRequest, err)
	}
	if err := parsed.CheckSignature(); err != nil {
		return nil, fmt.Errorf("no proof of the key: %w: %w", ErrRequest, err)
	}
	public, ok := parsed.PublicKey.(*mldsa.PublicKey)
	if !ok || public.Parameters() != mldsa.MLDSA65() {
		return nil, fmt.Errorf("key is not ML-DSA-65: %w", ErrRequest)
	}
	if len(parsed.URIs) != 1 || parsed.URIs[0].String() != name.String() {
		return nil, fmt.Errorf("request is not for %s: %w", name.Component, ErrRequest)
	}
	return public, nil
}

// Revoke puts a certificate on the revocation list.
func (a *Authority) Revoke(serial string) error {
	if _, ok := new(big.Int).SetString(serial, 16); !ok {
		return fmt.Errorf("serial %.80q: %w", serial, ErrRequest)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, done := a.revoked[serial]; !done {
		a.revoked[serial] = time.Now()
	}
	return nil
}

// Withdraw marks a certificate as withdrawn in the next bundle, as Catenarch does for a CA that
// must no longer be trusted.
func (a *Authority) Withdraw(certificate *x509.Certificate) {
	digest := sha256.Sum256(certificate.Raw)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.version++
	a.withdrawn = append(a.withdrawn, identity.ManifestEntry{SHA256: hex.EncodeToString(digest[:])})
}

// RevocationList implements identity.Source. Every call signs a new list.
func (a *Authority) RevocationList(_ context.Context, authority string, partition int) ([]byte, error) {
	if authority != ID || partition != 0 {
		return nil, fmt.Errorf("no list %.80s/%d", authority, partition)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.number = max(a.number+1, time.Now().UnixMilli())
	now := time.Now()
	template := &x509.RevocationList{
		Number:     big.NewInt(a.number),
		ThisUpdate: now.Add(-backdate),
		NextUpdate: now.Add(listLifetime),
	}
	for serial, when := range a.revoked {
		number, _ := new(big.Int).SetString(serial, 16)
		template.RevokedCertificateEntries = append(template.RevokedCertificateEntries,
			x509.RevocationListEntry{SerialNumber: number, RevocationTime: when})
	}
	der, err := x509.CreateRevocationList(rand.Reader, template, a.root, a.key)
	if err != nil {
		return nil, fmt.Errorf("sign revocation list: %w", err)
	}
	return der, nil
}

// Bundle implements identity.Source.
func (a *Authority) Bundle(context.Context) (identity.SignedBundle, error) {
	a.mu.Lock()
	version, withdrawn := a.version, a.withdrawn
	a.mu.Unlock()
	text := encode("CERTIFICATE", a.root.Raw)
	digest, bundle := sha256.Sum256(a.root.Raw), sha256.Sum256([]byte(text))
	anchor := identity.ManifestEntry{SHA256: hex.EncodeToString(digest[:]), Subject: a.root.Subject.String()}
	manifest, err := json.Marshal(identity.Manifest{
		Form:          1,
		Domain:        a.installation,
		Hierarchy:     identity.PostQuantum,
		Version:       version,
		Issued:        time.Now().UTC().Format(time.RFC3339),
		Anchors:       []identity.ManifestEntry{anchor},
		Intermediates: []identity.ManifestEntry{},
		Withdrawn:     withdrawn,
		BundleSHA256:  hex.EncodeToString(bundle[:]),
	})
	if err != nil {
		return identity.SignedBundle{}, fmt.Errorf("encode manifest: %w", err)
	}
	return Sign(a.key, text, manifest)
}

// Sign makes the published form of a bundle from its certificates and its manifest.
func Sign(key *mldsa.PrivateKey, certificates string, manifest []byte) (identity.SignedBundle, error) {
	keyID, err := identity.EnvelopeKeyID(key.PublicKey())
	if err != nil {
		return identity.SignedBundle{}, err
	}
	signature, err := key.Sign(nil, identity.EnvelopeMessage(identity.BundleDomain, manifest), &mldsa.Options{})
	if err != nil {
		return identity.SignedBundle{}, fmt.Errorf("sign manifest: %w", err)
	}
	envelope, err := asn1.Marshal(identity.Envelope{
		Payload: manifest, Algorithm: "ML-DSA-65", KeyID: keyID, Signature: signature,
	})
	if err != nil {
		return identity.SignedBundle{}, fmt.Errorf("encode envelope: %w", err)
	}
	public, err := x509.MarshalPKIXPublicKey(key.PublicKey())
	if err != nil {
		return identity.SignedBundle{}, fmt.Errorf("encode bundle key: %w", err)
	}
	return identity.SignedBundle{
		Hierarchy:   identity.PostQuantum,
		Version:     1,
		Bundle:      certificates,
		Manifest:    string(manifest),
		Signature:   base64.StdEncoding.EncodeToString(envelope),
		Key:         encode("PUBLIC KEY", public),
		PublishedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// Identity gives a component of this process its identity without a call to K22: K22 itself, and
// every component in a test.
func (a *Authority) Identity(ctx context.Context, component string) (*identity.Identity, error) {
	name, err := identity.NewName(a.installation, component)
	if err != nil {
		return nil, err
	}
	trust, err := identity.NewTrust(ctx, a.installation, a.BundleKey(), a)
	if err != nil {
		return nil, err
	}
	return identity.New(ctx, name, trust, func(_ context.Context, request string) (identity.Issued, error) {
		return a.Issue(name, request)
	})
}

// encode returns the PEM form of a DER value.
func encode(kind string, der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}))
}
