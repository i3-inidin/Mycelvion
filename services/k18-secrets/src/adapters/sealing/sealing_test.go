// Tests that a value and a text can only be read where they belong.

package sealing_test

import (
	"bytes"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/adapters/sealing"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

// open returns the seals of a key service.
func open(t *testing.T) *sealing.Seals {
	t.Helper()
	kernel := trusttest.New(t)
	return sealing.New(keys.NewService(
		kernel.Client("k18-secrets", keys.Provider(kernel.Vault.Address), nil), api.Catalogue))
}

func TestAValueCanBeOpenedOnlyAsItsVersion(t *testing.T) {
	seals := open(t)
	ctx, end := callctx.With(t.Context(), callctx.NewCall("operations"))
	defer end()
	models := secrets.Secret{Owner: "k10-adapter", Name: "models"}
	const value = "a value that only its holder gets"
	sealed, err := seals.SealValue(ctx, models, 1, value)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("holder")) {
		t.Errorf("sealed as %s", sealed)
	}
	if opened, err := seals.OpenValue(ctx, models, 1, sealed); err != nil || opened != value {
		t.Errorf("opened as %q, %v", opened, err)
	}
	for _, moved := range []secrets.Secret{
		{Owner: "k10-adapter", Name: "vectors"}, {Owner: "k11-adapter-files", Name: "models"},
	} {
		if opened, err := seals.OpenValue(ctx, moved, 1, sealed); err == nil {
			t.Errorf("opened as the value of %s: %q", moved.ID(), opened)
		}
	}
	if opened, err := seals.OpenValue(ctx, models, 2, sealed); err == nil {
		t.Errorf("opened as the next version: %q", opened)
	}
}

func TestATextCanBeOpenedOnlyWithItsHash(t *testing.T) {
	seals := open(t)
	ctx, end := callctx.With(t.Context(), callctx.NewCall("operations"))
	defer end()
	const written = "the provider has asked for it"
	kept, err := seals.SealText(ctx, written)
	if err != nil {
		t.Fatal(err)
	}
	if kept.Hash != wire.SHA256([]byte(written)) || bytes.Contains(kept.Sealed, []byte("provider")) {
		t.Errorf("kept as %s", kept.Sealed)
	}
	if text, err := seals.OpenText(ctx, kept); err != nil || text != written {
		t.Errorf("opened as %q, %v", text, err)
	}
	moved := secrets.Text{Hash: wire.SHA256([]byte("another text")), Sealed: kept.Sealed}
	if text, err := seals.OpenText(ctx, moved); err == nil {
		t.Errorf("opened as the text of another version: %q", text)
	}
	if text, err := seals.OpenText(ctx, secrets.Text{Hash: kept.Hash}); err != nil || text != "" {
		t.Errorf("a text K18 has never had: %q, %v", text, err)
	}
}
