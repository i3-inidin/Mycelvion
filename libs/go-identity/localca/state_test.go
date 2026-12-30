// Tests that a saved authority keeps its key and what it revoked.

package localca

import (
	"context"
	"crypto/x509"
	"testing"
)

func TestSavedAuthorityKeepsKeyAndRevocations(t *testing.T) {
	ctx := context.Background()
	first, err := New("acme", "https://k22.test")
	if err != nil {
		t.Fatal(err)
	}
	component, err := first.Identity(ctx, "k13")
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Revoke(component.Certificate().SerialNumber.Text(16)); err != nil {
		t.Fatal(err)
	}
	saved, err := first.Save()
	if err != nil {
		t.Fatal(err)
	}
	second, err := Load(saved, "https://k22.test")
	if err != nil {
		t.Fatal(err)
	}
	der, err := second.RevocationList(ctx, ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	list, err := x509.ParseRevocationList(der)
	if err != nil {
		t.Fatal(err)
	}
	if err := list.CheckSignatureFrom(first.root); err != nil {
		t.Errorf("the loaded authority has another key: %v", err)
	}
	if len(list.RevokedCertificateEntries) != 1 {
		t.Errorf("%d revoked certificates after loading, want 1", len(list.RevokedCertificateEntries))
	}
	if _, err := Load([]byte(`{"key":"x"}`), ""); err == nil {
		t.Error("an incomplete state was loaded")
	}
	if err := first.Revoke("not a serial"); err == nil {
		t.Error("a malformed serial was accepted")
	}
}
