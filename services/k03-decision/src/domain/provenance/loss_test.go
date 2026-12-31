// Tests of a chain that has lost entries (K13 LLD 6.1).

package provenance

import (
	"errors"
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
