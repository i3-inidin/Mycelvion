// What ends without a decision: a declaration that somebody takes back, and attempts and referrals whose
// time is over (K11 LLD 3.4 and 3.5). At last everything is deleted that nobody needs any more (6.2).

package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
)

const (
	withdraw = "UPDATE declaration SET state = 'withdrawn' WHERE id = $1 AND round = $2 AND state = $3"
	// lockReferral finds the referral of a declaration while it can still lead to an action token.
	lockReferral = selectReferral + `WHERE id = nullif($1, '')::uuid AND state IN ('pending', 'confirmed')
  AND NOT used FOR UPDATE`
	waitedFor = `SELECT EXISTS (SELECT FROM declaration
  WHERE referral = $1 AND state IN ('referred', 'confirmed'))`

	// overdueAttempts finds the attempts that nobody can use any more. What is being decided or executed ends
	// in another way.
	overdueAttempts = `SELECT plan::text, step, number FROM attempt a
WHERE ending IS NULL AND expires <= $1 AND NOT EXISTS (SELECT FROM declaration d
  WHERE (d.plan, d.step, d.number) = (a.plan, a.step, a.number)
    AND (d.state = 'executed' OR d.state = 'open' AND d.until > $1))
ORDER BY expires LIMIT $2 FOR UPDATE SKIP LOCKED`
	newestOfAttempt = selectDeclaration + `WHERE plan = $1 AND step = $2 AND number = $3
ORDER BY created DESC LIMIT 1`

	overdueReferrals = selectReferral + `WHERE state IN ('pending', 'confirmed') AND NOT used AND expires <= $1
ORDER BY expires LIMIT $2 FOR UPDATE SKIP LOCKED`
	expireReferral = "UPDATE referral SET state = 'expired' WHERE id = $1"
	expireWaiting  = `UPDATE declaration SET state = 'expired'
WHERE referral = $1 AND state IN ('referred', 'confirmed')`

	// The attempt of an old declaration has ended, and somebody knows how.
	oldDeclarations = `DELETE FROM declaration WHERE id IN (
  SELECT d.id FROM declaration d JOIN attempt a USING (plan, step, number)
  WHERE d.created < $1 AND a.ending->>'result' <> 'unresolved'
  ORDER BY d.created LIMIT $2 FOR UPDATE OF d SKIP LOCKED)`
	oldAttempts = `DELETE FROM attempt WHERE (plan, step, number) IN (
  SELECT plan, step, number FROM attempt a WHERE ending IS NOT NULL AND expires < $1 AND NOT EXISTS (
    SELECT FROM declaration d WHERE (d.plan, d.step, d.number) = (a.plan, a.step, a.number))
  ORDER BY expires LIMIT $2 FOR UPDATE SKIP LOCKED)`
	oldReferrals = `DELETE FROM referral WHERE id IN (
  SELECT id FROM referral r WHERE expires < $1 AND NOT EXISTS (
    SELECT FROM declaration d WHERE d.referral = r.id)
  ORDER BY expires LIMIT $2 FOR UPDATE SKIP LOCKED)`
)

const (
	// atOnce is how many rows end or go in one transaction.
	atOnce = 200
	// retention is how long everything stays. The evidence chain keeps what has happened.
	retention = 30 * 24 * time.Hour
)

// Withdraw implements declaration.Records.
func (r *Records) Withdraw(ctx context.Context, left declaration.Declaration) error {
	return r.database.Write(ctx, func(tx pgx.Tx) error {
		at := left.Attempt
		if _, err := tx.Exec(ctx, lockAttempt, string(at.Plan), at.Step, at.Number); err != nil {
			return err
		}
		asked, err := findReferrals(ctx, tx, lockReferral, string(left.Decision.Referral))
		if err != nil {
			return err
		}
		if err := changed(tx.Exec(ctx, withdraw, string(left.ID), left.Round, string(left.State))); err != nil {
			return err
		}
		for _, each := range asked {
			var wanted bool
			if err := tx.QueryRow(ctx, waitedFor, string(each.ID)).Scan(&wanted); err != nil || wanted {
				return err
			}
			if err := r.lapse(ctx, tx, each); err != nil {
				return err
			}
		}
		return nil
	})
}

// Expire ends the attempts and the referrals whose time is over. Several instances can do it at once.
func (r *Records) Expire(ctx context.Context) error {
	return errors.Join(r.repeat(ctx, r.expireAttempts), r.repeat(ctx, r.expireReferrals))
}

// Clean deletes what has ended long ago.
func (r *Records) Clean(ctx context.Context) error {
	for _, statement := range []string{oldDeclarations, oldAttempts, oldReferrals} {
		err := r.repeat(ctx, func(ctx context.Context, tx pgx.Tx) (int64, error) {
			deleted, err := tx.Exec(ctx, statement, r.Now().Add(-retention), atOnce)
			return deleted.RowsAffected(), err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// repeat takes a step in transactions of its own until it finds fewer rows than it could.
func (r *Records) repeat(ctx context.Context, step func(ctx context.Context, tx pgx.Tx) (int64, error)) error {
	for {
		var done int64
		err := r.database.Write(ctx, func(tx pgx.Tx) (err error) {
			done, err = step(ctx, tx)
			return err
		})
		if err != nil || done < atOnce {
			return err
		}
	}
}

// expireAttempts ends attempts whose step token is over. A second attempt can follow them.
func (r *Records) expireAttempts(ctx context.Context, tx pgx.Tx) (int64, error) {
	rows, err := tx.Query(ctx, overdueAttempts, r.Now(), atOnce)
	if err != nil {
		return 0, err
	}
	over, err := pgx.CollectRows(rows, pgx.RowToStructByPos[declaration.Attempt])
	if err != nil {
		return 0, err
	}
	for _, at := range over {
		acted, err := firstMayHaveActed(ctx, tx, at)
		if err != nil {
			return 0, err
		}
		ended := declaration.End{Result: declaration.Failed, Reason: declaration.TokenExpired}.After(acted)
		last, err := one(ctx, tx, newestOfAttempt, string(at.Plan), at.Step, at.Number)
		if err != nil {
			return 0, err
		}
		if err := endAttempt(ctx, tx, at, ended); err != nil {
			return 0, err
		}
		if err := r.journal.Ended(ctx, tx, last.Declaration, ended); err != nil {
			return 0, err
		}
	}
	return int64(len(over)), nil
}

// expireReferrals ends referrals that nobody has decided in time, and confirmations that nobody has used.
func (r *Records) expireReferrals(ctx context.Context, tx pgx.Tx) (int64, error) {
	over, err := findReferrals(ctx, tx, overdueReferrals, r.Now(), atOnce)
	if err != nil {
		return 0, err
	}
	for _, each := range over {
		if err := r.lapse(ctx, tx, each); err != nil {
			return 0, err
		}
	}
	return int64(len(over)), nil
}

// lapse ends a referral together with the declarations that still wait for it.
func (r *Records) lapse(ctx context.Context, tx pgx.Tx, about referral.Referral) error {
	for _, statement := range []string{expireReferral, expireWaiting} {
		if _, err := tx.Exec(ctx, statement, string(about.ID)); err != nil {
			return err
		}
	}
	decided := about.State != referral.Pending
	about.State = referral.Expired
	if err := r.journal.Changed(ctx, tx, about); err != nil || decided {
		return err
	}
	return r.journal.Undecided(ctx, tx, about)
}
