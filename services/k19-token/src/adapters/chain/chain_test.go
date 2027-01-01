package chain_test

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/chain"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/epochs"
)

// same reports whether two tokens are the same.
func same(one, other epochs.Issued) bool {
	return one.Expires.Equal(other.Expires.Time) && one.ID == other.ID && one.Plan == other.Plan &&
		one.Step == other.Step && one.Attempt == other.Attempt && one.Epoch == other.Epoch
}

func TestWhatIsProvenComesBack(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	calls := kernel.Client("k19", evidence.Provider(kernel.Chain.Address), nil)
	writer := evidence.NewWriter("k19", calls, servicetest.Catalogue(t, "k19"))
	write := func(kind string, fields map[string]any) {
		t.Helper()
		if _, err := writer.Write(ctx, evidence.Entry{Type: "h.token." + kind, Fields: fields}); err != nil {
			t.Fatal(err)
		}
	}
	var issued []epochs.Issued
	for number := range 5 {
		each := epochs.Issued{
			ID: wire.NewID(), Plan: wire.NewID(), Step: number + 1, Attempt: 1, Epoch: 7, Expires: wire.Now(),
		}
		issued = append(issued, each)
		write("issued", map[string]any{
			"jti": each.ID, "plan": each.Plan, "step": each.Step, "attempt": 1, "epoch": 7, "expires": each.Expires,
			"declaration": wire.NewID(), "action": "payment.create", "params_hash": wire.SHA256(nil),
			"decisions": []wire.ID{wire.NewID()},
		})
	}
	write("consumed", map[string]any{"jti": issued[1].ID, "result": "mismatch"})
	write("consumed", map[string]any{"jti": issued[2].ID, "result": "consumed"})
	// The chain goes on in a new epoch, and what is left of the one before still counts.
	kernel.Chain.Lose(len(kernel.Chain.Entries("")))
	write("revoked", map[string]any{"jti": issued[0].ID, "scope": "token", "reason": "replaced", "count": 1})
	write("revoked", map[string]any{
		"scope": "installation", "reason": "restore", "count": 0, "revision": 12, "epoch": 9,
	})
	write("revoked", map[string]any{"scope": "area", "target": "finance", "reason": "halt", "count": 1, "revision": 13})

	made := chain.New(evidence.NewReader(calls))
	found, err := made.Proven(ctx, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.EqualFunc(found.Issued, issued, same) {
		t.Errorf("issued %+v instead of %+v", found.Issued, issued)
	}
	if !slices.Equal(found.Consumed, []wire.ID{issued[2].ID}) || found.Epoch != 9 || found.Revision != 13 {
		t.Errorf("used %v, epoch %d, revision %d", found.Consumed, found.Epoch, found.Revision)
	}
	if found.Chain != 2 {
		t.Errorf("the chain is in epoch %d", found.Chain)
	}
	if found, err = made.Proven(ctx, time.Now().Add(time.Hour)); err != nil || len(found.Issued) > 0 {
		t.Errorf("later: %+v, %v", found, err)
	}
	kernel.Chain.Fail("halted.provider")
	if found, err = made.Proven(ctx, time.Now().Add(-time.Hour)); err == nil || len(found.Issued) > 0 {
		t.Errorf("without an answer: %+v, %v", found, err)
	}
}
