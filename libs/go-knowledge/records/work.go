// Work that waits, and who does it.

package records

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// Work that is added again starts anew, also when somebody works on it at the moment.
	order = `INSERT INTO job (kind, object, revision) VALUES ($1, $2, $3)
ON CONFLICT (kind, object, revision) DO UPDATE SET attempts = 0, due = now(), ticket = NULL, failure = '',
  given_up = false, refused = false, created = now()`
	// Whoever works on the object at the moment can still write to an index until its time is over, so the
	// removal waits for that.
	orderRemoval = `INSERT INTO job (kind, object, revision, due)
SELECT 'remove', id, 0, greatest(now(), (SELECT max(due) FROM job WHERE job.object = given.id AND ticket IS NOT NULL))
FROM unnest($1::uuid[]) AS given (id)`
	forgetWork = "DELETE FROM job WHERE object = ANY($1::uuid[]) AND kind <> 'remove'"

	backlog = `SELECT count(*) FROM (
  SELECT FROM job WHERE NOT given_up AND kind NOT IN ('embed', 'publish') LIMIT $1) AS waiting`
	pending = `SELECT kind, count(*) FILTER (WHERE NOT given_up AND NOT refused), count(*) FILTER (WHERE refused),
  count(*) FILTER (WHERE given_up)
FROM job GROUP BY kind`

	take = `UPDATE job SET attempts = attempts + 1, ticket = nextval('job_ticket'), refused = false,
  due = now() + make_interval(secs => $2)
WHERE (kind, object, revision) = (SELECT kind, object, revision FROM job
  WHERE kind = $1 AND NOT given_up AND due <= now() ORDER BY due LIMIT 1 FOR UPDATE SKIP LOCKED)
RETURNING kind, object, revision, attempts, ticket`
	finish  = "DELETE FROM job WHERE kind = $1 AND object = $2 AND revision = $3 AND ticket = $4"
	putBack = `UPDATE job SET ticket = NULL, failure = $6, given_up = $7, attempts = attempts - $8,
  refused = $9::bigint > 0,
  due = CASE WHEN $9::bigint = 0 OR ($9::bigint = change AND $10::boolean) THEN now() + make_interval(secs => $5)
    ELSE greatest(settled, now()) END
FROM model_choice
WHERE kind = $1 AND object = $2 AND revision = $3 AND ticket = $4`
)

// Order adds work for a revision of an object, or for a statement; 0 stands for the whole object.
func (d *Database) Order(ctx context.Context, work knowledge.Work, object wire.ID, revision int) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, order, string(work), string(object), revision)
		return err
	})
}

// Withdraw orders that statements which have ended leave the indexes. No other work on them is left.
func (d *Database) Withdraw(ctx context.Context, statements []wire.ID) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		for _, step := range []string{orderRemoval, forgetWork} {
			if _, err := tx.Exec(ctx, step, convert[string](statements)); err != nil {
				return err
			}
		}
		return nil
	})
}

// Backlog returns how much work waits, but counts no further than the bound. Vectors do not count: an item
// is found without them, and a model gateway that is away must not stop the intake. Statements do not come
// from the intake.
func (d *Database) Backlog(ctx context.Context, bound int) (waiting int, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, backlog, bound).Scan(&waiting)
	})
	return waiting, err
}

// Pending returns how much work of every kind waits, how much of it for a model, and how much was given up.
func (d *Database) Pending(ctx context.Context) (map[knowledge.Work]knowledge.Pending, error) {
	counted := map[knowledge.Work]knowledge.Pending{}
	for _, work := range knowledge.Works {
		counted[work] = knowledge.Pending{}
	}
	err := d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, pending)
		var work knowledge.Work
		var left knowledge.Pending
		_, err := pgx.ForEachRow(rows, []any{&work, &left.Waiting, &left.Refused, &left.GivenUp}, func() error {
			counted[work] = left
			return nil
		})
		return err
	})
	return counted, err
}

// Take gives out the work of a kind that has waited longest, or nil. Nobody else gets it until the time is
// over.
func (d *Database) Take(
	ctx context.Context, work knowledge.Work, lease time.Duration,
) (job *knowledge.Job, err error) {
	err = d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, take, string(work), lease.Seconds())
		job, err = one(pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[knowledge.Job]))
		return err
	})
	return job, err
}

// Finish ends work that is done. When somebody else has it by now, or it was ordered again, it stays.
func (d *Database) Finish(ctx context.Context, job knowledge.Job) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, finish, string(job.Work), string(job.Object), job.Revision, job.Ticket)
		return err
	})
}

// PutBack gives work back that failed, unless somebody else has it by now. Refused work comes again at once
// when the choice of models has changed meanwhile, and when that has settled if it had not.
func (d *Database) PutBack(ctx context.Context, job knowledge.Job, setback knowledge.Setback) error {
	uncounted := 0
	if setback.Excused {
		uncounted = 1
	}
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if setback.Refused.Change > 0 {
			if _, err := tx.Exec(ctx, holdChoice); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, putBack, string(job.Work), string(job.Object), job.Revision, job.Ticket,
			setback.Pause.Seconds(), setback.Failure, setback.Final, uncounted,
			setback.Refused.Change, setback.Refused.Settled)
		return err
	})
}
