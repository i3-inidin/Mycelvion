// Package provenance compares the policy sets in the store with what the evidence chain says about them
// (K03 LLD 5.4). The chain decides which version of a set is in force. The store has the rules, but
// somebody with access to the database can change them, and after a restore they are an older copy.
package provenance

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
)

// InForce is the change in the entry that ends a switch: it says which version holds after it.
const InForce lifecycle.Change = "in_force"

// Proof is an entry about a policy set.
type Proof struct {
	// Leaf is the hash of the entry, and Run the one in which it was written.
	Leaf wire.Hash
	Run  wire.ID
	// Area and Person are those of the token behind a step. An entry InForce has none.
	Area   wire.Area
	Person wire.Pseudonym

	Set     string
	Version int
	Change  lifecycle.Change
	Hash    wire.Hash
	// Switch is the leaf of the entry about the switch that an entry InForce ends.
	Switch wire.Hash
}

// Chain has the entries about policy sets. An error is a halt.
type Chain interface {
	// Next gives take the entries that it has not taken yet, in their order: the first time all of them.
	Next(ctx context.Context, take func(proof Proof) error) error
	// End writes which version holds after a switch. However many instances write it, it is one entry.
	End(ctx context.Context, begun Proof, version lifecycle.Version) error
}

// History is what the evidence chain says about the policy sets of all areas. It implements
// lifecycle.Proofs and rollout.Proofs.
type History struct {
	chain Chain

	mu   sync.Mutex
	sets map[string]*line
	// switches counts those that have begun in any set so far.
	switches int
}

// New returns a history that reads the chain when somebody asks.
func New(chain Chain) *History {
	return &History{chain: chain, sets: map[string]*line{}}
}

// Compare returns for every area that contradicts the chain what is wrong there. It asks for the versions
// in force between two looks at the chain. A switch locks the store before it writes its entry, and
// whoever asks for the versions waits for it. So when both looks find the same switches, the versions show
// how every one of them has ended, whatever the clocks say. Otherwise it asks again; each time that takes
// another switch, so this comes to an end.
func (h *History) Compare(
	ctx context.Context, inForce func(ctx context.Context) ([]lifecycle.Version, error),
) (map[wire.Area]error, error) {
	switches, err := h.begun(ctx)
	if err != nil {
		return nil, err
	}
	for {
		versions, err := inForce(ctx)
		if err != nil {
			return nil, err
		}
		found, err := h.compare(ctx, versions)
		if err != nil {
			return nil, err
		}
		if found.switches == switches {
			return found.disputed, h.end(ctx, found.ended)
		}
		switches = found.switches
	}
}

// Approved implements lifecycle.Proofs.
func (h *History) Approved(ctx context.Context, version lifecycle.Version) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.read(ctx); err != nil {
		return err
	}
	return h.of(version.Set).approves(version)
}

// Last implements lifecycle.Proofs.
func (h *History) Last(ctx context.Context, set string) (wire.Area, int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.read(ctx); err != nil {
		return "", 0, err
	}
	known := h.of(set)
	return known.area, known.last, nil
}

// begun returns how many switches there are in the chain.
func (h *History) begun(ctx context.Context) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	err := h.read(ctx)
	return h.switches, err
}

// read takes the entries that have been added. The caller has the lock.
func (h *History) read(ctx context.Context) error {
	return h.chain.Next(ctx, func(proof Proof) error {
		known := h.sets[proof.Set]
		if known == nil {
			known = &line{versions: map[int]record{}}
			h.sets[proof.Set] = known
		}
		if err := known.take(proof); err != nil {
			return err
		}
		if proof.Change.Switches() {
			h.switches++
		}
		return nil
	})
}

// of returns what the chain says about a set, also when that is nothing.
func (h *History) of(set string) *line {
	if known := h.sets[set]; known != nil {
		return known
	}
	return &line{}
}

// comparison is what the chain says about the versions in force.
type comparison struct {
	// switches is how many the chain had by then.
	switches int
	disputed map[wire.Area]error
	ended    []ended
}

// ended says which version holds after a switch.
type ended struct {
	begun   Proof
	version lifecycle.Version
}

// compare compares the versions in force with the chain as it is now.
func (h *History) compare(ctx context.Context, versions []lifecycle.Version) (comparison, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.read(ctx); err != nil {
		return comparison{}, err
	}
	found := comparison{switches: h.switches, disputed: map[wire.Area]error{}}
	note := func(area wire.Area, why error) { found.disputed[area] = errors.Join(found.disputed[area], why) }
	areas := map[string]wire.Area{}
	for _, version := range versions {
		areas[version.Set] = version.Area
		known := h.of(version.Set)
		if why := known.holds(version); why != nil {
			note(version.Area, why)
		} else if switches := len(known.begun); switches > 0 {
			found.ended = append(found.ended, ended{known.begun[switches-1], version})
		}
	}
	for _, set := range slices.Sorted(maps.Keys(h.sets)) {
		known := h.sets[set]
		if area, stored := areas[set]; known.inForce != 0 && (!stored || area != known.area) {
			note(known.area, contradiction("version %d of %s is in force, but the area does not have it",
				known.inForce, set))
		}
	}
	return found, nil
}

// end writes how switches have ended, without the lock: nothing in the chain waits for this.
func (h *History) end(ctx context.Context, switches []ended) error {
	for _, each := range switches {
		if err := h.chain.End(ctx, each.begun, each.version); err != nil {
			return fmt.Errorf("say that version %d of %s is in force: %w", each.version.Number, each.version.Set, err)
		}
	}
	return nil
}
