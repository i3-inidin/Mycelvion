// Tests that a text can only be read where it belongs.

package sealing_test

import (
	"bytes"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/adapters/sealing"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

func TestATextCanBeOpenedOnlyWithItsHash(t *testing.T) {
	kernel := trusttest.New(t)
	calls := kernel.Client("k18-features", keys.Provider(kernel.Vault.Address), nil)
	texts := sealing.New(keys.NewService(calls, api.Catalogue))
	ctx, end := callctx.With(t.Context(), callctx.NewCall("operations"))
	defer end()

	const written = "the works council has asked for it"
	kept, err := texts.Seal(ctx, written)
	if err != nil {
		t.Fatal(err)
	}
	if kept.Hash != wire.SHA256([]byte(written)) || bytes.Contains(kept.Sealed, []byte("council")) {
		t.Errorf("kept as %s", kept.Sealed)
	}
	if text, err := texts.Open(ctx, kept); err != nil || text != written {
		t.Errorf("opened as %q, %v", text, err)
	}
	moved := switches.Text{Hash: wire.SHA256([]byte("another text")), Sealed: kept.Sealed}
	if text, err := texts.Open(ctx, moved); err == nil {
		t.Errorf("opened as the text of another change: %q", text)
	}
	if text, err := texts.Open(ctx, switches.Text{Hash: kept.Hash}); err != nil || text != "" {
		t.Errorf("a text K18 has never had: %q, %v", text, err)
	}
}
