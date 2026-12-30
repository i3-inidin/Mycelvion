// The identity of a running component: first certificate, renewal, and refreshed trust (K22 LLD 4, 5).

package identity

import (
	"bytes"
	"context"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"sync/atomic"
	"time"
)

// renewalRetry is the pause between attempts to renew; a certificate has eight hours left when the
// first attempt is made.
const renewalRetry = time.Minute

// Enrolment is what the installer gives a component for its first start (K22 LLD 4).
type Enrolment struct {
	Name Name
	// Address of K22, an https URL.
	Address string
	// Credential is valid once, for this name.
	Credential string
	// BundleKey verifies the trust bundle; it comes with the package, never from K22.
	BundleKey *mldsa.PublicKey
	// State is a file on the unit's own memory file system that keeps certificate and key over a
	// restart of the process, because the credential is valid once. Empty means: do not keep them.
	State string
}

// Issuer creates the next certificate of a component; the K22 client, or the authority itself for
// K22 and in tests.
type Issuer func(ctx context.Context, request string) (Issued, error)

// Identity is a component's certificate with its private key and its trust in peers. It is safe for
// concurrent use; TLS settings made from it always use the newest certificate.
type Identity struct {
	name    Name
	trust   *Trust
	issue   Issuer
	current atomic.Pointer[tls.Certificate]
	overdue atomic.Bool
	state   string
}

// Enrol gets the first certificate from K22, or goes on with the kept one after a restart. The trust
// bundle is loaded first, over a connection that is not authenticated yet; that is safe because the
// bundle carries its own signature. The credential is sent only after K22 has proved its name
// against that bundle.
func Enrol(ctx context.Context, enrolment Enrolment) (*Identity, error) {
	unverified := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		CurvePreferences:   []tls.CurveID{tls.X25519MLKEM768},
		InsecureSkipVerify: true, //nolint:gosec // only for the bundle, which is verified by its signature
	}
	first, err := newAuthority(enrolment.Address, enrolment.Name.Installation, unverified)
	if err != nil {
		return nil, err
	}
	trust, err := NewTrust(ctx, enrolment.Name.Installation, enrolment.BundleKey, first)
	if err != nil {
		return nil, err
	}
	// Newer bundles and the lists come over connections that check K22's chain and name. They cannot
	// check its revocation: that needs the very list they load, which carries its own signature.
	if trust.source, err = enrolment.authority(trust.identify); err != nil {
		return nil, err
	}
	created := &Identity{name: enrolment.Name, trust: trust, state: enrolment.State}
	if unusable := created.restore(); unusable != nil {
		if err := created.redeem(ctx, enrolment); err != nil {
			return nil, fmt.Errorf("first certificate: %w", errors.Join(err, unusable))
		}
	}
	// From here on the component proves itself with its own certificate.
	own, err := newAuthority(enrolment.Address, enrolment.Name.Installation, created.ClientTLS(authorityComponent))
	if err != nil {
		return nil, err
	}
	created.issue = own.renew
	return created, nil
}

// authority returns a client of K22 without a certificate of its own, which checks K22's as given.
func (e Enrolment) authority(decide check) (*authority, error) {
	settings := &tls.Config{MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519MLKEM768}}
	verifyServer(settings, authorityComponent, decide)
	return newAuthority(e.Address, e.Name.Installation, settings)
}

// redeem gets the first certificate with the single-use credential.
func (i *Identity) redeem(ctx context.Context, enrolment Enrolment) error {
	proven, err := enrolment.authority(i.trust.Check)
	if err != nil {
		return err
	}
	i.issue = func(ctx context.Context, request string) (Issued, error) {
		return proven.enrol(ctx, enrolment.Credential, request)
	}
	return i.Renew(ctx)
}

// New creates an identity whose certificates come from the given issuer.
func New(ctx context.Context, name Name, trust *Trust, issue Issuer) (*Identity, error) {
	created := &Identity{name: name, trust: trust, issue: issue}
	if err := created.Renew(ctx); err != nil {
		return nil, err
	}
	return created, nil
}

// Name returns the component's own name.
func (i *Identity) Name() Name {
	return i.name
}

// Trust returns the check of peers.
func (i *Identity) Trust() *Trust {
	return i.trust
}

// Certificate returns the current certificate.
func (i *Identity) Certificate() *x509.Certificate {
	return i.current.Load().Leaf
}

// Renew gets a certificate for a new key. The key is created here and never leaves the process.
func (i *Identity) Renew(ctx context.Context) error {
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		return fmt.Errorf("create certificate key: %w", err)
	}
	template := &x509.CertificateRequest{URIs: []*url.URL{i.name.URI()}}
	request, err := x509.CreateCertificateRequest(rand.Reader, template, key)
	if err != nil {
		return fmt.Errorf("create certificate request: %w", err)
	}
	text := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: request})
	issued, err := i.issue(ctx, string(text))
	if err != nil {
		return fmt.Errorf("get certificate for %s: %w", i.name.Component, err)
	}
	certificate, err := issued.usable(i.name, key)
	if err != nil {
		return err
	}
	i.current.Store(certificate)
	return i.keep(certificate)
}

// usable checks that K22 returned a certificate for the requested name and key, and pairs both.
func (c Issued) usable(name Name, key *mldsa.PrivateKey) (*tls.Certificate, error) {
	result := &tls.Certificate{PrivateKey: key}
	for index, text := range append([]string{c.Certificate}, c.Chain...) {
		block, _ := pem.Decode([]byte(text))
		if block == nil {
			return nil, fmt.Errorf("certificate %d is not PEM: %w", index, ErrAuthority)
		}
		result.Certificate = append(result.Certificate, block.Bytes)
	}
	leaf, err := x509.ParseCertificate(result.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("read own certificate: %w", err)
	}
	got, err := NameOf(leaf)
	if err != nil {
		return nil, err
	}
	public, isMLDSA := leaf.PublicKey.(*mldsa.PublicKey)
	if got != name || !isMLDSA || !bytes.Equal(public.Bytes(), key.PublicKey().Bytes()) {
		return nil, fmt.Errorf("certificate for another name or key: %w", ErrAuthority)
	}
	result.Leaf = leaf
	return result, nil
}

// Run keeps certificate, bundle and lists current until the context ends. It never stops the
// component: a failed refresh goes to report, shows in Degraded and is tried again at the next
// interval.
func (i *Identity) Run(ctx context.Context, report func(error)) {
	bundles, lists := time.NewTicker(bundleRefresh), time.NewTicker(listRefresh)
	defer bundles.Stop()
	defer lists.Stop()
	renewal := time.NewTimer(i.untilRenewal())
	defer renewal.Stop()
	for {
		var err error
		select {
		case <-ctx.Done():
			return
		case <-bundles.C:
			err = i.trust.refreshBundle(ctx)
		case <-lists.C:
			err = i.trust.refreshLists(ctx)
		case <-renewal.C:
			err = i.Renew(ctx)
			i.overdue.Store(err != nil)
			renewal.Reset(max(i.untilRenewal(), renewalRetry))
		}
		if err != nil {
			report(err)
		}
	}
}

// untilRenewal returns the time until two thirds of the certificate's life have passed.
func (i *Identity) untilRenewal() time.Duration {
	leaf := i.Certificate()
	life := leaf.NotAfter.Sub(leaf.NotBefore)
	return time.Until(leaf.NotBefore.Add(life * 2 / 3))
}

// Degraded returns why the identity is not in its normal state, or nil.
func (i *Identity) Degraded() error {
	var own error
	if end := i.Certificate().NotAfter; !time.Now().Before(end) {
		own = errors.New("own certificate has expired")
	} else if i.overdue.Load() {
		own = fmt.Errorf("own certificate could not be renewed and ends at %s", end.Format(time.RFC3339))
	}
	return errors.Join(own, i.trust.Degraded())
}
