// Package knowledge follows what K09 deletes, so that K12 keeps no reference to something that is gone
// (I-09, K12 LLD 3.5): with the events of K09 at once, and every night with its deletion log.
package knowledge

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/deletions"
)

// purpose is that of everything K12 does here, on its own account.
const purpose = "system.deletions"

// Records are the run records; postgres.Store has them.
type Records interface {
	// Referred returns those of the objects that a record names.
	Referred(ctx context.Context, objects []wire.ID) ([]wire.ID, error)
	// Referring returns records that name an object, at most as many as one step can change.
	Referring(ctx context.Context, object wire.ID) ([]wire.ID, error)
	// Forget takes an object out of records, and the words of people about these runs with it.
	Forget(ctx context.Context, object wire.ID, records []wire.ID) error
	Comparison(ctx context.Context, now time.Time) (deletions.Comparison, error)
	Compared(ctx context.Context, done deletions.Comparison) error
}

// Proofs writes into the evidence chain; evidence.Writer does.
type Proofs interface {
	Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error)
}

// Follower removes what K09 has deleted from the run records.
type Follower struct {
	Calls   *client.Client
	Records Records
	Proofs  Proofs
	Log     *slog.Logger
	// Now is the clock, and Pause the time between two looks whether a comparison is due.
	Now   func() time.Time
	Pause time.Duration

	mu   sync.Mutex
	last deletions.Comparison
}

// Attach follows K09 as long as the unit runs.
func (f *Follower) Attach(base *unit.Base, bus *events.Bus) error {
	if err := bus.Follow(Events, Originals, f.original); err != nil {
		return err
	}
	if err := bus.Follow(Events, Derivatives, f.derivative); err != nil {
		return err
	}
	base.Go("comparison with the deletions of K09", f.run)
	base.Health.AddNotice("deletions", f.late)
	return nil
}

// original handles what happens to originals.
func (f *Follower) original(ctx context.Context, event events.Event) error {
	if event.Type != "k09.original.deleted" {
		return nil
	}
	var gone struct {
		Object wire.ID `json:"object"`
	}
	if err := event.Decode(&gone); err != nil {
		return err
	}
	return f.forget(ctx, deletions.Original, gone.Object)
}

// derivative handles what is not valid any more. Run records name only statements.
func (f *Follower) derivative(ctx context.Context, event events.Event) error {
	var gone struct {
		Derivative wire.ID `json:"derivative"`
		Kind       string  `json:"kind"`
	}
	if err := event.Decode(&gone); err != nil || gone.Kind != "statement" {
		return err
	}
	return f.forget(ctx, deletions.Statement, gone.Derivative)
}

// forget takes an object out of every record that names it. Each step is proven before it is done.
func (f *Follower) forget(ctx context.Context, cause string, object wire.ID) error {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(purpose))
	defer cancel()
	for {
		records, err := f.Records.Referring(ctx, object)
		if err != nil || len(records) == 0 {
			return err
		}
		if _, err := f.Proofs.Write(ctx, deletions.Proof(cause, object, records)); err != nil {
			return err
		}
		if err := f.Records.Forget(ctx, object, records); err != nil {
			return err
		}
	}
}

// run compares every night. A comparison that fails is tried again after a pause: nothing is lost by
// waiting, because the log keeps everything.
func (f *Follower) run(ctx context.Context) error {
	for ctx.Err() == nil {
		if err := f.night(ctx); err != nil && ctx.Err() == nil {
			f.Log.Warn("deletions of k09 not compared", "error", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(f.Pause):
		}
	}
	return nil
}

// night compares when a night has come since the last comparison.
func (f *Follower) night(ctx context.Context) error {
	last, err := f.Records.Comparison(ctx, f.Now())
	if err != nil {
		return err
	}
	f.know(last)
	if !last.Due(f.Now()) {
		return nil
	}
	end, err := f.compare(ctx, last)
	if err != nil {
		return err
	}
	done := last.Next(end, f.Now())
	if err := f.Records.Compared(ctx, done); err != nil {
		return err
	}
	f.know(done)
	return nil
}

// compare applies the deletions of the log again and returns the number of its last one.
func (f *Follower) compare(ctx context.Context, last deletions.Comparison) (int64, error) {
	read, err := f.read(ctx, last.Previous)
	if err != nil {
		return 0, err
	}
	if from := last.From(read.Watermark); from != last.Previous {
		if read, err = f.read(ctx, from); err != nil {
			return 0, err
		}
	}
	for len(read.Deletions) > 0 {
		causes := read.gone()
		named, err := f.Records.Referred(ctx, slices.Collect(maps.Keys(causes)))
		if err != nil {
			return 0, err
		}
		for _, object := range named {
			if err := f.forget(ctx, causes[object], object); err != nil {
				return 0, err
			}
		}
		if read, err = f.read(ctx, read.end()); err != nil {
			return 0, err
		}
	}
	return read.Watermark, nil
}

// know keeps the last comparison for the health report.
func (f *Follower) know(last deletions.Comparison) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.last = last
}

// late says in the health report that no comparison has succeeded for too long.
func (f *Follower) late() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.last.Done.IsZero() || !f.last.Late(f.Now()) {
		return nil
	}
	return fmt.Errorf("the last comparison with the deletions of K09 was at %s", f.last.Done.UTC().Format(time.RFC3339))
}
