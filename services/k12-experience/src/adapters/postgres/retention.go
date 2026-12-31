// What has to go because its time is over (K12 LLD 3.6).

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/runs"
)

const (
	expiredHolders = `SELECT area, year, hash, pseudonym FROM holder WHERE EXISTS (
  SELECT FROM record WHERE record.area = holder.area AND record.year = holder.year AND principal = hash
    AND recorded < $1) ORDER BY area, year, hash`
	expiredRecords = `SELECT id::text FROM record
WHERE area = $1 AND year = $2 AND principal = $3 AND recorded < $4 ORDER BY record.id LIMIT 1000`
	expiredNumbers = `SELECT id::text FROM record
WHERE principal IS NULL AND recorded < $1 ORDER BY record.id LIMIT 1000`
	deleteRecords = "DELETE FROM record WHERE id = ANY ($1::text[]::uuid[])"

	// Nobody is recorded in a year that is over, so what is not used there will not be used again.
	deleteHolders = `DELETE FROM holder WHERE year <= $1 AND NOT EXISTS (
  SELECT FROM record WHERE record.area = holder.area AND record.year = holder.year AND principal = hash)`
	deleteHashKeys = `DELETE FROM hash_key WHERE year <= $1 AND NOT EXISTS (
  SELECT FROM holder WHERE holder.area = hash_key.area AND holder.year = hash_key.year)`

	// hear changes nothing when K02 has said something newer, or when the person has no personal store.
	hear = `INSERT INTO personal.heard AS known (person, said)
SELECT person, $2::timestamptz FROM personal.store WHERE person = $1
ON CONFLICT (person) DO UPDATE SET said = EXCLUDED.said WHERE known.said <= EXCLUDED.said`
	addLeaver = `INSERT INTO personal.leaver (person, since, process) VALUES ($1, $2, $3::uuid)
ON CONFLICT (person) DO UPDATE SET since = EXCLUDED.since`
	deleteLeaver = "DELETE FROM personal.leaver WHERE person = $1"
	dropLeaver   = "DELETE FROM personal.leaver WHERE person = $1 AND since = $2"
	findLeavers  = "SELECT person, since, process::text FROM personal.leaver WHERE since < $1 ORDER BY person"
)

// Leaver is somebody who has left, as far as K12 has heard, and whose personal store ends. The process
// stands for that in the evidence chain and in K18.
type Leaver struct {
	Person  wire.Pseudonym
	Since   time.Time
	Process wire.ID
}

// ExpiredHolders returns the people and services with run records from before a time.
func (s *Store) ExpiredHolders(ctx context.Context, before time.Time) (found []runs.Holder, err error) {
	err = s.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, expiredHolders, before)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (holder runs.Holder, err error) {
			return holder, row.Scan(
				&holder.Period.Area, &holder.Period.Year, (*[]byte)(&holder.Hash), &holder.Pseudonym)
		})
		return err
	})
	return found, err
}

// Expired returns run records of somebody from before a time, at most as many as go in one step.
func (s *Store) Expired(
	ctx context.Context, period people.Period, hash people.Hash, before time.Time,
) ([]wire.ID, error) {
	return s.ids(ctx, expiredRecords, string(period.Area), period.Year, []byte(hash), before)
}

// ExpiredNumbers returns run records from before a time that belong to nobody any more.
func (s *Store) ExpiredNumbers(ctx context.Context, before time.Time) ([]wire.ID, error) {
	return s.ids(ctx, expiredNumbers, before)
}

// DeleteRecords deletes run records with their feedback.
func (s *Store) DeleteRecords(ctx context.Context, records []wire.ID) error {
	_, err := s.changes(ctx, deleteRecords, texts(records))
	return err
}

// Tidy deletes the pseudonyms and the hash keys that no run record needs any more, up to the year of a
// time. That year must be over.
func (s *Store) Tidy(ctx context.Context, before time.Time) error {
	return s.database.Write(ctx, func(tx pgx.Tx) error {
		for _, statement := range []string{deleteHolders, deleteHashKeys} {
			if _, err := tx.Exec(ctx, statement, before.UTC().Year()); err != nil {
				return err
			}
		}
		return nil
	})
}

// Leave notes that a person has left at a time, if they have a personal store and K02 has said nothing
// newer about them.
func (s *Store) Leave(ctx context.Context, person wire.Pseudonym, at time.Time) error {
	return s.heard(ctx, person, at, addLeaver, string(person), at, string(wire.NewID()))
}

// Return forgets that a person has left, unless K02 has said something newer about them than that they
// were there at a time.
func (s *Store) Return(ctx context.Context, person wire.Pseudonym, at time.Time) error {
	return s.heard(ctx, person, at, deleteLeaver, string(person))
}

// heard carries out a statement about a person if what K02 has said is not older than what is known.
func (s *Store) heard(
	ctx context.Context, person wire.Pseudonym, at time.Time, statement string, arguments ...any,
) error {
	return s.database.Write(ctx, func(tx pgx.Tx) error {
		news, err := tx.Exec(ctx, hear, string(person), at)
		if err != nil || news.RowsAffected() == 0 {
			return err
		}
		_, err = tx.Exec(ctx, statement, arguments...)
		return err
	})
}

// Drop forgets a note that was wrong. One that K02 has renewed since it was read stays.
func (s *Store) Drop(ctx context.Context, wrong Leaver) error {
	_, err := s.changes(ctx, dropLeaver, string(wrong.Person), wrong.Since)
	return err
}

// Leavers returns the people who have left before a time and still have a personal store.
func (s *Store) Leavers(ctx context.Context, before time.Time) (found []Leaver, err error) {
	err = s.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, findLeavers, before)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Leaver])
		return err
	})
	return found, err
}

// DeletePersonal deletes the personal store of a person.
func (s *Store) DeletePersonal(ctx context.Context, person wire.Pseudonym) error {
	_, err := s.changes(ctx, forgetStore, string(person))
	return err
}
