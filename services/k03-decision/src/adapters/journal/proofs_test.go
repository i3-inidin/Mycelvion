// Tests of the steps of policy sets on their way into the evidence chain and back.

package journal

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/provenance"
)

const dora wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"

// next returns the entries that have been added.
func next(t *testing.T, proofs *Proofs) []provenance.Proof {
	t.Helper()
	var found []provenance.Proof
	err := proofs.Next(t.Context(), func(proof provenance.Proof) error {
		found = append(found, proof)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestStepsComeBackFromTheirEntries(t *testing.T) {
	kernel, call := trusttest.New(t), callctx.NewCall("operations")
	call.Token = &callctx.Token{Subject: dora, Area: "sales"}
	place, catalogue := evidence.Provider(kernel.Chain.Address), servicetest.Catalogue(t, "k03")
	own, hers := kernel.Client("k03", place, nil), kernel.Client("k03", place, kernel.Issuer.Session(*call.Token))
	written := Journal{evidence.NewWriter("k03", hers, catalogue)}
	proofs := NewProofs(evidence.NewWriter("k03", own, catalogue), evidence.NewReader(own))
	ctx, cancel := callctx.With(t.Context(), call)
	defer cancel()

	version := lifecycle.Version{
		Content: lifecycle.Content{Set: "sales", Area: "sales"}, Tier: policy.Area, Number: 3,
		Hash: wire.SHA256([]byte("rules")),
	}
	var begun provenance.Proof
	for _, change := range []lifecycle.Change{
		lifecycle.ToPropose, lifecycle.ToApprove, lifecycle.ToShadow, lifecycle.ToReject, lifecycle.ToRollBack,
		lifecycle.ToActivate,
	} {
		entry, err := written.RecordStep(ctx, lifecycle.Step{Change: change, Version: version, PolicyVersion: "6.7.0"})
		if err != nil {
			t.Fatal(err)
		}
		// What could not be taken comes again, and what was taken does not.
		failure := errors.New("not now")
		if err := proofs.Next(t.Context(), func(provenance.Proof) error { return failure }); !errors.Is(err, failure) {
			t.Errorf("%s: %v", change, err)
		}
		begun = provenance.Proof{
			Leaf: entry.Hash, Epoch: proofs.Epoch(), Run: call.Run, Area: "sales", Person: dora,
			Set: "sales", Version: 3, Change: change, Hash: version.Hash,
		}
		if found := next(t, proofs); !slices.Equal(found, []provenance.Proof{begun}) {
			t.Errorf("%s: found %+v", change, found)
		}
	}

	// Two instances say how a switch has ended.
	for range 2 {
		if err := proofs.End(t.Context(), begun, version); err != nil {
			t.Fatal(err)
		}
	}
	found := next(t, proofs)
	if len(found) != 1 {
		t.Fatalf("%d entries about the end of a switch", len(found))
	}
	expected := provenance.Proof{
		Leaf: found[0].Leaf, Epoch: 1, Run: call.Run, Set: "sales", Version: 3, Change: provenance.InForce,
		Hash: version.Hash, Switch: begun.Leaf,
	}
	entries := kernel.Chain.Entries(stepType)
	if last := entries[len(entries)-1]; found[0] != expected || last.Purpose != comparing || last.Principal != "" {
		t.Errorf("the end of a switch is %+v, written for %s", found[0], last.Purpose)
	}
	version.Number = 2
	if err := proofs.End(t.Context(), begun, version); err == nil {
		t.Error("two instances say different things about the same switch")
	}
}

// lone is a chain with one entry.
type lone evidence.Stored

func (s lone) After(
	_ context.Context, _ string, mark evidence.Mark, take func(entry evidence.Stored) error,
) (evidence.Mark, error) {
	return mark, take(evidence.Stored(s))
}

// Leaving out an entry could turn a version that nobody has approved into one in force.
func TestAnEntryWithoutItsStepIsAnError(t *testing.T) {
	hash := `"policy_hash":"` + string(wire.SHA256(nil)) + `"`
	for name, fields := range map[string]string{
		"without a set":     `{"version":1,` + hash + `}`,
		"without a version": `{"set":"sales",` + hash + `}`,
		"without its rules": `{"set":"sales","version":1}`,
		"no object":         `[]`,
	} {
		proofs := NewProofs(nil, lone{Sequence: 5, Fields: []byte(fields)})
		if err := proofs.Next(t.Context(), func(provenance.Proof) error { return nil }); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
