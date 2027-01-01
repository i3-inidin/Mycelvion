// The replay: what the evidence chain knows of deletions and the database does not, usually after a
// restore (K09 LLD 3.4).

package deletion

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// purpose is that of the calls: nothing stays that was deleted (I-09).
	purpose = "system.deletions"
	// overlap goes back behind the last deletion that is known, because one can be proven before it and
	// have had no effect.
	overlap = 24 * time.Hour
	// drift is how much the clock of the evidence chain can be behind.
	drift = time.Minute
	// pause lies between two comparisons as long as something is missing.
	pause = time.Second
	// share is the number of objects the database is asked about at once.
	share = 1000
)

// errNew is the state of a unit that has just started.
var errNew = errors.New("the deletions are not yet compared with the evidence chain")

// replay compares the deletions of the database with those of the evidence chain, and lets nobody in
// before nothing is missing.
type replay struct {
	halts     server.Gate
	written   *evidence.Reader
	database  *records.Database
	service   *Service
	catalogue *problem.Catalogue
	log       *slog.Logger

	mu sync.Mutex
	// state says what is still missing; nil means nothing.
	state error
}

// Attach carries out the deletions that the database of a unit has lost, and returns the gate for the
// calls of the unit. Until nothing is missing the unit is not ready, and the gate refuses every call with
// halted.deletions; what halts says comes first.
func Attach(
	base *unit.Base, halts server.Gate, written *evidence.Reader, database *records.Database, service *Service,
) server.Gate {
	made := &replay{
		halts: halts, written: written, database: database, service: service,
		catalogue: base.Catalogue, log: base.Log, state: errNew,
	}
	base.Health.Add("deletions", made.missing)
	base.Go("replay of deletions", made.run)
	return made
}

// Check lets a call in when nothing is halted and no deletion is missing.
func (r *replay) Check(call callctx.Call) *problem.Problem {
	if halted := r.halts.Check(call); halted != nil {
		return halted
	}
	if state := r.missing(); state != nil {
		return r.catalogue.New("halted.deletions", problem.WithCause(state))
	}
	return nil
}

// missing returns why the unit is closed, or nil.
func (r *replay) missing() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

// run compares until nothing is missing. It asks again after a pause, because the evidence chain can come later
// than the unit.
func (r *replay) run(ctx context.Context) error {
	for {
		state := r.compare(ctx)
		if ctx.Err() != nil {
			return nil
		}
		r.note(ctx, state)
		if state == nil {
			<-ctx.Done()
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pause):
		}
	}
}

// note keeps the state, and logs it when it has another reason than before.
func (r *replay) note(ctx context.Context, state error) {
	r.mu.Lock()
	before := r.state
	r.state = state
	r.mu.Unlock()
	if state == nil {
		r.log.InfoContext(ctx, "no deletion is missing")
		return
	}
	code := r.catalogue.From(state).Code
	if errors.Is(before, errNew) || r.catalogue.From(before).Code != code {
		r.log.WarnContext(ctx, "deletions are not compared", "code", code, "error", state)
	}
}

// compare carries out what is missing: first the deletions that were in effect before, and then those that
// were only proven. An error says what is still missing. The next attempt then begins at the same place, also
// after another start.
func (r *replay) compare(ctx context.Context) error {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(purpose))
	defer cancel()
	since, err := r.database.BeginReplay(ctx)
	if err != nil {
		return err
	}
	proven, err := r.proven(ctx, since.Add(-overlap))
	if err != nil {
		return err
	}
	if err := r.each(ctx, inEffect(proven), r.restore); err != nil {
		return err
	}
	_, missing, err := r.database.Unbroken(ctx)
	if err != nil {
		return err
	}
	if missing > 0 {
		cause := fmt.Errorf("%d deletions are missing, and the evidence chain does not have them", missing)
		return r.catalogue.New("halted.deletions", problem.WithCause(cause))
	}
	if err := r.each(ctx, proven, r.deleteAnew); err != nil {
		return err
	}
	return r.database.EndReplay(ctx)
}

// proven returns the deletions that the evidence chain knows since a time, in their order and over all epochs.
func (r *replay) proven(ctx context.Context, since time.Time) (found []knowledge.Deletion, err error) {
	err = r.written.Since(ctx, kind, since, func(stored evidence.Stored) error {
		var fields entry
		if err := json.Unmarshal(stored.Fields, &fields); err != nil {
			return fmt.Errorf("entry %d about a deletion: %w", stored.Sequence, err)
		}
		lost := knowledge.Deletion{
			Sequence: fields.Sequence, Object: fields.Original, Reason: fields.Reason, Request: fields.Request,
			Time: stored.Time.Time, Evidence: stored.Reference(),
		}
		if fields.Decision != "" {
			if lost.Decision, err = wire.ParseEvidenceRef(fields.Decision); err != nil {
				return fmt.Errorf("entry %d about a deletion: %w", stored.Sequence, err)
			}
		}
		found = append(found, lost)
		return nil
	})
	return found, err
}

// inEffect returns the deletions that came into effect. A unit that proves a deletion and then fails to
// commit it leaves an entry without effect: the next deletion gets its number, and the object can be
// deleted again later. So an entry does not count if a later one has the same number or the same object.
func inEffect(proven []knowledge.Deletion) (found []knowledge.Deletion) {
	numbers, objects := map[int64]bool{}, map[wire.ID]bool{}
	for _, each := range slices.Backward(proven) {
		if !numbers[each.Sequence] && !objects[each.Object] {
			found = append(found, each)
		}
		numbers[each.Sequence], objects[each.Object] = true, true
	}
	slices.Reverse(found)
	return found
}

// each takes a step for each of the deletions whose object is not deleted in the database.
func (r *replay) each(
	ctx context.Context, proven []knowledge.Deletion, step func(ctx context.Context, lost knowledge.Deletion) error,
) error {
	for some := range slices.Chunk(proven, share) {
		objects := make([]wire.ID, len(some))
		for index, one := range some {
			objects[index] = one.Object
		}
		deleted, err := r.database.Deleted(ctx, objects)
		if err != nil {
			return err
		}
		known := map[wire.ID]bool{}
		for _, one := range deleted {
			known[one.Object] = true
		}
		for _, one := range some {
			if known[one.Object] {
				continue
			}
			err := r.database.Write(ctx, func(ctx context.Context) error { return r.again(ctx, one, step) })
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// again takes a step for a deletion as the only change of its object, unless the other unit has deleted
// the object by now, or its source still has the item.
func (r *replay) again(
	ctx context.Context, lost knowledge.Deletion, step func(ctx context.Context, lost knowledge.Deletion) error,
) error {
	object, err := r.database.Item(ctx, lost.Object)
	if err != nil {
		return err
	}
	if object != nil {
		if lost.Reason == knowledge.DeletedInSource && object.Confirmed.After(lost.Time.Add(drift)) {
			return nil
		}
		if err := r.database.Hold(ctx, object.Source, object.Name); err != nil {
			return err
		}
	}
	if _, err := r.database.LastDeletion(ctx); err != nil {
		return err
	}
	if deleted, err := r.database.Deleted(ctx, []wire.ID{lost.Object}); err != nil || len(deleted) > 0 {
		return err
	}
	return step(ctx, lost)
}

// restore gives a deletion its number and its proof back, unless another one has the number by now.
func (r *replay) restore(ctx context.Context, lost knowledge.Deletion) error {
	next, err := r.database.Deletions(ctx, lost.Sequence-1, 1)
	if err != nil || len(next) > 0 && next[0].Sequence == lost.Sequence {
		return err
	}
	made, err := r.database.Derivatives(ctx, lost.Object)
	if err != nil {
		return err
	}
	return r.service.apply(ctx, []knowledge.Deletion{lost}, [][]knowledge.Derivative{made})
}

// deleteAnew deletes an object of which there is only a proof. Its number belongs to another deletion, so
// this one gets a number and a proof of its own.
func (r *replay) deleteAnew(ctx context.Context, lost knowledge.Deletion) error {
	cause := knowledge.Cause{Reason: lost.Reason, Request: lost.Request, Decision: lost.Decision}
	_, err := r.service.Delete(ctx, []wire.ID{lost.Object}, cause)
	return err
}
