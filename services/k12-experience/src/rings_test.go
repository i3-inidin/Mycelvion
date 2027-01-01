// Tests of what K18 says when the personal store of somebody who has left ends (K12 LLD 3.6).

package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/api"
)

// K18 can have accepted the end of a ring long before the evidence chain has it. If K18 is put back to a backup
// then, only K12 can ask again, so the stores stay until it is proven.
func TestAStoreWaitsForTheProofOfK18(t *testing.T) {
	o := opens(t)
	o.give(t, anna)
	o.give(t, ben)
	o.leaves(t, anna)
	o.leaves(t, ben)
	o.noted("2")
	stays := func(why string) {
		t.Helper()
		// Each attempt asks for both, so after six questions a whole one has begun and ended.
		before := o.Vault.Used("destroy k12.user")
		o.wait(why+": K18 is not asked again", func() bool { return o.Vault.Used("destroy k12.user") >= before+6 })
		if stores, notes := o.count("personal.store"), o.count("personal.leaver"); stores != "2" || notes != "2" {
			t.Errorf("%s: %s stores and %s notes are left", why, stores, notes)
		}
		// Anna does not hold up Ben, and however often K12 asks, it is the same step for each of them.
		if proofs := o.Chain.Entries("l.deletion"); len(proofs) != 2 {
			t.Errorf("%s: proven: %v", why, proofs)
		}
	}
	o.Vault.Delay(true)
	o.passes(0, 31)
	stays("the rings are only locked")
	o.Vault.Unrecord(true)
	o.Vault.Delay(false)
	stays("the chain does not have it")
	o.wait("nobody hears that the stores stay", func() bool { return o.noticed("retention") })
	o.Vault.Unrecord(false)
	o.wait("the stores stay", func() bool { return o.count("personal.store") == "0" })
	o.wait("the notice stays", func() bool { return !o.noticed("retention") })
}

// A restore has put K18 back to a time before Anna had a ring. A later backup can bring it back, and then only K12
// knows that it has to go.
func TestAStoreStaysWhenK18HasLostItsRing(t *testing.T) {
	o := opens(t)
	o.give(t, anna)
	o.give(t, ben)
	o.leaves(t, anna)
	o.leaves(t, ben)
	o.noted("2")
	ring := keys.Ring{Purpose: "k12.user", Holder: anna}
	o.Vault.Forget(ring)
	o.passes(0, 31)
	o.wait("nobody hears of the lost ring", func() bool { return o.noticed("lost rings") })
	// It does not look like a night that fails.
	o.wait("the night is not finished", func() bool { return !o.noticed("retention") })
	if stays := o.text("SELECT string_agg(person, ' ') FROM personal.leaver"); stays != string(anna) {
		t.Errorf("the stores of %s are left", stays)
	}

	claims, call := session(anna), callctx.NewCall("personal-memory")
	call.Token = &claims
	ctx, cancel := callctx.With(t.Context(), call)
	defer cancel()
	provider := o.Client("k12", keys.Provider(o.Vault.Address), o.Issuer.Session(claims))
	if err := keys.NewService(provider, api.Catalogue).CreateRing(ctx, ring); err != nil {
		t.Fatal(err)
	}
	o.passes(0, 1)
	o.wait("the store stays although its ring is back", func() bool { return o.count("personal.store") == "0" })
	o.wait("the notice stays", func() bool { return !o.noticed("lost rings") })
}
