// The comparison of the database with the entries of K17 in the evidence chain (K17 LLD 3.6). It carries out again
// what can be, and keeps in mind what the database lacks.

package postgres

import (
	"context"
	"errors"
	"log/slog"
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
	lockComparison = lastComparison + " FOR UPDATE"
	// saveComparison moves the time on. Another instance can have been later; a time that has not come yet is wrong.
	saveComparison = `UPDATE chain_comparison SET until = $1
WHERE until IS NULL OR until < $1 OR until > $1::timestamptz + interval '1 minute'`

	// unknown returns those of some requests and legal holds that the database neither has nor counts as lost.
	unknown = `SELECT asked.id FROM unnest($1::text[]) AS asked(id)
WHERE NOT EXISTS (SELECT FROM data_request WHERE data_request.id = asked.id::uuid)
  AND NOT EXISTS (SELECT FROM legal_hold WHERE legal_hold.id = asked.id::uuid)
  AND NOT EXISTS (SELECT FROM loss WHERE loss.id = asked.id::uuid)
ORDER BY asked.id`
	// openings waits for everybody who is writing a request or a legal hold: its entry is in the chain before the
	// record is kept.
	openings = "LOCK TABLE data_request, legal_hold IN SHARE MODE"

	// insertLoss does nothing for a loss that is known. A hold that was only a proposal until now has become more.
	insertLoss = `INSERT INTO loss (id, kind, area, found) VALUES ($1, $2, $3, $4) ON CONFLICT (id) DO UPDATE
SET kind = EXCLUDED.kind, found = EXCLUDED.found, handled = false WHERE loss.kind <> EXCLUDED.kind`

	// lockOpen and lockAnyHold wait for a decision that is on its way.
	lockOpen    = "SELECT id FROM data_request WHERE id = $1 AND ended IS NULL FOR UPDATE"
	lockAnyHold = "SELECT state FROM legal_hold WHERE id = $1 FOR UPDATE"
	confirmHold = "UPDATE legal_hold SET state = $2, since = $3 WHERE id = $1"
	nextStep    = "SELECT count(*) + 1 FROM legal_hold_step WHERE hold = $1"
)

// errReplaced ends a comparison whose database can lack by now what it had at the beginning. The next one reads from
// its time on.
var errReplaced = errors.New("the database was put back or is in another place since the beginning of the comparison")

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
	// Handled is the time until which people have dealt with what K17 has found missing; zero if nobody has said so.
	Handled time.Time
	Log     *slog.Logger

	// isSettled says that Handled has taken effect since the start. Only Compare uses it, one round at a time.
	isSettled bool
	// reported are the refused erasures that the log has since the start. Only Compare uses it as well.
	reported map[wire.ID]bool
}

// look is one comparison: when it began, what the database said then, and what the evidence chain has.
type look struct {
	began  time.Time
	before compared
	said   *losses.Said
	// lost are the requests and the proposed holds that the database lacks, and refused the refused erasures.
	lost, refused []losses.Loss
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
	counts, err := l.counts(ctx, false)
	return losses.Notice(counts), errors.Join(failure, err)
}

// compare reads what K17 has written since the last comparison began, and brings the database in line with it in one
// transaction. Until then everything waits that asks Comparison.
func (l *Losses) compare(ctx context.Context) (err error) {
	// The administrator names a time with milliseconds.
	this := look{began: wire.At(l.Now()).Time}
	err = l.Database.Read(ctx, func(tx pgx.Tx) (err error) {
		this.before, err = readCompared(ctx, tx, lastComparison)
		return err
	})
	if err != nil {
		return err
	}
	if this.said, err = l.Chain.Said(ctx, losses.Since(this.before.until, this.began)); err != nil {
		return err
	}
	over := this.began.Add(-l.Keep)
	if this.lost, err = l.lost(ctx, append(this.said.Opened(over), this.said.Proposed()...)); err != nil {
		return err
	}
	if this.refused, err = l.lacking(ctx, this.said.RefusedErasures(over)); err != nil {
		return err
	}
	var done []change
	err = l.Database.Write(ctx, func(tx pgx.Tx) (err error) {
		done, err = l.catchUp(ctx, tx, this)
		return err
	})
	if err != nil {
		return err
	}
	l.report(done, this.refused)
	l.Comparison.finished(compared{until: &this.began, place: this.before.place})
	return l.remind(ctx)
}

// report says in the log what a comparison has done and found. A refused erasure that the database lacks is no loss,
// because nothing is left to do for it. But nothing keeps anybody from erasing that person now, so the log has it once.
func (l *Losses) report(done []change, refused []losses.Loss) {
	for _, each := range done {
		l.Log.Warn(each.text, "id", each.id, "kind", each.kind, "area", each.area)
	}
	if l.reported == nil {
		l.reported = map[wire.ID]bool{}
	}
	for _, each := range refused {
		if !l.reported[each.ID] {
			l.reported[each.ID] = true
			l.Log.Warn("the evidence chain has a refused erasure that the database lacks", "id", each.ID,
				"kind", each.Kind, "area", each.Area)
		}
	}
}

// catchUp brings the database in line with the evidence chain. The entries were read after the first look at the
// database, so a server that has taken over since then can lack something that nobody has compared.
func (l *Losses) catchUp(ctx context.Context, tx pgx.Tx, this look) ([]change, error) {
	now, err := readCompared(ctx, tx, lockComparison)
	if err != nil {
		return nil, err
	}
	if now.canLack(this.before) {
		return nil, errReplaced
	}
	if err := l.settle(ctx, tx); err != nil {
		return nil, err
	}
	done, err := l.carryOut(ctx, tx, this)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, saveComparison, this.began)
	return done, err
}

// lost returns those of the opened requests and proposed holds that the database lacks. One whose opening is not kept
// yet is not lost, so it looks a second time when everybody who was writing one has finished.
func (l *Losses) lost(ctx context.Context, opened []losses.Loss) ([]losses.Loss, error) {
	found, err := l.lacking(ctx, opened)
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
	return l.lacking(ctx, found)
}

// lacking returns those that the database neither has nor counts as lost.
func (l *Losses) lacking(ctx context.Context, opened []losses.Loss) (found []losses.Loss, err error) {
	byID, ids := map[wire.ID]losses.Loss{}, make([]wire.ID, len(opened))
	for index, each := range opened {
		byID[each.ID], ids[index] = each, each.ID
	}
	err = l.Database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, unknown, texts(ids))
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
func (l *Losses) carryOut(ctx context.Context, tx pgx.Tx, this look) (done []change, err error) {
	lost := this.lost
	note := func(text, kind string, id wire.ID, area wire.Area) {
		done = append(done, change{text: text, id: id, kind: kind, area: area})
	}
	for _, each := range this.said.Refused() {
		kind, err := l.Requests.refuse(ctx, tx, each)
		if err != nil {
			return nil, err
		}
		if kind != "" {
			note("a refusal from the evidence chain is carried out", string(kind), each.ID, each.Area)
		}
	}
	for _, each := range this.said.InForce() {
		missing, again, err := l.keep(ctx, tx, each)
		if err != nil {
			return nil, err
		}
		if missing {
			lost = append(lost, each.Loss)
		}
		if again {
			note("a legal hold from the evidence chain is in force", each.Kind, each.ID, each.Area)
		}
	}
	for _, each := range lost {
		added, err := tx.Exec(ctx, insertLoss, string(each.ID), each.Kind, string(each.Area), this.began)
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
