// The comparison of the database with the entries of K17 in the evidence chain (K17 LLD 3.6). It carries out again
// what can be, and keeps in mind what the database lacks.

package postgres

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/holds"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/losses"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

const (
	lockComparison = comparedUntil + " FOR UPDATE"
	// saveComparison moves the time on. Another instance can have been later; a time that has not come yet is wrong.
	saveComparison = `UPDATE chain_comparison SET until = $1
WHERE until IS NULL OR until < $1 OR until > $1::timestamptz + interval '1 minute'`

	// unknownRequests returns those of some requests that the database neither has nor counts as lost.
	unknownRequests = `SELECT asked.id FROM unnest($1::text[]) AS asked(id)
WHERE NOT EXISTS (SELECT FROM data_request WHERE data_request.id = asked.id::uuid)
  AND NOT EXISTS (SELECT FROM loss WHERE loss.id = asked.id::uuid)
ORDER BY asked.id`
	// openings waits for everybody who is writing a request: its entry is in the chain before the request is kept.
	openings = "LOCK TABLE data_request IN SHARE MODE"

	insertLoss = "INSERT INTO loss (id, kind, area, at) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING"
	// deleteHandled forgets what people have dealt with.
	deleteHandled = "DELETE FROM loss WHERE at <= $1"
	countLosses   = "SELECT kind, count(*), max(at) FROM loss GROUP BY kind"

	// lockOpen and lockAnyHold wait for a decision that is on its way.
	lockOpen    = "SELECT id FROM data_request WHERE id = $1 AND ended IS NULL FOR UPDATE"
	lockAnyHold = "SELECT state FROM legal_hold WHERE id = $1 FOR UPDATE"
	confirmHold = "UPDATE legal_hold SET state = $2, since = $3 WHERE id = $1"
	nextStep    = "SELECT count(*) + 1 FROM legal_hold_step WHERE hold = $1"
)

// errReplaced ends a comparison whose database was put back in the meantime. The next one reads from its time on.
var errReplaced = errors.New("the database was put back to an earlier time during the comparison")

// Chain finds what K17 has written; journal.Journal does.
type Chain interface {
	// Said returns what the evidence chain has about requests and legal holds since a time.
	Said(ctx context.Context, since time.Time) (*losses.Said, error)
}

// Losses compares the database with the evidence chain.
type Losses struct {
	Records
	Chain    Chain
	Requests *Requests
	// Keep is how long requests stay after their end.
	Keep time.Duration
	// Handled is the time until which people have dealt with what is missing; zero if nobody has said so.
	Handled time.Time
	Log     *slog.Logger
}

// change is something that a comparison has done or found, for the log.
type change struct {
	text string
	id   wire.ID
	kind string
	area wire.Area
}

// Compare is one comparison. The notice says what the database lacks, also when the evidence chain does not answer.
func (l *Losses) Compare(ctx context.Context) (notice string, err error) {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(privacy.Purpose))
	defer cancel()
	failure := l.compare(ctx)
	counts, err := l.counts(ctx)
	return losses.Notice(counts), errors.Join(failure, err)
}

// compare reads what K17 has written since the last comparison began, and brings the database in line with it in one
// transaction. Until then everything waits that asks Comparison.
func (l *Losses) compare(ctx context.Context) error {
	// The database keeps microseconds.
	began := l.Now().Truncate(time.Microsecond)
	var before *time.Time
	err := l.Database.Read(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, comparedUntil).Scan(&before) })
	if err != nil {
		return err
	}
	said, err := l.Chain.Said(ctx, losses.Since(before, began))
	if err != nil {
		return err
	}
	opened := slices.DeleteFunc(said.Opened(began.Add(-l.Keep)), l.handled)
	lost, err := l.lost(ctx, opened)
	if err != nil {
		return err
	}
	var done []change
	err = l.Database.Write(ctx, func(tx pgx.Tx) (err error) {
		var now *time.Time
		if err := tx.QueryRow(ctx, lockComparison).Scan(&now); err != nil {
			return err
		}
		if before != nil && (now == nil || now.Before(*before)) {
			return errReplaced
		}
		if done, err = l.carryOut(ctx, tx, said, lost); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, deleteHandled, l.Handled); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, saveComparison, began)
		return err
	})
	if err != nil {
		return err
	}
	for _, each := range done {
		l.Log.Warn(each.text, "id", each.id, "kind", each.kind, "area", each.area)
	}
	l.Comparison.finished(began)
	return nil
}

// handled says whether people have dealt with a loss.
func (l *Losses) handled(loss losses.Loss) bool { return !loss.At.After(l.Handled) }

// lost returns those of the opened requests that the database lacks. A request whose opening is not kept yet is not
// lost, so it looks a second time when everybody who was writing one has finished.
func (l *Losses) lost(ctx context.Context, opened []losses.Loss) ([]losses.Loss, error) {
	found, err := l.unknown(ctx, opened)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	err = l.Database.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, openings)
		return err
	})
	if err != nil {
		return nil, err
	}
	return l.unknown(ctx, found)
}

// unknown returns those requests that the database neither has nor counts as lost.
func (l *Losses) unknown(ctx context.Context, opened []losses.Loss) (found []losses.Loss, err error) {
	byID, ids := map[wire.ID]losses.Loss{}, make([]wire.ID, len(opened))
	for index, each := range opened {
		byID[each.ID], ids[index] = each, each.ID
	}
	err = l.Database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, unknownRequests, texts(ids))
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (losses.Loss, error) {
			var id wire.ID
			err := row.Scan(&id)
			return byID[id], err
		})
		return err
	})
	return found, err
}

// carryOut refuses again what was refused, brings holds into force again, and keeps in mind what is missing. It
// returns what is new.
func (l *Losses) carryOut(
	ctx context.Context, tx pgx.Tx, said *losses.Said, lost []losses.Loss,
) (done []change, err error) {
	note := func(text, kind string, id wire.ID, area wire.Area) {
		done = append(done, change{text: text, id: id, kind: kind, area: area})
	}
	for _, each := range said.Refused() {
		kind, err := l.Requests.refuse(ctx, tx, each)
		if err != nil {
			return nil, err
		}
		if kind != "" {
			note("a refusal from the evidence chain is carried out", string(kind), each.ID, each.Area)
		}
	}
	for _, each := range said.InForce() {
		missing, again, err := l.keep(ctx, tx, each)
		if err != nil {
			return nil, err
		}
		if missing && !l.handled(each.Loss) {
			lost = append(lost, each.Loss)
		}
		if again {
			note("a legal hold from the evidence chain is in force", each.Kind, each.ID, each.Area)
		}
	}
	for _, each := range lost {
		added, err := tx.Exec(ctx, insertLoss, string(each.ID), each.Kind, string(each.Area), each.At)
		if err != nil {
			return nil, err
		}
		if added.RowsAffected() > 0 {
			note("the database lacks what the evidence chain has", each.Kind, each.ID, each.Area)
		}
	}
	return done, nil
}

// keep brings a hold into force again that the database has only as a proposal, and says whether it has. The hold is
// missing if the database does not have it, or if nobody can say who has confirmed it. One that was released since the
// backup stays in force here, because keeping data can be undone: people release it once more.
func (l *Losses) keep(ctx context.Context, tx pgx.Tx, found losses.Hold) (missing, again bool, err error) {
	var state holds.State
	err = tx.QueryRow(ctx, lockAnyHold, string(found.ID)).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, false, nil
	}
	if err != nil || state != holds.Proposed {
		return false, false, err
	}
	confirmed := found.Confirmed
	if confirmed.At.IsZero() {
		return true, false, nil
	}
	if _, err := tx.Exec(ctx, confirmHold, string(found.ID), string(holds.Active), confirmed.At); err != nil {
		return false, false, err
	}
	number := 0
	if err := tx.QueryRow(ctx, nextStep, string(found.ID)).Scan(&number); err != nil {
		return false, false, err
	}
	_, err = tx.Exec(ctx, insertStep, string(found.ID), number, string(holds.Confirmation), string(confirmed.By),
		confirmed.At, nil)
	return false, true, err
}

// counts returns how much the database lacks, by its kind.
func (l *Losses) counts(ctx context.Context) (found []losses.Count, err error) {
	err = l.Database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, countLosses)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, pgx.RowToStructByPos[losses.Count])
		return err
	})
	return found, err
}

// refuse ends a request that has not ended here although the controller has refused it by the evidence chain. It
// returns the kind of the request, or nothing if there is none to end. The refusal is proven already, so it gets no
// second entry; the holders hear of it once more.
func (r *Requests) refuse(ctx context.Context, tx pgx.Tx, refusal losses.Refusal) (requests.Kind, error) {
	request, err := r.lock(ctx, tx, lockOpen, refusal.ID)
	if err != nil || request == nil {
		return "", err
	}
	request.Refuse(refusal.At, refusal.Entry)
	_, err = tx.Exec(ctx, insertDecision, string(request.ID), len(request.Decisions), string(requests.Reject), nil, nil,
		refusal.At)
	if err != nil {
		return "", err
	}
	if err := r.save(ctx, tx, *request); err != nil {
		return "", err
	}
	return request.Kind, r.Journal.Ended(ctx, tx, *request, refusal.Entry)
}
