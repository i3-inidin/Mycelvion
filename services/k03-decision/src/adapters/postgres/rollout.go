// Where the instances of the unit meet (K03 LLD 5.3).

package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/rollout"
)

const (
	plan = `SELECT generation, preparation, set_name, number, preparation <> '' AND until < now()
FROM rollout FOR UPDATE`
	silent = "DELETE FROM instance WHERE seen < now() - make_interval(secs => $1)"
	arrive = `INSERT INTO instance (id, seen, generation, prepared) VALUES ($1, now(), $2, $3)
ON CONFLICT (id) DO UPDATE SET seen = now(), generation = $2, prepared = $3`
	leave   = "DELETE FROM instance WHERE id = $1"
	missing = "SELECT id FROM instance WHERE prepared <> $1 ORDER BY id"
	behind  = "SELECT EXISTS (SELECT FROM instance JOIN rollout ON instance.generation < rollout.generation)"

	begin = `UPDATE rollout
SET preparation = $1, set_name = $2, number = $3, until = now() + make_interval(secs => $4)`
	end = "UPDATE rollout SET preparation = '' WHERE preparation = $1"
	// switched also ends the preparation that led to the change.
	switched = "UPDATE rollout SET generation = generation + 1, preparation = ''"

	// settled waits for the end of a switch, which holds the plan, and keeps the next one from beginning.
	settled    = "SELECT generation FROM rollout FOR SHARE"
	everywhere = columns + "content" + tables + "state = 'active' ORDER BY area, set_name"

	hold = "INSERT INTO announcement (id, kind, content) VALUES ($1, $2, $3)"
	// ripe are the events for which no instance is behind any more.
	ripe = `SELECT id, kind, content FROM announcement
WHERE NOT EXISTS (SELECT FROM instance WHERE generation < $1) ORDER BY sequence`
	announced = "DELETE FROM announcement"
)

// Meet implements rollout.Store. The last instance that has followed a change releases its event.
func (p *Policies) Meet(ctx context.Context, standing rollout.Standing) (rollout.Plan, error) {
	var agreed rollout.Plan
	err := p.write(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		if agreed, err = lockPlan(ctx, tx); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, arrive, standing.Instance, standing.Generation, standing.Prepared); err != nil {
			return err
		}
		return announce(ctx, tx, agreed.Generation)
	})
	return agreed, err
}

// Leave implements rollout.Store.
func (p *Policies) Leave(ctx context.Context, instance string) error {
	return p.change(ctx, leave, instance)
}

// Begin implements rollout.Store.
func (p *Policies) Begin(ctx context.Context, wanted rollout.Preparation) error {
	return p.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		agreed, err := lockPlan(ctx, tx)
		if err != nil {
			return err
		}
		if agreed.Preparation.ID != "" {
			return fmt.Errorf("%w: version %d of %s is being prepared", lifecycle.ErrState,
				agreed.Preparation.Number, agreed.Preparation.Set)
		}
		_, err = tx.Exec(ctx, begin, wanted.ID, wanted.Set, wanted.Number, rollout.Life.Seconds())
		return err
	})
}

// Missing implements rollout.Store.
func (p *Policies) Missing(ctx context.Context, preparation string) ([]string, error) {
	var found []string
	err := p.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		agreed, err := lockPlan(ctx, tx)
		if err != nil {
			return err
		}
		if agreed.Preparation.ID != preparation {
			return fmt.Errorf("%w: the preparation is over", lifecycle.ErrInstances)
		}
		rows, err := tx.Query(ctx, missing, preparation)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	return found, err
}

// End implements rollout.Store.
func (p *Policies) End(ctx context.Context, preparation string) error {
	return p.change(ctx, end, preparation)
}

// Behind implements rollout.Store.
func (p *Policies) Behind(ctx context.Context) (bool, error) {
	var found bool
	err := p.store.Read(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, behind).Scan(&found) })
	return found, err
}

// InForce implements rollout.Store. Versions and generation are of the same moment, and what a switch
// that had begun by then has changed is among them.
func (p *Policies) InForce(ctx context.Context) ([]lifecycle.Version, int64, error) {
	var found []lifecycle.Version
	var generation int64
	err := p.write(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		if err = tx.QueryRow(ctx, settled).Scan(&generation); err != nil {
			return err
		}
		found, err = p.read(ctx, everywhere)
		return err
	})
	return found, generation, err
}

// change carries out one statement.
func (p *Policies) change(ctx context.Context, statement string, arguments ...any) error {
	return p.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, statement, arguments...)
		return err
	})
}

// lockPlan reads the plan and keeps everybody else from it until the transaction ends. What has lasted
// for too long is over from here on: a preparation, and the wait for an instance that is silent.
func lockPlan(ctx context.Context, tx pgx.Tx) (rollout.Plan, error) {
	var agreed rollout.Plan
	var over bool
	wanted := &agreed.Preparation
	err := tx.QueryRow(ctx, plan).Scan(&agreed.Generation, &wanted.ID, &wanted.Set, &wanted.Number, &over)
	if err != nil {
		return agreed, err
	}
	if over {
		if _, err := tx.Exec(ctx, end, wanted.ID); err != nil {
			return agreed, err
		}
		wanted.ID = ""
	}
	_, err = tx.Exec(ctx, silent, rollout.Silence.Seconds())
	return agreed, err
}

// announce sends the events that waited until every instance decides with the rules they are about.
func announce(ctx context.Context, tx pgx.Tx, current int64) error {
	rows, err := tx.Query(ctx, ripe, current)
	if err != nil {
		return err
	}
	messages, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (outbox.Message, error) {
		var message outbox.Message
		err := row.Scan(&message.ID, &message.Kind, &message.Content)
		return message, err
	})
	if err != nil || len(messages) == 0 {
		return err
	}
	for _, message := range messages {
		if err := outbox.Put(ctx, tx, message); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, announced)
	return err
}
