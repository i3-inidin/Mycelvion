// Obligations in the database.

package postgres

import (
	"context"
	"encoding/json/v2"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/obligations"
)

// The statements about obligations.
const (
	dropLater     = "DELETE FROM obligation WHERE kind = $1 AND reference = $2 AND state = 'open' AND due > $3"
	oweObligation = `INSERT INTO obligation (id, kind, reference, incident, content, state, due)
VALUES ($1, $2, $3, nullif($4, ''), $5, 'open', $6) ON CONFLICT (kind, reference) WHERE state = 'open' DO NOTHING`
	meetObligation = "UPDATE obligation SET state = 'met' WHERE kind = $1 AND reference = $2 AND state = 'open'"
	missObligation = "UPDATE obligation SET state = 'missed' WHERE id = $1 AND state = 'open'"

	obligationParts = `SELECT o.id, o.kind, o.reference, o.state, o.due, coalesce(i.content, o.content)
FROM obligation o LEFT JOIN incident i ON i.id = o.incident`
	oneObligation   = obligationParts + " WHERE o.id = $1"
	listObligations = obligationParts + ` WHERE o.state = $1
  AND coalesce(i.content ->> 'area', o.content ->> 'area', $2) = $2
  AND (o.due, o.id) > ($3::timestamptz, $4::text) ORDER BY o.due, o.id LIMIT $5`

	openAbout = "SELECT id FROM incident WHERE content ->> 'agent' = $1 AND state <> 'closed' ORDER BY id"
)

// whose is what an obligation says itself when it follows from no incident, in the form of an incident.
type whose struct {
	Area   wire.Area        `json:"area,omitzero"`
	Owners []wire.Pseudonym `json:"owners"`
}

// Owe implements desk.Debts. An obligation with an earlier day takes the place of the one before. The work
// planned for that one stays and will find nothing: to move it could wait for an instance that waits for
// this change.
func (l *ledger) Owe(ctx context.Context, owed obligations.Obligation) error {
	kind, due := string(owed.Kind), owed.Due.Time
	if _, err := l.tx.Exec(ctx, dropLater, kind, owed.Reference, due); err != nil {
		return err
	}
	var content []byte
	if owed.Incident == "" {
		var err error
		if content, err = json.Marshal(whose{owed.Area, owed.Owners}); err != nil {
			return err
		}
	}
	made, err := l.tx.Exec(ctx, oweObligation, string(owed.ID), kind, owed.Reference, string(owed.Incident),
		content, due)
	if err != nil || made.RowsAffected() == 0 {
		return err
	}
	return l.Plan(ctx, desk.Remind, owed.ID, due)
}

// Meet implements desk.Debts.
func (l *ledger) Meet(ctx context.Context, kind obligations.Kind, reference string) error {
	_, err := l.tx.Exec(ctx, meetObligation, string(kind), reference)
	return err
}

// Miss implements desk.Debts.
func (l *ledger) Miss(ctx context.Context, id wire.ID) (bool, error) {
	done, err := l.tx.Exec(ctx, missObligation, string(id))
	return done.RowsAffected() == 1, err
}

// Obligation implements desk.Debts.
func (l *ledger) Obligation(ctx context.Context, id wire.ID) (*obligations.Obligation, error) {
	return one(ctx, l.tx, obligationOf, oneObligation, string(id))
}

// OpenAbout implements desk.Debts.
func (l *ledger) OpenAbout(ctx context.Context, agent wire.Pseudonym) ([]wire.ID, error) {
	return all(ctx, l.tx, pgx.RowTo[wire.ID], openAbout, string(agent))
}

// Obligations implements desk.Records.
func (r *Records) Obligations(ctx context.Context, page desk.Page) ([]obligations.Obligation, error) {
	var found []obligations.Obligation
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = all(ctx, tx, obligationOf, listObligations, string(page.State), string(page.Area), page.Due,
			string(page.After), page.Limit)
		return err
	})
	return found, err
}

// obligationOf reads an obligation with what its incident says, or what it says itself.
func obligationOf(row pgx.CollectableRow) (obligations.Obligation, error) {
	var found obligations.Obligation
	var due time.Time
	var content []byte
	if err := row.Scan(&found.ID, &found.Kind, &found.Reference, &found.State, &due, &content); err != nil {
		return found, err
	}
	var about incidents.Incident
	if err := json.Unmarshal(content, &about); err != nil {
		return found, err
	}
	found.Due, found.Incident = wire.At(due), about.ID
	found.Agent, found.Tool, found.Area, found.Owners = about.Agent, about.Tool, about.Area, about.Owners
	return found, nil
}
