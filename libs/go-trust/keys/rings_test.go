// Tests of rings that belong to one person.

package keys_test

import (
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// personal returns the key service of K12 for calls behind which somebody stands.
func personal(t *testing.T, kernel *trusttest.Kernel, somebody callctx.Token) *keys.Service {
	t.Helper()
	calls := kernel.Client("k12", keys.Provider(kernel.Vault.Address), kernel.Issuer.Session(somebody))
	return keys.NewService(calls, servicetest.Catalogue(t, "k12"))
}

func TestOnlyThePersonOpensTheirRing(t *testing.T) {
	kernel := trusttest.New(t)
	call := callctx.NewCall("personal-memory")
	call.Token = &callctx.Token{Subject: holder}
	ctx, cancel := callctx.With(t.Context(), call)
	defer cancel()
	own, ring := personal(t, kernel, callctx.Token{Subject: holder}), keys.Ring{Purpose: "k12.user", Holder: holder}
	if err := own.CreateRing(ctx, ring); err != nil {
		t.Fatal(err)
	}
	key, err := own.NewDataKey(ctx, ring.Purpose, ring.ID(), "store")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := own.OpenDataKey(ctx, key.Key, key.Wrapped, "store"); err != nil {
		t.Errorf("the person cannot open their ring: %v", err)
	}
	other := personal(t, kernel, callctx.Token{Subject: "p-01h2xcejqtf2nbrexx3vqjhp42"})
	if _, err := other.OpenDataKey(ctx, key.Key, key.Wrapped, "store"); err == nil {
		t.Error("somebody else opens the ring")
	}
	if err := other.CreateRing(ctx, ring); err == nil {
		t.Error("somebody else creates the ring")
	}
}

func TestADestroyedRingOpensNothing(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	own := service(t, kernel, "k13", kernel.Vault.Address)
	ring := keys.Ring{Purpose: "k13.person", Holder: holder, Year: 2026, Retention: "standard"}
	if err := own.CreateRing(ctx, ring); err != nil {
		t.Fatal(err)
	}
	key, err := own.NewDataKey(ctx, ring.Purpose, ring.ID(), "1")
	if err != nil {
		t.Fatal(err)
	}
	order := keys.Destruction{Reason: "data_subject_erasure", Request: wire.NewID()}
	if _, err := own.DestroyRing(ctx, ring, order); err == nil {
		t.Error("a ring is destroyed although nobody has asked for legal holds")
	}
	order.Checked = time.Now()
	first, err := own.DestroyRing(ctx, ring, order)
	if err != nil {
		t.Fatal(err)
	}
	_, err = own.OpenDataKey(ctx, key.Key, key.Wrapped, "1")
	if received, answered := client.Received(err); !answered || !received.HasReason("forbidden.destroyed") {
		t.Errorf("the data key gives %v", err)
	}
	if first.State != keys.Executed || !strings.Contains(first.Text, string(first.ID)) {
		t.Errorf("certificate %+v", first)
	}
	if again, err := own.DestroyRing(ctx, ring, order); err != nil || again != first {
		t.Errorf("a repeat gives certificate %v instead of %v, %v", again, first, err)
	}
	order.Request = wire.NewID()
	_, err = own.DestroyRing(ctx, ring, order)
	if received, answered := client.Received(err); !answered || !received.HasReason("invalid.not_found") {
		t.Errorf("a ring that is gone gives %v", err)
	}
	if err := own.CreateRing(ctx, ring); err != nil {
		t.Fatal(err)
	}
	if next, err := own.NewDataKey(ctx, ring.Purpose, ring.ID(), "1"); err != nil || next.Key == key.Key {
		t.Errorf("a ring that is created again has %+v, %v", next, err)
	}
}

// A legal hold that K18 knows of keeps a ring. Without one the certificate says how far the destruction is.
func TestADestructionIsRefusedOrTakesItsTime(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	own := service(t, kernel, "k13", kernel.Vault.Address)
	ring := keys.Ring{Purpose: "k13.person", Holder: holder, Year: 2026, Retention: "short"}
	if err := own.CreateRing(ctx, ring); err != nil {
		t.Fatal(err)
	}
	key, err := own.NewDataKey(ctx, ring.Purpose, ring.ID(), "1")
	if err != nil {
		t.Fatal(err)
	}
	order := keys.Destruction{Reason: "retention_end", Request: wire.NewID(), Checked: time.Now()}
	kernel.Vault.Hold(ring, true)
	_, err = own.DestroyRing(ctx, ring, order)
	if received, answered := client.Received(err); !answered || !received.HasReason("conflict.legal_hold") {
		t.Errorf("a ring that a legal hold keeps gives %v", err)
	}
	kernel.Vault.Hold(ring, false)
	kernel.Vault.Delay(true)
	made, err := own.DestroyRing(ctx, ring, order)
	if err != nil || made.State != keys.Requested || !made.Executed.IsZero() {
		t.Errorf("before the key store has answered: %+v, %v", made, err)
	}
	_, err = own.OpenDataKey(ctx, key.Key, key.Wrapped, "1")
	if received, answered := client.Received(err); !answered || !received.HasReason("forbidden.state") {
		t.Errorf("a key that is only locked gives %v", err)
	}
	kernel.Vault.Delay(false)
	done, err := own.DestroyRing(ctx, ring, order)
	if err != nil || done.ID != made.ID || done.State != keys.Executed ||
		!done.BackupFreeFrom.After(done.Executed.Time) {
		t.Errorf("afterwards: %+v, %v", done, err)
	}
}
