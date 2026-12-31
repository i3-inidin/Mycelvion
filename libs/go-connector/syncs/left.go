// Items that are left out: which ones the worker tries again, and which ones it does not offer to K09 again.

package syncs

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// mostAgain bounds how many items the worker tries again with every look. When the source or K09 has a fault
// with everything, a look would go through the whole source otherwise.
const mostAgain = 1000

// left is what the worker remembers of an item that K09 does not have as the source has it.
type left struct {
	// version is the one that K09 has refused, and since is when the sync began that has heard this. Without
	// a version something went wrong with the item.
	version string
	since   time.Time
	// seen is the last sync that has met the item.
	seen wire.ID
}

// postpone leaves out an item at which something went wrong. The next look tries it again.
func (r *run) postpone(ctx context.Context, each task, reason error) (outcome string) {
	r.mu.Lock()
	r.left[each.ID] = left{seen: r.call.Run}
	if _, known := r.again[each.ID]; known || len(r.again) < mostAgain {
		r.again[each.ID] = each
	}
	r.mu.Unlock()
	return r.tell(ctx, each, reason)
}

// refuse leaves out an item that K09 does not take in this version.
func (r *run) refuse(ctx context.Context, each task, reason error) (outcome string) {
	r.mu.Lock()
	r.left[each.ID] = left{version: each.Version, since: r.started, seen: r.call.Run}
	delete(r.again, each.ID)
	r.mu.Unlock()
	return r.tell(ctx, each, reason)
}

// settled forgets an item that K09 has as the source has it. The lock is held.
func (w *Worker) settled(name string) {
	delete(w.left, name)
	delete(w.again, name)
}

// tell writes into the log why an item is left out. It names the item by the hash of its ID.
func (r *run) tell(ctx context.Context, each task, reason error) (outcome string) {
	r.Log.WarnContext(ctx, "item left out", "id", string(wire.SHA256([]byte(each.ID))),
		"code", r.explained(reason).Code, "error", reason)
	return leftOut
}

// isRefused reports whether K09 has refused this version of an item and nothing speaks for another answer.
// An administrator may have changed the source since, and after the time between two full syncs the rules of
// the installation may be others.
func (r *run) isRefused(each task) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	known, found := r.left[each.ID]
	if !found || known.version == "" || known.version != each.Version ||
		!known.since.After(r.source.Changed) || time.Since(known.since) >= r.Complete {
		return false
	}
	known.seen = r.call.Run
	r.left[each.ID] = known
	return true
}

// postponed returns what the last syncs could not deal with.
func (w *Worker) postponed() []task {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Collect(maps.Values(w.again))
}

// leftOut returns how many items K09 does not have as the source has them.
func (w *Worker) leftOut() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.before + len(w.left)
}

// forget keeps only what a full sync has left out. It has met everything there is.
func (w *Worker) forget(full wire.ID) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.before = 0
	for name, each := range w.left {
		if each.seen != full {
			w.settled(name)
		}
	}
}
