// Tests of revocation lists that arrive in another order than they were signed in (K22 LLD 5).

package identity_test

import (
	"context"
	"crypto/x509"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-identity/localca"
)

// slowSource hands over its first list only when the test allows it.
type slowSource struct {
	*localca.Authority
	used         atomic.Bool
	signed, goOn chan struct{}
}

func (s *slowSource) RevocationList(ctx context.Context, authority string, partition int) ([]byte, error) {
	der, err := s.Authority.RevocationList(ctx, authority, partition)
	if s.used.CompareAndSwap(false, true) {
		close(s.signed)
		<-s.goOn
	}
	return der, err
}

// oldSource hands over the same list again and again.
type oldSource struct {
	*localca.Authority
	der []byte
}

func (s oldSource) RevocationList(context.Context, string, int) ([]byte, error) {
	return s.der, nil
}

// trustInUse returns the trust of a component that has a list already.
func trustInUse(t *testing.T, authority *localca.Authority) *identity.Trust {
	t.Helper()
	trust := newIdentity(t, authority, "k13").Trust()
	peer := []*x509.Certificate{newIdentity(t, authority, "k09").Certificate()}
	if _, err := trust.Check(peer, x509.ExtKeyUsageClientAuth); err != nil {
		t.Fatal(err)
	}
	return trust
}

func TestAnOvertakenListIsNoError(t *testing.T) {
	ctx, authority := context.Background(), newAuthority(t, "test")
	trust := trustInUse(t, authority)
	source := &slowSource{Authority: authority, signed: make(chan struct{}), goOn: make(chan struct{})}
	trust.SetSource(source)
	slow := make(chan error, 1)
	go func() { slow <- trust.RefreshLists(ctx) }()
	<-source.signed
	if err := trust.RefreshLists(ctx); err != nil {
		t.Fatal(err)
	}
	close(source.goOn)
	if err := <-slow; err != nil {
		t.Errorf("a list that a newer one overtook gives %v", err)
	}
}

func TestAListThatGoesBackIsRefused(t *testing.T) {
	ctx, authority := context.Background(), newAuthority(t, "test")
	older, err := authority.RevocationList(ctx, localca.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	trust := trustInUse(t, authority)
	trust.SetSource(oldSource{authority, older})
	if err := trust.RefreshLists(ctx); !errors.Is(err, identity.ErrNoFreshList) {
		t.Errorf("an older list gives %v, want ErrNoFreshList", err)
	}
}
