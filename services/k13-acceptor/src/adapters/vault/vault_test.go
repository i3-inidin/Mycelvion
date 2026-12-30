package vault_test

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/vault"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

// ringOf returns a ring of the same person for a retention class.
func ringOf(class string) keys.Ring {
	return keys.Ring{Purpose: "k13.person", Holder: "p-01h2xcejqtf2nbrexx3vqjhp41", Year: 2026, Retention: class}
}

// open returns the vault of K13 in a test installation.
func open(t *testing.T) (vault.Vault, *trusttest.Vault) {
	t.Helper()
	kernel := trusttest.New(t)
	calls := kernel.Client("k13", keys.Provider(kernel.Vault.Address), nil)
	return vault.New(keys.NewService(calls, servicetest.Catalogue(t, "k13"))), kernel.Vault
}

func TestARingIsCreatedWhenItIsNeeded(t *testing.T) {
	own, k18 := open(t)
	ctx := servicetest.Run(t)
	for need, test := range []struct {
		class string
		rings int
	}{{"standard", 1}, {"standard", 1}, {"long", 2}} {
		made, err := own.New(ctx, ringOf(test.class), "sales", "h.approval")
		if err != nil {
			t.Fatal(err)
		}
		if created := k18.Used("create k13.person"); created != test.rings {
			t.Errorf("need %d: %d rings", need, created)
		}
		sealed, err := made.Seal([]byte("name"), "here")
		if err != nil {
			t.Fatal(err)
		}
		part := entry.PersonalPart{Key: made.Wrapper, WrappedKey: made.Wrapped}
		opened, err := own.Open(ctx, part, "h.approval")
		if err != nil {
			t.Fatal(err)
		}
		if text, err := opened.Open(sealed, "here"); err != nil || string(text) != "name" {
			t.Errorf("opened %q, %v", text, err)
		}
		if _, err := own.Open(ctx, part, "k18.feature"); err == nil {
			t.Error("the key opens for another type")
		}
	}
}

func TestWithoutK18ThereIsNoKey(t *testing.T) {
	own, k18 := open(t)
	ctx := servicetest.Run(t)
	k18.Fail("halted.provider")
	_, errNew := own.New(ctx, ringOf("standard"), "sales", "h.approval")
	_, errOpen := own.Open(ctx, entry.PersonalPart{Key: "k13.person/x@1", WrappedKey: []byte("x")}, "h.approval")
	for _, err := range []error{errNew, errOpen} {
		if halted, isProblem := problem.As(err); !isProblem || halted.Code != "k13.halted.keys" {
			t.Errorf("error %v", err)
		}
	}
}
