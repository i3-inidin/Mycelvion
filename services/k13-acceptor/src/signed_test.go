// The whole unit after a start, with a stand-in for k13-checkpoint (K13 LLD 4.1 and 6.1).

package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

// attempt returns how to write a question with a key; it says "written" or the code of the refusal.
func (a *acceptor) attempt(key string) func() string {
	a.t.Helper()
	writer, ctx := a.writer("k05", nil), servicetest.Run(a.t)
	return func() string {
		if _, err := writer.Write(ctx, question(key, "web")); err != nil {
			return codeOf(err)
		}
		return "written"
	}
}

// sign signs the tree of now, as k13-checkpoint does, and returns it.
func (a *acceptor) sign() chain.Signed {
	a.t.Helper()
	var head struct {
		Epoch uint64    `json:"epoch"`
		Size  uint64    `json:"size"`
		Root  wire.Hash `json:"root"`
	}
	ctx := servicetest.Run(a.t)
	if _, err := a.client("k13-checkpoint", nil).Call(ctx, "treeHead", client.Input{}, &head); err != nil {
		a.t.Fatal(err)
	}
	a.signed.Sign(chain.Signed(head))
	return chain.Signed(head)
}

func TestTheUnitGoesOnFromTheLastCheckpoint(t *testing.T) {
	unit := start(t)
	unit.three(servicetest.Run(t), "first")
	unit.sign()
	unit.end()
	unit.run()
	unit.Address()
	if said := unit.attempt("next")(); said != "written" {
		t.Error(said)
	}
	unit.end()
	chained(t, unit.entries(), 4)
}

// After a halt of its key the last checkpoint counts as long as K18 has a record of it.
func TestTheUnitGoesOnFromACheckpointByALockedKey(t *testing.T) {
	unit := start(t)
	unit.three(servicetest.Run(t), "first")
	unit.sign()
	unit.end()
	unit.kernel.Vault.Lock("k13.checkpoint", "forbidden.state")
	unit.kernel.Vault.Renew("k13.checkpoint")
	unit.run()
	unit.Address()
	if said := unit.attempt("next")(); said != "written" {
		t.Error(said)
	}
	unit.end()
	unit.kernel.Vault.ForgetSignatures()
	unit.run()
	until(t, "k13.halted.checkpoint_key", unit.attempt("late"))
	unit.healthIs(state{Acceptor: "halted", Log: "degraded"})
}

// Volume and database are empty, as after a restore that brought back neither. Only the checkpoint says
// that there were entries.
func TestALogWithoutTheEntriesThatWereSignedTakesNothing(t *testing.T) {
	unit := prepare(t)
	unit.signed.Sign(chain.Signed{Epoch: 1, Size: 3, Root: wire.SHA256([]byte("the tree before the restore"))})
	unit.run()
	until(t, "k13.halted.consistency", unit.attempt("a"))
	unit.healthIs(state{Acceptor: "halted", Log: "degraded"})
	unit.end()
	if stored := unit.entries(); len(stored) != 0 {
		t.Errorf("%d entries in the place of those that were lost", len(stored))
	}
}

func TestTheUnitWaitsForAnAnswerAboutTheLastCheckpoint(t *testing.T) {
	unit := prepare(t)
	unit.signed.Fail("unavailable.provider")
	unit.run()
	write := unit.attempt("a")
	until(t, "k13.halted.log", write)
	if unit.Report().Ready {
		t.Error("the unit looks ready although nobody knows whether its log is the right one")
	}
	unit.signed.Fail("")
	until(t, "written", write)
	unit.signed.Fail("unavailable.provider")
	if said := unit.attempt("b")(); said != "written" {
		t.Errorf("%s although the log is known", said)
	}
}
