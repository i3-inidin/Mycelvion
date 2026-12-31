// Revocation lists: loading, freshness, and what happens without a fresh list (K22 LLD 5).

package identity

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"time"
)

// listAddress is the end of the address K22 puts into certificates for their revocation list.
var listAddress = regexp.MustCompile(`/authorities/([A-Za-z0-9._-]{1,128})/lists/([0-9]{1,3})$`)

// listKey names one revocation list.
type listKey struct {
	authority string
	partition int
}

// list is the newest verified revocation list of one partition.
type list struct {
	number  *big.Int
	expires time.Time
	loaded  time.Time
	revoked map[string]bool
	// seen holds the serials that were checked against a fresh list, with the end of the certificate.
	// They stay accepted while no fresh list is available, new ones do not.
	seen map[string]time.Time
}

// load is a list on its way. Everybody who needs it waits for the same one: answers to several requests
// can overtake each other, and an older list than the current one is refused.
type load struct {
	ended chan struct{}
	err   error
}

// refreshLists loads the newest version of every list in use.
func (t *Trust) refreshLists(ctx context.Context) error {
	t.mu.Lock()
	keys := make([]listKey, 0, len(t.lists))
	for key := range t.lists {
		keys = append(keys, key)
	}
	t.mu.Unlock()
	var failures []error
	for _, key := range keys {
		if err := t.loadList(ctx, key); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// loadList loads one list, or waits for the load that is under way.
func (t *Trust) loadList(ctx context.Context, key listKey) error {
	t.mu.Lock()
	current, underWay := t.loads[key]
	if !underWay {
		current = &load{ended: make(chan struct{})}
		t.loads[key] = current
	}
	t.mu.Unlock()
	if underWay {
		<-current.ended
		return current.err
	}
	defer func() {
		t.mu.Lock()
		delete(t.loads, key)
		t.mu.Unlock()
		close(current.ended)
	}()
	current.err = t.fetchList(ctx, key)
	return current.err
}

// fetchList gets one list from K22 and verifies that a trusted authority signed it.
func (t *Trust) fetchList(ctx context.Context, key listKey) error {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	asked := t.now()
	der, err := t.source.RevocationList(ctx, key.authority, key.partition)
	if err != nil {
		return fmt.Errorf("load revocation list %s/%d: %w", key.authority, key.partition, err)
	}
	parsed, err := x509.ParseRevocationList(der)
	if err != nil {
		return fmt.Errorf("read revocation list %s/%d: %w", key.authority, key.partition, err)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.signedByAuthority(parsed) || parsed.Number == nil || !parsed.NextUpdate.After(t.now()) {
		return fmt.Errorf("revocation list %s/%d is not valid: %w", key.authority, key.partition, ErrNoFreshList)
	}
	previous := t.lists[key]
	if previous != nil && parsed.Number.Cmp(previous.number) < 0 {
		// A load that was already under way when the newer list arrived was only overtaken by it.
		if asked.Before(previous.loaded) {
			return nil
		}
		return fmt.Errorf("revocation list %s/%d went back: %w", key.authority, key.partition, ErrNoFreshList)
	}
	t.lists[key] = t.follow(previous, parsed)
	return nil
}

// follow returns the list that takes the place of the previous one, if there is one. Whoever was
// checked against that one stays known.
func (t *Trust) follow(previous *list, parsed *x509.RevocationList) *list {
	fresh := &list{
		number:  parsed.Number,
		expires: parsed.NextUpdate,
		loaded:  t.now(),
		revoked: map[string]bool{},
		seen:    map[string]time.Time{},
	}
	if previous != nil {
		for serial, end := range previous.seen {
			if end.After(t.now()) {
				fresh.seen[serial] = end
			}
		}
	}
	for _, entry := range parsed.RevokedCertificateEntries {
		fresh.revoked[entry.SerialNumber.Text(16)] = true
	}
	return fresh
}

// signedByAuthority reports whether one of the authorities of the bundle signed the list.
func (t *Trust) signedByAuthority(candidate *x509.RevocationList) bool {
	for _, authorities := range [][]*x509.Certificate{t.bundle.Anchors, t.bundle.Intermediates} {
		for _, authority := range authorities {
			if !t.bundle.isWithdrawn(authority) && candidate.CheckSignatureFrom(authority) == nil {
				return true
			}
		}
	}
	return false
}

// checkRevocation looks the certificate up in the list its address names, loading it when needed.
func (t *Trust) checkRevocation(leaf *x509.Certificate) error {
	key, err := listOf(leaf)
	if err != nil {
		return err
	}
	if err := t.lookUp(key, leaf); !errors.Is(err, ErrNoFreshList) {
		return err
	}
	if err := t.loadList(context.Background(), key); err != nil {
		return fmt.Errorf("%w: %w", ErrNoFreshList, err)
	}
	return t.lookUp(key, leaf)
}

// lookUp decides from the lists in memory.
func (t *Trust) lookUp(key listKey, leaf *x509.Certificate) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	current := t.lists[key]
	if current == nil {
		return ErrNoFreshList
	}
	serial := leaf.SerialNumber.Text(16)
	if current.revoked[serial] {
		return ErrRevoked
	}
	if t.isFresh(current) {
		current.seen[serial] = leaf.NotAfter
		return nil
	}
	if _, known := current.seen[serial]; known {
		return nil
	}
	return ErrNoFreshList
}

// isFresh reports whether a list is younger than an hour and still valid.
func (t *Trust) isFresh(candidate *list) bool {
	now := t.now()
	return now.Sub(candidate.loaded) < listLimit && candidate.expires.After(now)
}

// listOf returns the revocation list a certificate belongs to.
func listOf(certificate *x509.Certificate) (listKey, error) {
	for _, address := range certificate.CRLDistributionPoints {
		if match := listAddress.FindStringSubmatch(address); match != nil {
			partition, err := strconv.Atoi(match[2])
			if err == nil {
				return listKey{authority: match[1], partition: partition}, nil
			}
		}
	}
	return listKey{}, fmt.Errorf("certificate names no revocation list: %w", ErrUntrusted)
}
