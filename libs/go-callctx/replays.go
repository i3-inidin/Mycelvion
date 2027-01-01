// The memory of the proofs of possession that were accepted, so that each one counts once (K02 LLD 4.3).

package callctx

import (
	"crypto/sha256"
	"fmt"
	"sync"
	"time"
)

const (
	// proofKept is how long after it was made a proof is remembered: as long as it counts, and as long again as a
	// clock may be wrong, because a proof counts again when the clock of this component is put back by that much.
	proofKept = proofMaxAge + skew
	// callsPerSecond is the highest target of a unit whose callers have tokens: the entries of K13 (K13 LLD 3.1),
	// all of them at one instance and each in a call of its own.
	callsPerSecond = 2_000
	// maxProofs is how many proofs that makes, if the clocks of all callers are ahead by as much as they may be. The
	// second that has just begun counts as well.
	maxProofs = callsPerSecond * int((proofKept+skew)/time.Second+1)
)

// replays remembers proofs by the second in which they were made. That second is signed, so a proof that comes again
// is in the same group, and whole groups can go as soon as nobody can show their proofs any more.
type replays struct {
	mu     sync.Mutex
	groups map[int64]map[[sha256.Size]byte]struct{}
	count  int
	// oldest is the first second whose proofs are still remembered.
	oldest int64
}

// add remembers a proof. It refuses one that it knows, and every other one while it has no place left: a proof that
// is not remembered could be shown again.
func (r *replays) add(proof string, issued int64, now time.Time, limit int) error {
	id := sha256.Sum256([]byte(proof))
	r.mu.Lock()
	defer r.mu.Unlock()
	r.forget(now)
	group := r.groups[issued]
	if _, known := group[id]; known {
		return fmt.Errorf("proof was used before: %w", ErrToken)
	}
	if r.count >= limit {
		return fmt.Errorf("%d proofs of possession are remembered: %w", r.count, ErrOverloaded)
	}
	if group == nil {
		if r.groups == nil {
			r.groups = map[int64]map[[sha256.Size]byte]struct{}{}
		}
		group = map[[sha256.Size]byte]struct{}{}
		r.groups[issued] = group
	}
	group[id] = struct{}{}
	r.count++
	return nil
}

// forget drops the groups that are too old, once in every second.
func (r *replays) forget(now time.Time) {
	oldest := now.Add(-proofKept).Unix()
	if oldest == r.oldest {
		return
	}
	r.oldest = oldest
	for second, group := range r.groups {
		if second < oldest {
			r.count -= len(group)
			delete(r.groups, second)
		}
	}
}
