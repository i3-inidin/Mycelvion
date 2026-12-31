// What a loss in the evidence chain means for the versions in force (K03 LLD 5.4, K13 LLD 6.1).

package provenance

import (
	"errors"

	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
)

// ErrLost means that the evidence chain has lost entries, so nobody knows whether it still has those that were
// taken before.
var ErrLost = errors.New("the evidence chain has lost entries and begun a new epoch")

// Tell hears of a version in force that people have put there before the chain has lost entries, in the epoch
// since. If the store comes from the same time as the chain, a version after it can be lost in both, and so can
// its rejection. Nothing here shows that, so people have to look.
type Tell func(version lifecycle.Version, since uint64)

// older is a version in force that people have put there in an epoch before the one of now.
type older struct {
	version    lifecycle.Version
	since, now uint64
}

// told is a version in an epoch.
type told struct {
	version int
	epoch   uint64
}

// report tells once about each version from before a loss.
func (h *History) report(versions []older) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, each := range versions {
		said := told{each.version.Number, each.now}
		if h.told[each.version.Set] != said {
			h.told[each.version.Set] = said
			h.tell(each.version, each.since)
		}
	}
}
