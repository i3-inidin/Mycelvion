// Tests of a chain that has lost entries (K13 LLD 6.1).

package provenance

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
)

// After a loss only what is left in the chain counts, whatever an instance has seen before. So it finds the same as
// one that starts.
func TestAfterALossOnlyWhatIsLeftCounts(t *testing.T) {
	world := newWorld(t)
	first, second := world.approved("sales", "sales", 1), world.approved("sales", "sales", 2)
	world.enforce(first, lifecycle.ToActivate)
	world.agrees("after the first switch")
	world.lose(0)
	world.noKeys = errSilent
	world.agrees("nothing about it is lost, and K18 is silent")
	world.noKeys = nil

	world.enforce(second, lifecycle.ToActivate)
	world.agrees("after the second switch")
	world.lose(1)
	before := len(world.chain)
	world.agrees("only the end of the second switch is lost")
	if said := world.last(); len(world.chain) != before+1 || said.Change != InForce || said.Version != 2 {
		t.Errorf("nobody has said again how it has ended: %+v", said)
	}
	world.lose(2)
	if why := world.disputes()["sales"]; !errors.Is(why, lifecycle.ErrUnproven) ||
		!strings.Contains(why.Error(), "version 1 of sales is in force, not version 2") {
		t.Errorf("the second switch is lost: %v", why)
	}
	world.enforce(second, lifecycle.ToActivate)
	world.agrees("after the second switch once more")
}

// told checks what was said about versions from before a loss.
func (w *world) told(when string, expected ...string) {
	w.t.Helper()
	if !slices.Equal(w.heard, expected) {
		w.t.Errorf("%s: told %q instead of %q", when, w.heard, expected)
	}
}

// Store and chain come back from the same backup, so nothing contradicts anything: the version before counts, and
// people are told to look.
func TestWhatStoreAndChainHaveLostIsNotSeenButSaid(t *testing.T) {
	world := newWorld(t)
	first, second := world.approved("sales", "sales", 1), world.approved("sales", "sales", 2)
	world.enforce(first, lifecycle.ToActivate)
	world.agrees("after the first switch")
	world.enforce(second, lifecycle.ToActivate)
	world.agrees("after the second switch")
	world.told("without a loss")

	world.lose(2)
	world.put(first)
	world.restart()
	for range 2 {
		world.agrees("both are from before the second switch")
		world.told("once per instance", "sales 1 since epoch 1")
	}
	world.enforce(second, lifecycle.ToActivate)
	world.agrees("people have decided in the new epoch")
	world.restart()
	world.agrees("on another instance")
	world.told("about a version of this epoch")
}

func TestALostRejectionDoesNotCount(t *testing.T) {
	world := newWorld(t)
	version := world.approved("sales", "sales", 1)
	world.step(gina, version, lifecycle.ToReject)
	if err := world.history.Approved(t.Context(), version); !errors.Is(err, lifecycle.ErrUnproven) {
		t.Errorf("a version that was rejected: %v", err)
	}
	world.lose(1)
	if err := world.history.Approved(t.Context(), version); err != nil {
		t.Errorf("nobody can know that it was rejected: %v", err)
	}
}

// The cut is between a switch and its end. Both versions can be the right one until a comparison says which one
// the store has.
func TestAfterACutTheStoreSaysHowTheSwitchHasEnded(t *testing.T) {
	world := newWorld(t)
	first, second := world.approved("sales", "sales", 1), world.approved("sales", "sales", 2)
	world.enforce(first, lifecycle.ToActivate)
	world.agrees("after the first switch")
	world.enforce(second, lifecycle.ToActivate)
	world.agrees("after the second switch")
	world.lose(1)
	world.put(first)
	world.agrees("the store has the version before")
	if said := world.last(); said.Change != InForce || said.Version != 1 {
		t.Errorf("the switch has ended with %+v", said)
	}
	// Its end stands in the new epoch, but nobody has decided about the version there.
	world.told("after the cut", "sales 1 since epoch 1")
	world.put(second)
	if why := world.disputes()["sales"]; !errors.Is(why, lifecycle.ErrUnproven) {
		t.Errorf("both versions still count: %v", why)
	}
}
