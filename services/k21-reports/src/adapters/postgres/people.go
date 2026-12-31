// What K21 keeps about people (K21 LLD 2.5). Everything here runs in the transaction in which a request of
// the person is carried out.

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store/once"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/personal"
)

// atOnce bounds a page of what names a person, and what one step takes of each kind.
const atOnce = 200

// The statements about people; $1 is always the person.
const (
	answersFor = "content -> 'owners' @> jsonb_build_array($1::text)"
	withPerson = "FROM incident WHERE (author = $1 OR " + answersFor + ")"
	owesAlone  = "FROM obligation WHERE incident IS NULL AND " + answersFor

	keptAbout = "SELECT EXISTS (SELECT FROM signal WHERE reporter = $1) OR EXISTS (SELECT " + withPerson +
		") OR EXISTS (SELECT " + owesAlone + ")"
	// leftAbout also finds a message that has not been sent yet.
	leftAbout = keptAbout + " OR EXISTS (SELECT FROM outbox WHERE position(convert_to($1, 'UTF8') IN content) > 0)"

	// exportAbout has the contents in the form of the contract.
	exportAbout = `SELECT * FROM (
  SELECT id, 'report', content, incident, true, false, NULL::timestamptz FROM signal WHERE reporter = $1
  UNION ALL SELECT id, 'incident', content || jsonb_build_object('time', content -> 'opened'), '',
    author IS NOT DISTINCT FROM $1, ` + answersFor + `, NULL ` + withPerson + `
  UNION ALL SELECT id, 'obligation',
    content || jsonb_build_object('kind', kind, 'reference', reference, 'state', state), '', false, false, due
    ` + owesAlone + `
) AS named (id, record, content, incident, wrote, owns, due) WHERE id > $2 ORDER BY id LIMIT $3`

	// freeIncidents keeps everybody else out of the incidents that it finds, as Lock does. One that somebody
	// changes now comes with the next step: to wait for it while others are held could be a deadlock.
	freeIncidents = "SELECT id FROM (SELECT id, group_key " + withPerson + ` ORDER BY id LIMIT $2) AS named
WHERE pg_try_advisory_xact_lock(hashtextextended(group_key, 0))`

	eraseReports = `UPDATE signal SET reporter = NULL, content = content - 'description'
WHERE id IN (SELECT id FROM signal WHERE reporter = $1 ORDER BY id LIMIT $2) RETURNING id`
	eraseNotes = `UPDATE incident SET author = NULL, content = content - 'note'
WHERE author = $1 AND id = ANY ($2) RETURNING id`
	eraseOwner = `SET content = jsonb_set(content, '{owners}', (content -> 'owners') - $1::text)
WHERE ` + answersFor
	eraseIncidents   = "UPDATE incident " + eraseOwner + " AND id = ANY ($2) RETURNING id"
	eraseObligations = "UPDATE obligation " + eraseOwner + " AND id IN (SELECT id " + owesAlone +
		" ORDER BY id LIMIT $2 FOR UPDATE SKIP LOCKED) RETURNING id"
)

// People implements datarequests.Kept.
type People struct{}

// Named implements datarequests.Kept.
func (People) Named(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (named bool, err error) {
	err = tx.QueryRow(ctx, keptAbout, string(person)).Scan(&named)
	return named, err
}

// Left implements datarequests.Kept.
func (People) Left(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (left bool, err error) {
	err = tx.QueryRow(ctx, leftAbout, string(person)).Scan(&left)
	return left, err
}

// Export implements datarequests.Kept.
func (People) Export(
	ctx context.Context, tx pgx.Tx, person wire.Pseudonym, after wire.ID,
) (personal.Page, error) {
	found, err := all(ctx, tx, recordOf, exportAbout, string(person), string(after), atOnce+1)
	made := personal.Page{Records: found}
	if len(found) > atOnce {
		made.Records, made.Next = found[:atOnce], found[atOnce-1].ID
	}
	return made, err
}

// recordOf reads what names a person from its row. A note of somebody else is not theirs.
func recordOf(row pgx.CollectableRow) (personal.Record, error) {
	var found personal.Record
	var id, incident string
	var content []byte
	var wrote, owns bool
	var due *time.Time
	if err := row.Scan(&id, &found.What, &content, &incident, &wrote, &owns, &due); err != nil {
		return found, err
	}
	if err := json.Unmarshal(content, &found); err != nil {
		return found, fmt.Errorf("%s %s: %w", found.What, id, err)
	}
	found.ID, found.Incident, found.Owner = wire.ID(id), wire.ID(incident), owns
	if !wrote {
		found.Note = ""
	}
	if due != nil {
		found.Due = wire.At(*due)
	}
	return found, nil
}

// Erase implements datarequests.Kept.
func (People) Erase(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (personal.Erased, error) {
	var made personal.Erased
	free, err := all(ctx, tx, pgx.RowTo[string], freeIncidents, string(person), atOnce)
	if err != nil {
		return made, err
	}
	for _, each := range []struct {
		taken     *[]wire.ID
		statement string
		which     any
	}{
		{&made.Reports, eraseReports, atOnce}, {&made.Obligations, eraseObligations, atOnce},
		{&made.Notes, eraseNotes, free}, {&made.Incidents, eraseIncidents, free},
	} {
		if *each.taken, err = all(ctx, tx, pgx.RowTo[wire.ID], each.statement, string(person), each.which); err != nil {
			return made, err
		}
	}
	made.Answers, err = once.Erase(ctx, tx, person)
	return made, err
}
