// Trust in peers: the current bundle, the revocation lists, and the check of a presented chain
// (K22 LLD 5).

package identity

import (
	"context"
	"crypto/mldsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"sync"
	"time"
)

// The intervals of K22 LLD 5.
const (
	bundleRefresh = 10 * time.Minute
	listRefresh   = 5 * time.Minute
	listLimit     = time.Hour
	fetchTimeout  = 5 * time.Second
)

// ErrUntrusted is wrapped when a peer's certificate is not one of this installation.
var ErrUntrusted = errors.New("peer certificate is not trusted")

// ErrRevoked is wrapped when a peer's certificate was revoked or withdrawn.
var ErrRevoked = errors.New("peer certificate is revoked")

// ErrNoFreshList is wrapped when a new peer cannot be checked, because no revocation list younger
// than one hour is available. The peer is refused, never accepted unchecked.
var ErrNoFreshList = errors.New("no fresh revocation list")

// Source delivers trust material: the K22 client, or the authority itself inside K22.
type Source interface {
	// Bundle returns the newest signed trust bundle.
	Bundle(ctx context.Context) (SignedBundle, error)
	// RevocationList returns the newest list of one partition of an authority in DER.
	RevocationList(ctx context.Context, authority string, partition int) ([]byte, error)
}

// Trust checks peers. It is safe for concurrent use.
type Trust struct {
	installation string
	key          *mldsa.PublicKey
	source       Source
	now          func() time.Time

	mu     sync.Mutex
	bundle Bundle
	loaded time.Time
	lists  map[listKey]*list
	// loads are the lists that are on their way from K22.
	loads map[listKey]*load
}

// NewTrust creates the trust of one installation from the bundle key installed out of band and
// loads the first bundle.
func NewTrust(ctx context.Context, installation string, key *mldsa.PublicKey, source Source) (*Trust, error) {
	trust := &Trust{
		installation: installation,
		key:          key,
		source:       source,
		now:          time.Now,
		lists:        map[listKey]*list{},
		loads:        map[listKey]*load{},
	}
	if err := trust.refreshBundle(ctx); err != nil {
		return nil, err
	}
	return trust, nil
}

// refreshBundle loads the newest bundle. An older version than the current one is refused.
func (t *Trust) refreshBundle(ctx context.Context) error {
	signed, err := t.source.Bundle(ctx)
	if err != nil {
		return fmt.Errorf("load trust bundle: %w", err)
	}
	bundle, err := signed.Verify(t.installation, t.key)
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if bundle.Version < t.bundle.Version {
		return fmt.Errorf("version %d after version %d: %w", bundle.Version, t.bundle.Version, ErrBundle)
	}
	t.bundle, t.loaded = bundle, t.now()
	return nil
}

// Anchors returns the current trust anchors in PEM form, for programs that are not ours and read
// them from a file, e.g. a database.
func (t *Trust) Anchors() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	var text []byte
	for _, anchor := range t.bundle.Anchors {
		text = append(text, pem.EncodeToMemory(&pem.Block{Type: certificateBlock, Bytes: anchor.Raw})...)
	}
	return text
}

// Check verifies the chain a peer presented for one use (client or server) and that its certificate
// is not revoked, and returns its name.
func (t *Trust) Check(presented []*x509.Certificate, usage x509.ExtKeyUsage) (Name, error) {
	name, err := t.identify(presented, usage)
	if err != nil {
		return Name{}, err
	}
	return name, t.checkRevocation(presented[0])
}

// identify verifies chain, usage and name, but not revocation.
func (t *Trust) identify(presented []*x509.Certificate, usage x509.ExtKeyUsage) (Name, error) {
	if len(presented) == 0 {
		return Name{}, fmt.Errorf("no certificate: %w", ErrUntrusted)
	}
	leaf := presented[0]
	if err := t.checkChain(leaf, presented[1:], usage); err != nil {
		return Name{}, err
	}
	name, err := NameOf(leaf)
	if err != nil {
		return Name{}, fmt.Errorf("%w: %w", ErrUntrusted, err)
	}
	if name.Installation != t.installation {
		return Name{}, fmt.Errorf("component of installation %q: %w", name.Installation, ErrUntrusted)
	}
	return name, nil
}

// checkChain verifies signatures, validity, usage and algorithms up to an anchor of the bundle.
func (t *Trust) checkChain(leaf *x509.Certificate, others []*x509.Certificate, usage x509.ExtKeyUsage) error {
	t.mu.Lock()
	bundle := t.bundle
	t.mu.Unlock()
	roots, intermediates := x509.NewCertPool(), x509.NewCertPool()
	for _, anchor := range bundle.Anchors {
		roots.AddCert(anchor)
	}
	for _, intermediate := range append(append([]*x509.Certificate{}, bundle.Intermediates...), others...) {
		intermediates.AddCert(intermediate)
	}
	chains, err := leaf.Verify(x509.VerifyOptions{
		Roots:         roots,
		Intermediates: intermediates,
		CurrentTime:   t.now(),
		KeyUsages:     []x509.ExtKeyUsage{usage},
	})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUntrusted, err)
	}
	for _, chain := range chains {
		for _, certificate := range chain {
			if certificate.SignatureAlgorithm != x509.MLDSA65 || certificate.PublicKeyAlgorithm != x509.MLDSA {
				return fmt.Errorf("certificate signed with %s: %w", certificate.SignatureAlgorithm, ErrUntrusted)
			}
			if bundle.isWithdrawn(certificate) {
				return fmt.Errorf("chain with a withdrawn certificate: %w", ErrRevoked)
			}
		}
	}
	return nil
}

// Degraded returns why trust material is out of date, or nil. The component keeps working within the
// limits of K22 LLD 5 and reports the state.
func (t *Trust) Degraded() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.now().Sub(t.loaded) > 2*bundleRefresh {
		return fmt.Errorf("trust bundle was last loaded at %s", t.loaded.UTC().Format(time.RFC3339))
	}
	for key, current := range t.lists {
		if t.now().Sub(current.loaded) > 2*listRefresh {
			return fmt.Errorf("revocation list %s/%d was last loaded at %s",
				key.authority, key.partition, current.loaded.UTC().Format(time.RFC3339))
		}
	}
	return nil
}
