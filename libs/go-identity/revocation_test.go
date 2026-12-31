// Tests of revocation lists that arrive in another order than they were signed in (K22 LLD 5).

package identity_test

import (
	"context"
	"crypto/x509"
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-identity/localca"
)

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
