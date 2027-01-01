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

// isRefused checks that K18 has refused something for a reason.
func isRefused(t *testing.T, what string, err error, reason string) {
	t.Helper()
	if received, answered := client.Received(err); !answered || !received.HasReason(reason) {
		t.Errorf("%s gives %v instead of %s", what, err, reason)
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
	isRefused(t, "the data key", err, "forbidden.destroyed")
	if first.State != keys.Executed || !strings.Contains(first.Text, string(first.ID)) || !first.Names(key.Key) {
		t.Errorf("certificate %+v", first)
	}
	if again, err := own.DestroyRing(ctx, ring, order); err != nil || again.Text != first.Text {
		t.Errorf("a repeat gives certificate %v instead of %v, %v", again, first, err)
	}
	order.Request = wire.NewID()
	if again, err := own.DestroyRing(ctx, ring, order); err != nil || again.Text != first.Text {
		t.Errorf("another process gets certificate %v instead of %v, %v", again, first, err)
	}
	never := keys.Ring{Purpose: "k13.person", Holder: holder, Year: 2027, Retention: "standard"}
	_, err = own.DestroyRing(ctx, never, order)
	isRefused(t, "a ring that never was", err, "invalid.not_found")
	if err := own.CreateRing(ctx, ring); err != nil {
		t.Fatal(err)
	}
	if next, err := own.NewDataKey(ctx, ring.Purpose, ring.ID(), "1"); err != nil || first.Names(next.Key) {
		t.Errorf("a ring that is created again has %+v, %v", next, err)
	}
}

// A ring whose keys were destroyed one by one has no certificate of its own until somebody asks for it.
func TestARingWhoseKeysWentOneByOneIsProven(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	own := service(t, kernel, "k13", kernel.Vault.Address)
	ring := keys.Ring{Purpose: "k13.person", Holder: holder, Year: 2026, Retention: "long"}
	if kernel.Vault.Compromise(ring) {
		t.Error("a ring that never was has a key")
	}
	for range 2 {
		if err := own.CreateRing(ctx, ring); err != nil {
			t.Fatal(err)
		}
		if !kernel.Vault.Compromise(ring) {
			t.Fatal("the ring has no key")
		}
	}
	order := keys.Destruction{Reason: "data_subject_erasure", Request: wire.NewID(), Checked: time.Now()}
	kernel.Vault.Hold(ring, true)
	_, err := own.DestroyRing(ctx, ring, order)
	isRefused(t, "a ring that a legal hold keeps", err, "conflict.legal_hold")
	kernel.Vault.Hold(ring, false)
	// The key store has nothing left to do, so it does not matter that it is slow.
	kernel.Vault.Delay(true)
	made, err := own.DestroyRing(ctx, ring, order)
	if err != nil || made.State != keys.Executed || !strings.Contains(made.Text, `"versions":[1,2]`) {
		t.Errorf("certificate %+v, %v", made, err)
	}
	order.Request = wire.NewID()
	if again, err := own.DestroyRing(ctx, ring, order); err != nil || again.Text != made.Text {
		t.Errorf("another process gets certificate %v instead of %v, %v", again, made, err)
	}
}

// The certificate of a ring that others may know does not say that its data ends.
func TestTheEndOfARingThatOthersMayKnowProvesNoErasure(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	own := service(t, kernel, "k13", kernel.Vault.Address)
	ring := keys.Ring{Purpose: "k13.person", Holder: holder, Year: 2026, Retention: "long"}
	if err := own.CreateRing(ctx, ring); err != nil {
		t.Fatal(err)
	}
	known, err := own.DestroyRing(ctx, ring, keys.Destruction{Reason: "compromise", Request: wire.NewID()})
	if err != nil {
		t.Fatal(err)
	}
	order := keys.Destruction{Reason: "data_subject_erasure", Request: wire.NewID(), Checked: time.Now()}
	if erased, err := own.DestroyRing(ctx, ring, order); err != nil || erased.ID == known.ID {
		t.Errorf("an erasure gets certificate %v, %v", erased, err)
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
	isRefused(t, "a ring that a legal hold keeps", err, "conflict.legal_hold")
	kernel.Vault.Hold(ring, false)
	kernel.Vault.Delay(true)
	made, err := own.DestroyRing(ctx, ring, order)
	if err != nil || made.State != keys.Requested || !made.Executed.IsZero() {
		t.Errorf("before the key store has answered: %+v, %v", made, err)
	}
	_, err = own.OpenDataKey(ctx, key.Key, key.Wrapped, "1")
	isRefused(t, "a key that is only locked", err, "forbidden.state")
	kernel.Vault.Delay(false)
	done, err := own.DestroyRing(ctx, ring, order)
	if err != nil || done.ID != made.ID || done.State != keys.Executed ||
		!done.BackupFreeFrom.After(done.Executed.Time) {
		t.Errorf("afterwards: %+v, %v", done, err)
	}
}

// The evidence chain can have a destruction later than the key store. The same certificate says so then.
func TestACertificateSaysWhenTheEvidenceChainHasIt(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	own := service(t, kernel, "k13", kernel.Vault.Address)
	ring := keys.Ring{Purpose: "k13.person", Holder: holder, Year: 2026, Retention: "short"}
	if err := own.CreateRing(ctx, ring); err != nil {
		t.Fatal(err)
	}
	kernel.Vault.Unrecord(true)
	order := keys.Destruction{Reason: "retention_end", Request: wire.NewID(), Checked: time.Now()}
	made, err := own.DestroyRing(ctx, ring, order)
	if err != nil || made.State != keys.Executed || made.Evidence != (wire.EvidenceRef{}) {
		t.Errorf("without K13: %+v, %v", made, err)
	}
	kernel.Vault.Unrecord(false)
	proven, err := own.DestroyRing(ctx, ring, order)
	if err != nil || proven.ID != made.ID || proven.Evidence.Hash == "" {
		t.Errorf("with K13: %+v, %v", proven, err)
	}
}

// The end of data holds for all versions up to a number, also for those that K18 has lost.
func TestACertificateNamesWhatItHoldsFor(t *testing.T) {
	ended := keys.Certificate{Versions: []int64{10}, Until: 98}
	lost := keys.Certificate{Until: 98}
	compromised := keys.Certificate{Versions: []int64{10}}
	for _, test := range []struct {
		certificate keys.Certificate
		version     string
		named       bool
	}{
		{ended, "10", true}, {ended, "98", true}, {ended, "99", false},
		{lost, "98", true}, {lost, "99", false}, {lost, "x", false},
		{compromised, "10", true}, {compromised, "9", false},
	} {
		key := wire.KeyRef("k12.user/" + string(holder) + "@" + test.version)
		if named := test.certificate.Names(key); named != test.named {
			t.Errorf("%+v names version %s: %t", test.certificate, test.version, named)
		}
	}
}
