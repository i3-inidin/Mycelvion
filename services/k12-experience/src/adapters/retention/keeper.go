// Package retention deletes what K12 may not keep any longer (K12 LLD 3.6): run records after 13 months,
// and the personal store of a person 30 days after they have left. Before something of a person goes, K17
// says whether a legal hold keeps it. Without its answer everything stays.
package retention

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/deletions"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/reports"
)

const (
	// Persons is the subject on which K02 says who comes and who leaves.
	Persons = "mycelvion.k02.persons"
	// purpose is that of everything K12 does here, on its own account.
	purpose = "system.deletions"

	day = 24 * time.Hour
	// farewell is how long a personal store waits for a person who has left.
	farewell = 30 * day
	// patience is how long the work may fail until somebody has to look.
	patience = 2 * day
)

//go:embed generated/k02.events.v1.json
var eventsText []byte

// Events is the contract k02.events.v1, whose events about people the unit follows.
var Events = contract.MustLoad(eventsText)

// Holds knows the legal holds; privacy.Holds does.
type Holds interface {
	// Keep reports whether what the component has about a person has to stay.
	Keep(ctx context.Context, person wire.Pseudonym) (bool, error)
}

// Seals opens what K12 has sealed; keys.Box does.
type Seals interface {
	Open(ctx context.Context, sealed keys.Sealed, place string) ([]byte, error)
}

// Proofs writes into the evidence chain; evidence.Writer does.
type Proofs interface {
	Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error)
}

// Stores ends personal stores; personal.Stores does.
type Stores interface {
	End(ctx context.Context, person wire.Pseudonym, process wire.ID, asked time.Time) error
}

// Keeper deletes every night what has to go.
type Keeper struct {
	Holds  Holds
	Seals  Seals
	Proofs Proofs
	Stores Stores
	Store  *postgres.Store
	Log    *slog.Logger
	// Now is the clock, and Pause the time between two looks at it.
	Now   func() time.Time
	Pause time.Duration

	mu   sync.Mutex
	last time.Time
}

// Attach lets the keeper work as long as the unit runs. It begins as if the last night had been missed.
func (k *Keeper) Attach(base *unit.Base, bus *events.Bus) error {
	k.last = k.Now().Add(-day)
	if err := bus.Follow(Events, Persons, k.person); err != nil {
		return err
	}
	base.Go("end of retention", k.run)
	base.Health.AddNotice("retention", k.late)
	return nil
}

// person notes who has left. Whoever is suspended can come back, so nothing happens then.
func (k *Keeper) person(ctx context.Context, event events.Event) error {
	var said struct {
		Person wire.Pseudonym `json:"person"`
		State  string         `json:"state"`
	}
	if err := event.Decode(&said); err != nil {
		return err
	}
	switch {
	case event.Type == "k02.person.deprovisioned":
		return k.Store.Leave(ctx, said.Person, k.Now())
	case event.Type == "k02.person.provisioned", said.State == "active":
		return k.Store.Return(ctx, said.Person)
	}
	return nil
}

// run works every night. A night that fails is tried again after a pause.
func (k *Keeper) run(ctx context.Context) error {
	for ctx.Err() == nil {
		now := k.Now()
		if k.latest().Before(deletions.Night(now)) {
			if err := k.night(ctx, now); err == nil {
				k.done(now)
			} else if ctx.Err() == nil {
				k.Log.Warn("end of retention not finished", "error", err)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(k.Pause):
		}
	}
	return nil
}

// night deletes what has to go now. It ends with the first failure, and what is left waits for the next
// attempt.
func (k *Keeper) night(ctx context.Context, now time.Time) error {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(purpose))
	defer cancel()
	before := now.AddDate(0, -reports.Months, 0)
	holders, err := k.Store.ExpiredHolders(ctx, before)
	if err != nil {
		return err
	}
	for _, each := range holders {
		pseudonym, err := k.Seals.Open(ctx, each.Pseudonym, each.Period.Holder(each.Hash))
		if err != nil {
			return err
		}
		if err := k.delete(ctx, wire.Pseudonym(pseudonym), func() ([]wire.ID, error) {
			return k.Store.Expired(ctx, each.Period, each.Hash, before)
		}); err != nil {
			return err
		}
	}
	// What is left of erased records belongs to nobody, so no legal hold can keep it.
	if err := k.delete(ctx, "", func() ([]wire.ID, error) {
		return k.Store.ExpiredNumbers(ctx, before)
	}); err != nil {
		return err
	}
	if err := k.Store.Tidy(ctx, before); err != nil {
		return err
	}
	return k.leavers(ctx, now)
}

// delete deletes records step by step until none is found. K17 is asked before every step whether what
// belongs to a person has to stay, and every step is proven before it is done.
func (k *Keeper) delete(ctx context.Context, holder wire.Pseudonym, find func() ([]wire.ID, error)) error {
	for {
		records, err := find()
		if err != nil || len(records) == 0 {
			return err
		}
		if holder.IsPerson() {
			if kept, err := k.Holds.Keep(ctx, holder); err != nil || kept {
				return err
			}
		}
		if _, err := k.Proofs.Write(ctx, deletions.Ended(records)); err != nil {
			return err
		}
		if err := k.Store.DeleteRecords(ctx, records); err != nil {
			return err
		}
	}
}

// leavers ends the personal stores of those who left long enough ago, unless a legal hold keeps them.
func (k *Keeper) leavers(ctx context.Context, now time.Time) error {
	gone, err := k.Store.Leavers(ctx, now.Add(-farewell))
	if err != nil {
		return err
	}
	for _, each := range gone {
		kept, err := k.Holds.Keep(ctx, each.Person)
		if err != nil {
			return err
		}
		if kept {
			continue
		}
		if _, err := k.Proofs.Write(ctx, deletions.Left(each.Process)); err != nil {
			return err
		}
		if err := k.Stores.End(ctx, each.Person, each.Process, now); err != nil {
			return err
		}
	}
	return nil
}

// latest returns when the work of a night was done the last time, and done sets it.
func (k *Keeper) latest() time.Time {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.last
}

func (k *Keeper) done(at time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.last = at
}

// late says in the health report that things have stayed for too long.
func (k *Keeper) late() error {
	last := k.latest()
	if k.Now().Sub(last) <= patience {
		return nil
	}
	return fmt.Errorf("the end of retention was not reached since %s", last.UTC().Format(time.RFC3339))
}
