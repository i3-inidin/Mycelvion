// What becomes of the data of a person on their request (K12 LLD 3.6). Everything here runs in the
// transaction in which the request is carried out.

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
	allPeriods = "SELECT area, year FROM hash_key"
	// ofPerson finds the records of a person, whose hashes come as three lists.
	ofPerson = "(area, year, principal) IN (SELECT * FROM unnest($1::text[], $2::integer[], $3::bytea[]))"

	recordsOf = "SELECT id::text FROM record WHERE " + ofPerson + " ORDER BY record.id LIMIT $4 FOR UPDATE"
	storesOf  = "SELECT wrapped FROM personal.store WHERE person = $1 FOR UPDATE"

	forgetStore   = "DELETE FROM personal.store WHERE person = $1"
	forgetRatings = "DELETE FROM feedback WHERE record = ANY ($1::text[]::uuid[]) AND NOT latest"
	clearRatings  = `UPDATE feedback SET given = date_trunc('day', given, 'UTC'), answer = NULL, correction = NULL,
  entries_used = '{}', request = NULL, content = NULL, evidence = '' WHERE record = ANY ($1::text[]::uuid[])`
	// clearRecords leaves the day, the task, the end and what kinds of parts there were, for the reports.
	// The identifier changes, because the old one has the time in it.
	clearRecords = `UPDATE record SET id = gen_random_uuid(), recorded = date_trunc('day', recorded, 'UTC'),
  tool_versions = NULL, objects = '{}', entries_used = '{}', principal = NULL, agent = '', run = NULL,
  request = NULL, content = NULL, evidence = '', parts = (
    SELECT coalesce(jsonb_agg(part - '{ref,object,evidence}'::text[] ORDER BY place), '[]')
    FROM jsonb_array_elements(parts) WITH ORDINALITY AS each (part, place))
WHERE id = ANY ($1::text[]::uuid[])`
	forgetHashes = `DELETE FROM holder
WHERE (area, year, hash) IN (SELECT * FROM unnest($1::text[], $2::integer[], $3::bytea[])) AND NOT EXISTS (
  SELECT FROM record WHERE record.area = holder.area AND record.year = holder.year AND principal = hash)`

	exportRecords = `SELECT id::text, recorded, area, sender, agent, run::text, task, route, tool_versions, parts,
  record.entries_used::text[], coalesce(class, ''), coalesce(given, recorded), coalesce(answer::text, ''), correction
FROM record LEFT JOIN feedback ON feedback.record = record.id AND latest
WHERE ` + ofPerson + ` AND ($4 = '' OR id > nullif($4, '')::uuid) ORDER BY record.id LIMIT $5`
	countOwn = "SELECT count(*) FROM personal.entry WHERE person = $1"
)

// Found is what there is about a person.
type Found struct {
	Records []wire.ID
	// Store is the wrapped key of the personal store, which no other store has, or nil when there is none.
	Store []byte
}

// Nothing reports that there is nothing.
func (f Found) Nothing() bool { return len(f.Records) == 0 && f.Store == nil }

// Periods returns the periods in which people have a hash.
func Periods(ctx context.Context, tx pgx.Tx) ([]people.Period, error) {
	rows, err := tx.Query(ctx, allPeriods)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[people.Period])
}

// Find returns what there is about a person, but no more run records than asked for. It stays as it is
// until the transaction ends.
func Find(
	ctx context.Context, tx pgx.Tx, person wire.Pseudonym, known people.Known, most int,
) (found Found, err error) {
	areas, years, hashes := lists(known)
	rows, err := tx.Query(ctx, recordsOf, areas, years, hashes, most)
	if err != nil {
		return found, err
	}
	if found.Records, err = pgx.CollectRows(rows, pgx.RowTo[wire.ID]); err != nil {
		return found, err
	}
	if rows, err = tx.Query(ctx, storesOf, string(person)); err != nil {
		return found, err
	}
	stores, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil || len(stores) == 0 {
		return found, err
	}
	found.Store = stores[0]
	return found, nil
}

// Erase takes what was found of a person: the personal store goes, and what stays of the run records
// leads to nobody.
func Erase(ctx context.Context, tx pgx.Tx, person wire.Pseudonym, known people.Known, found Found) error {
	if _, err := tx.Exec(ctx, forgetStore, string(person)); err != nil {
		return err
	}
	for _, statement := range []string{forgetRatings, clearRatings, clearRecords} {
		if _, err := tx.Exec(ctx, statement, texts(found.Records)); err != nil {
			return err
		}
	}
	areas, years, hashes := lists(known)
	_, err := tx.Exec(ctx, forgetHashes, areas, years, hashes)
	return err
}

// Records returns the run records of a person that follow a given one, the oldest first.
func Records(
	ctx context.Context, tx pgx.Tx, known people.Known, after string, most int,
) ([]runs.Exported, error) {
	areas, years, hashes := lists(known)
	rows, err := tx.Query(ctx, exportRecords, areas, years, hashes, after, most)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, exported)
}

// exported reads a run record for the person.
func exported(row pgx.CollectableRow) (made runs.Exported, err error) {
	var recorded, given time.Time
	var used []string
	var said runs.Given
	err = row.Scan(&made.ID, &recorded, &made.Area, &made.Sender, &made.Agent, &made.Run, &made.Task, &made.Route,
		&made.ToolVersions, &made.Parts, &used, &said.Class, &given, &said.Answer, &made.Words)
	made.Time, said.Time = wire.At(recorded), wire.At(given)
	for _, id := range used {
		made.EntriesUsed = append(made.EntriesUsed, wire.ID(id))
	}
	if said.Class != "" {
		made.Feedback = &said
	}
	return made, err
}

// Entries returns how many entries there are in the personal store of a person.
func Entries(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (number int, err error) {
	err = tx.QueryRow(ctx, countOwn, string(person)).Scan(&number)
	return number, err
}

// lists returns the hashes of a person as the statements take them.
func lists(known people.Known) (areas []string, years []int, hashes [][]byte) {
	areas, years, hashes = []string{}, []int{}, [][]byte{}
	for period, hash := range known {
		areas, years, hashes = append(areas, string(period.Area)), append(years, period.Year), append(hashes, hash)
	}
	return areas, years, hashes
}
