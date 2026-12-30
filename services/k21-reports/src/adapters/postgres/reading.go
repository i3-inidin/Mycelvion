// Incidents for people and for K08, and what people do with them.

package postgres

import (
	"context"
	"encoding/json/v2"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// The statements for reading incidents and for the notes of people.
const (
	listIncidents = incidentParts + ` WHERE coalesce(i.content ->> 'area', $1) = $1
  AND ($2 = '' OR i.id < $2) AND ($3 = '' OR i.state = $3)
  AND ($4 = '' OR i.content ->> 'severity' = $4) AND ($5 = '' OR i.content ->> 'kind' = $5)
  AND ($6 = '' OR i.content ->> 'agent' = $6) AND ($7 = '' OR i.content ->> 'tool' = $7)
ORDER BY i.id DESC LIMIT $8`
	signalsOf  = "SELECT content FROM signal WHERE incident = $1 ORDER BY time DESC, id DESC LIMIT $2"
	noteAuthor = "UPDATE incident SET author = nullif($2, '') WHERE id = $1"
)

// Incidents implements desk.Records.
func (r *Records) Incidents(ctx context.Context, filter desk.Filter) ([]incidents.Incident, error) {
	var found []incidents.Incident
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = all(ctx, tx, incidentOf, listIncidents, string(filter.Area), string(filter.After),
			string(filter.State), string(filter.Severity), string(filter.Kind), string(filter.Agent), filter.Tool,
			filter.Limit)
		return err
	})
	return found, err
}

// Incident implements desk.Records.
func (r *Records) Incident(ctx context.Context, id wire.ID, count int) (*desk.Detail, error) {
	var found *desk.Detail
	err := r.store.Read(ctx, func(tx pgx.Tx) error {
		incident, err := one(ctx, tx, incidentOf, oneIncident, string(id))
		if err != nil || incident == nil {
			return err
		}
		behind, err := all(ctx, tx, signalOf, signalsOf, string(id), count)
		found = &desk.Detail{Incident: *incident, Signals: behind}
		return err
	})
	return found, err
}

// signalOf reads a signal from its row.
func signalOf(row pgx.CollectableRow) (signals.Signal, error) {
	var found signals.Signal
	var content []byte
	if err := row.Scan(&content); err != nil {
		return found, err
	}
	err := json.Unmarshal(content, &found)
	return found, err
}

// Reported implements desk.Book.
func (b *book) Reported(ctx context.Context, incident incidents.Incident) error {
	_, err := b.journal.Prove(ctx, b.tx, incident, incidents.Change{What: incidents.WasReported})
	return err
}

// Handled implements desk.Book. The entry is written last, so that little can go wrong after it.
func (b *book) Handled(
	ctx context.Context, by wire.Pseudonym, incident incidents.Incident, change incidents.Change,
) (incidents.Incident, error) {
	if err := b.Change(ctx, incident, nil); err != nil {
		return incident, err
	}
	if incident.Note == "" {
		by = ""
	}
	if _, err := b.tx.Exec(ctx, noteAuthor, string(incident.ID), string(by)); err != nil {
		return incident, err
	}
	proof, err := b.journal.Prove(ctx, b.tx, incident, change)
	if err != nil {
		return incident, err
	}
	incident.Evidence = &proof
	return incident, nil
}
