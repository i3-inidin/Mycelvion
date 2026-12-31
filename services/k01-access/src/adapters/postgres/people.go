// What K01 keeps about people (K01 LLD 5.2). Everything here runs in the transaction in which a request of
// the person is carried out.

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/personal"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// atOnce bounds a page of what K01 has about a person.
const atOnce = 200

// The statements about people; $1 is always the person.
const (
	namesPerson = "SELECT EXISTS (SELECT FROM session WHERE person = $1)"
	exportOf    = `SELECT id, signed_in, area, areas, used, ends FROM session
WHERE person = $1 AND id > $2 ORDER BY id LIMIT $3`
	endSessionsOf = "DELETE FROM session WHERE person = $1 RETURNING id, run, ends"
)

// People implements datarequests.Kept.
type People struct{ sessions *Sessions }

// NewPeople returns what the unit keeps about people. A session that goes with its person ends as every
// other one does.
func NewPeople(sessions *Sessions) *People {
	return &People{sessions: sessions}
}

// Named implements datarequests.Kept.
func (*People) Named(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (named bool, err error) {
	err = tx.QueryRow(ctx, namesPerson, string(person)).Scan(&named)
	return named, err
}

// Export implements datarequests.Kept.
func (*People) Export(
	ctx context.Context, tx pgx.Tx, person wire.Pseudonym, after wire.ID,
) (personal.Page, error) {
	rows, err := tx.Query(ctx, exportOf, string(person), string(after), atOnce+1)
	if err != nil {
		return personal.Page{}, err
	}
	found, err := pgx.CollectRows(rows, sessionRecord)
	made := personal.Page{Records: found}
	if len(found) > atOnce {
		made.Records, made.Next = found[:atOnce], found[atOnce-1].ID
	}
	return made, err
}

// sessionRecord reads what the person may know about a session. Neither the hash of the cookie nor the
// id_token is among it.
func sessionRecord(row pgx.CollectableRow) (personal.Record, error) {
	found := personal.Record{What: personal.Session}
	var signedIn, used, ends time.Time
	err := row.Scan(&found.ID, &signedIn, &found.Area, &found.Areas, &used, &ends)
	found.Time, found.Used, found.Until = wire.At(signedIn), wire.At(used), wire.At(ends)
	return found, err
}

// Erase implements datarequests.Kept.
func (p *People) Erase(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (bool, error) {
	ended, err := p.sessions.endIn(ctx, tx, session.Ended, endSessionsOf, string(person))
	return ended > 0, err
}
