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
	// Leaf is the hash of the entry, Epoch the one of the chain in which it stands, and Run the one in which it
	// was written.
	Leaf  wire.Hash
	Epoch uint64
	Run   wire.ID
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
	// Next gives take the entries that it has not taken yet, in their order: the first time all of them. After
	// ErrLost it begins again with the first one that is left.
	Next(ctx context.Context, take func(proof Proof) error) error
	// Epoch is the one that took entries at the last call of Next. After a loss a new one begins.
	Epoch() uint64
	// End writes which version holds after a switch. However many instances write it, it is one entry.
	End(ctx context.Context, begun Proof, version lifecycle.Version) error
}

// History is what the evidence chain says about the policy sets of all areas. It implements
// lifecycle.Proofs and rollout.Proofs.
type History struct {
	chain Chain
	seals Seals
	tell  Tell

	mu   sync.Mutex
	sets map[string]*line
	// signed has for every set the hash of the statement and the signature that were valid the last time.
	signed map[string]wire.Hash
	// told has for every set the last version that tell has heard of, and the epoch at that time.
	told map[string]told
	// moves counts the entries about the begin and the end of a switch in any set that were taken so far.
	moves int
}

// New returns a history that reads the chain when somebody asks.
func New(chain Chain, seals Seals, tell Tell) *History {
	return &History{
		chain: chain, seals: seals, tell: tell,
		sets: map[string]*line{}, signed: map[string]wire.Hash{}, told: map[string]told{},
	}
}

// Compare returns for every area that contradicts the chain what is wrong there, or why nobody knows whether K03
// has signed its versions. Whoever asks for the versions in force waits for a running switch, which locks the
// store before it writes its entry. So the versions show how every switch in the chain has ended, and Compare
// says so there.
func (h *History) Compare(
	ctx context.Context, inForce func(ctx context.Context) ([]lifecycle.Version, error),
) (map[wire.Area]error, error) {
	found, err := h.examine(ctx, inForce)
	if err != nil {
		return nil, err
	}
	h.report(found.older)
	areas := map[wire.Area]error{}
	for _, each := range found.disputes {
		areas[each.area] = errors.Join(areas[each.area], each.Why)
	}
	return areas, h.end(ctx, found.ended)
}

// Proven implements lifecycle.Proofs and rollout.Proofs.
func (h *History) Proven(
	ctx context.Context, area wire.Area, stored lifecycle.Stored,
) ([]lifecycle.Version, map[string]lifecycle.Dispute, error) {
	var versions []lifecycle.Version
	found, err := h.examine(ctx, func(ctx context.Context) ([]lifecycle.Version, error) {
		var err error
		versions, err = stored(ctx, area)
		return versions, err
	})
	if err != nil {
		return nil, nil, err
	}
	disputed := map[string]lifecycle.Dispute{}
	for _, each := range found.disputes {
		if each.area != area {
			continue
		}
		if !errors.Is(each.Why, lifecycle.ErrUnproven) {
			return nil, nil, each.Why
		}
		disputed[each.set] = each.Dispute
	}
	proven := slices.DeleteFunc(slices.Clone(versions), func(version lifecycle.Version) bool {
		_, is := disputed[version.Set]
		return is
	})
	return proven, disputed, nil
}

// examine compares versions in force with the chain. It asks for them between two looks at the chain: when both
// find the same begins and ends of switches, nothing has changed in between, whatever the clocks say. Otherwise
// it asks again; each time that takes another entry, so this comes to an end.
func (h *History) examine(
	ctx context.Context, inForce func(ctx context.Context) ([]lifecycle.Version, error),
) (comparison, error) {
	moves, err := h.moved(ctx)
	if err != nil {
		return comparison{}, err
	}
	for {
		versions, err := inForce(ctx)
		if err != nil {
			return comparison{}, err
		}
		found, err := h.compare(ctx, versions, h.check(ctx, versions))
		if err != nil || found.moves == moves {
			return found, err
		}
		moves = found.moves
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

// moved returns how many begins and ends of switches there are in the chain.
func (h *History) moved(ctx context.Context) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	err := h.read(ctx)
	return h.moves, err
}

// read takes the entries that have been added. The caller has the lock.
func (h *History) read(ctx context.Context) error {
	err := h.chain.Next(ctx, h.take)
	for errors.Is(err, ErrLost) {
		clear(h.sets)
		err = h.chain.Next(ctx, h.take)
	}
	return err
}

// take adds an entry to what the chain says about its set.
func (h *History) take(proof Proof) error {
	known := h.sets[proof.Set]
	if known == nil {
		known = &line{versions: map[int]record{}}
		h.sets[proof.Set] = known
	}
	if err := known.take(proof); err != nil {
		return err
	}
	if proof.Change.Switches() || proof.Change == InForce {
		h.moves++
	}
	return nil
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
	// moves is how many the chain had by then.
	moves    int
	disputes []dispute
	ended    []ended
	older    []older
}

// dispute is about a set of an area. Unless it is ErrUnproven, nobody knows yet whether there is one.
type dispute struct {
	set  string
	area wire.Area
	lifecycle.Dispute
}

// ended says which version holds after a switch.
type ended struct {
	begun   Proof
	version lifecycle.Version
}

// compare compares the versions in force and their signatures with the chain as it is now.
func (h *History) compare(ctx context.Context, versions []lifecycle.Version, seals []seal) (comparison, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.read(ctx); err != nil {
		return comparison{}, err
	}
	found, areas := comparison{moves: h.moves}, map[string]wire.Area{}
	for index, version := range versions {
		areas[version.Set] = version.Area
		known := h.of(version.Set)
		why := known.holds(version)
		if why == nil {
			why = h.unsigned(version, seals[index])
		}
		if why != nil {
			found.disputes = append(found.disputes,
				dispute{version.Set, version.Area, known.dispute(version.Area, version.Number, why)})
			continue
		}
		if since, now := known.since(version.Number), h.chain.Epoch(); since < now {
			found.older = append(found.older, older{version, since, now})
		}
		if switches := len(known.begun); switches > 0 {
			found.ended = append(found.ended, ended{known.begun[switches-1], version})
		}
	}
	for _, set := range slices.Sorted(maps.Keys(h.sets)) {
		known := h.sets[set]
		if area, stored := areas[set]; known.inForce != 0 && (!stored || area != known.area) {
			why := contradiction("version %d of %s is in force, but the area does not have it", known.inForce, set)
			found.disputes = append(found.disputes, dispute{set, known.area, known.dispute(known.area, 0, why)})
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
