// One sync: what it goes through, and how far K09 has the source afterwards.

package syncs

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-connector"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// run is one sync.
type run struct {
	*Worker

	call    callctx.Call
	started time.Time
	source  Source
	// sharing reads who may read an item. It is nil when an administrator maps the readers.
	sharing connector.Sharing
	state   State

	// looked is when the last look at the changes began, and token what the source gave for the next one, if
	// there was one in this sync.
	looked time.Time
	token  string
	// items are those that K09 had when a full sync began and that the source has not shown yet, with their
	// versions.
	items map[string]string
	// newer holds the items that a look at the changes has shown meanwhile. What the source says about them
	// afterwards, while it lists everything, is older.
	newer map[string]bool

	// count is how many items the sync has dealt with, under the lock of the worker.
	count int
}

// do goes through what this kind of sync asks for.
func (r *run) do(ctx context.Context, kind Kind) error {
	switch kind {
	case Full:
		return r.full(ctx)
	case Rights:
		return r.rights(ctx)
	}
	err := r.work(ctx, r.look)
	if errors.Is(err, connector.ErrUnknownToken) {
		r.Log.InfoContext(ctx, "the source has forgotten the token; a full sync follows")
		r.state.Token = ""
		return r.full(ctx)
	}
	return err
}

// full compares everything in the source with what K09 has.
func (r *run) full(ctx context.Context) error {
	r.items, r.newer = map[string]string{}, map[string]bool{}
	until := ""
	err := r.work(ctx, func(ctx context.Context, lanes *lanes) error {
		err := r.each(ctx, func(held Held) error {
			r.items[held.Name] = held.Version
			return nil
		})
		if err != nil {
			return err
		}
		until, err = r.Adapter.Changes(ctx, "", func(change connector.Change) error {
			return r.met(ctx, lanes, change)
		})
		if err != nil {
			return err
		}
		return r.gone(ctx, lanes)
	})
	if err != nil {
		return err
	}
	next := r.state
	next.Token, next.LastFullSync = cmp.Or(r.token, until), r.started
	if r.started.After(next.CompleteUntil) {
		next.CompleteUntil = r.started
	}
	r.forget(r.call.Run)
	return r.save(ctx, next)
}

// met takes an item that the source shows during a full sync.
func (r *run) met(ctx context.Context, lanes *lanes, change connector.Change) error {
	if err := r.meanwhile(ctx, lanes); err != nil {
		return err
	}
	if r.newer[change.ID] {
		return nil
	}
	version, held := r.items[change.ID]
	delete(r.items, change.ID)
	return lanes.add(ctx, task{Change: change, held: held, version: version})
}

// gone deletes the items that the source has not shown.
func (r *run) gone(ctx context.Context, lanes *lanes) error {
	for name := range r.items {
		if err := r.meanwhile(ctx, lanes); err != nil {
			return err
		}
		if r.newer[name] {
			continue
		}
		missing := connector.Change{Item: connector.Item{ID: name}, Gone: true}
		if err := lanes.add(ctx, task{Change: missing}); err != nil {
			return err
		}
	}
	return nil
}

// rights reads again who may read what K09 has. A source with a mapping has nothing to read: K09 looks at
// the mapping with every question.
func (r *run) rights(ctx context.Context) error {
	if r.sharing == nil {
		return nil
	}
	return r.work(ctx, func(ctx context.Context, lanes *lanes) error {
		return r.each(ctx, func(held Held) error {
			if err := r.meanwhile(ctx, lanes); err != nil {
				return err
			}
			known := connector.Change{Item: connector.Item{ID: held.Name}}
			return lanes.add(ctx, task{Change: known, held: true, onlyRights: true})
		})
	})
}

// meanwhile looks at the changes when that is due during a long sync. Otherwise K09 would not hear of any
// change until the end, and the rights would age until it releases nothing of the source any more.
func (r *run) meanwhile(ctx context.Context, lanes *lanes) error {
	if r.state.Token == "" || time.Since(r.looked) < r.Interval {
		return nil
	}
	err := r.look(ctx, lanes)
	if errors.Is(err, connector.ErrUnknownToken) {
		r.state.Token, r.token = "", ""
		return nil
	}
	return err
}

// look goes through what has changed since the last look, and through what went wrong before. Then it
// stores how far K09 has the source.
func (r *run) look(ctx context.Context, lanes *lanes) error {
	r.looked = time.Now()
	for _, each := range r.postponed() {
		if err := lanes.add(ctx, each); err != nil {
			return err
		}
	}
	until, err := r.Adapter.Changes(ctx, r.state.Token, func(change connector.Change) error {
		if r.newer != nil {
			r.newer[change.ID] = true
		}
		return lanes.add(ctx, task{Change: change})
	})
	if err != nil {
		return err
	}
	if err := lanes.settle(ctx); err != nil {
		return err
	}
	next := r.state
	next.Token, next.CompleteUntil = until, r.looked
	if err := r.save(ctx, next); err != nil {
		return err
	}
	r.token = until
	r.status.delta(r.looked)
	return nil
}

// each visits what K09 has of the source.
func (r *run) each(ctx context.Context, visit func(Held) error) error {
	for last := wire.ID(""); ; {
		var page []Held
		err := r.patiently(ctx, func(ctx context.Context) (err error) {
			page, err = r.Keeper.Items(ctx, r.source.ID, last)
			return err
		})
		if err != nil || len(page) == 0 {
			return err
		}
		for _, held := range page {
			if err := visit(held); err != nil {
				return err
			}
		}
		last = page[len(page)-1].Object
	}
}

// save stores how far K09 has the source. Every item is dealt with by then.
func (r *run) save(ctx context.Context, next State) error {
	next.LeftOut = r.leftOut()
	err := r.patiently(ctx, func(ctx context.Context) error { return r.Keeper.SaveState(ctx, r.source.ID, next) })
	if err == nil {
		r.state = next
		r.status.reached(next)
	}
	return err
}

// report writes the end of a sync into the log.
func (r *run) report(ctx context.Context, kind Kind, err error) {
	outcome := "complete"
	if err != nil {
		outcome = "ended_early"
	}
	left := r.leftOut()
	r.mu.Lock()
	count := r.count
	r.mu.Unlock()
	r.Log.InfoContext(ctx, "sync ended", "kind", string(kind), "outcome", outcome, "count", count, "left_out", left,
		"ms", time.Since(r.started).Milliseconds())
}
