// Tests of a component that follows its own entries.

package evidence_test

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Whoever has read all entries once only has to ask for what follows the last one.
func TestAComponentLearnsWhatHasBeenAdded(t *testing.T) {
	kernel, call := trusttest.New(t), callctx.NewCall("system.policy-sets")
	calls := kernel.Client("k03", evidence.Provider(kernel.Chain.Address), nil)
	chain, reader := evidence.NewWriter("k03", calls, servicetest.Catalogue(t, "k03")), evidence.NewReader(calls)
	ctx, cancel := callctx.With(t.Context(), call)
	defer cancel()
	var last *evidence.Stored
	for _, added := range []int{0, 5, 0, 1} {
		var written, found []wire.EvidenceRef
		for range added {
			place, err := chain.Write(ctx, decision("", "allowed"))
			if err != nil {
				t.Fatal(err)
			}
			written = append(written, place)
		}
		err := reader.After(ctx, "f.access", last, func(entry evidence.Stored) error {
			if entry.Run != call.Run || entry.Epoch != 1 {
				t.Errorf("entry %d of run %s in epoch %d", entry.Sequence, entry.Run, entry.Epoch)
			}
			last, found = &entry, append(found, entry.Reference())
			return nil
		})
		if err != nil || !slices.Equal(found, written) {
			t.Errorf("found %v, written %v, %v", found, written, err)
		}
	}
	// Numbers begin again with an epoch, so the place says nothing about another one.
	last.Epoch++
	if err := reader.After(ctx, "f.access", last, func(evidence.Stored) error { return nil }); err == nil {
		t.Error("it goes on behind an entry of another epoch")
	}
}
