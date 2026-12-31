// Tests of the trust bundle: only the exact, newest bundle signed with the installed key is used.

package identity_test

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
)

func TestBundleWithTheInstalledKeyIsAccepted(t *testing.T) {
	authority := newAuthority(t, "acme")
	signed, err := authority.Bundle(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := signed.Verify("acme", authority.BundleKey())
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Anchors) != 1 || bundle.Version != 1 {
		t.Errorf("bundle with %d anchors, version %d", len(bundle.Anchors), bundle.Version)
	}
}

func TestAnchorsCanBeGivenToOtherPrograms(t *testing.T) {
	component := newIdentity(t, newAuthority(t, "acme"), "k13")
	if !x509.NewCertPool().AppendCertsFromPEM(component.Trust().Anchors()) {
		t.Errorf("no certificate in %q", component.Trust().Anchors())
	}
}

func TestChangedBundlesAreRefused(t *testing.T) {
	authority, other := newAuthority(t, "acme"), newAuthority(t, "acme")
	signed, err := authority.Bundle(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := other.Bundle(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := base64.StdEncoding.DecodeString(signed.Signature)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*identity.SignedBundle){
		"certificates of another authority": func(b *identity.SignedBundle) { b.Bundle = foreign.Bundle },
		"manifest of another authority":     func(b *identity.SignedBundle) { b.Manifest = foreign.Manifest },
		"signature of another authority":    func(b *identity.SignedBundle) { b.Signature = foreign.Signature },
		"changed manifest": func(b *identity.SignedBundle) {
			b.Manifest = strings.Replace(b.Manifest, `"version":1`, `"version":9`, 1)
		},
		"additional certificate": func(b *identity.SignedBundle) { b.Bundle += foreign.Bundle },
		"bytes after the envelope": func(b *identity.SignedBundle) {
			b.Signature = base64.StdEncoding.EncodeToString(append(envelope, 0))
		},
		"no signature": func(b *identity.SignedBundle) { b.Signature = "" },
	} {
		changed := signed
		change(&changed)
		if _, err := changed.Verify("acme", authority.BundleKey()); !errors.Is(err, identity.ErrBundle) {
			t.Errorf("%s: got %v, want ErrBundle", name, err)
		}
	}
	if _, err := foreign.Verify("acme", authority.BundleKey()); !errors.Is(err, identity.ErrBundle) {
		t.Error("a bundle with its own key inside is accepted")
	}
	if _, err := signed.Verify("other", authority.BundleKey()); !errors.Is(err, identity.ErrBundle) {
		t.Error("a bundle of another installation is accepted")
	}
}

func TestWithdrawnAuthorityEndsAllTrust(t *testing.T) {
	ctx := context.Background()
	authority := newAuthority(t, "acme")
	component := newIdentity(t, authority, "k13")
	signed, err := authority.Bundle(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := signed.Verify("acme", authority.BundleKey())
	if err != nil {
		t.Fatal(err)
	}
	authority.Withdraw(bundle.Anchors[0])
	if err := component.Trust().RefreshBundle(ctx); err != nil {
		t.Fatal(err)
	}
	chain := []*x509.Certificate{component.Certificate()}
	if _, err := component.Trust().Check(chain, x509.ExtKeyUsageServerAuth); !errors.Is(err, identity.ErrRevoked) {
		t.Errorf("got %v, want ErrRevoked", err)
	}
	var manifest identity.Manifest
	if err := json.Unmarshal([]byte(signed.Manifest), &manifest); err != nil {
		t.Fatal(err)
	}
	component.Trust().SetSource(fixedSource{signed})
	if err := component.Trust().RefreshBundle(ctx); !errors.Is(err, identity.ErrBundle) {
		t.Errorf("version %d replaced a newer one: %v", manifest.Version, err)
	}
}

// fixedSource always returns the same bundle, as an attacker who replays an old one would.
type fixedSource struct {
	signed identity.SignedBundle
}

func (f fixedSource) Bundle(context.Context) (identity.SignedBundle, error) { return f.signed, nil }

func (fixedSource) RevocationList(context.Context, string, int) ([]byte, error) {
	return nil, errUnreachable
}
