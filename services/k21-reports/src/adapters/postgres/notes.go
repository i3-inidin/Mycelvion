// What the journal notes when an entry or an event has arrived.

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
)

// The statements for the notes.
const (
	noteProof = `INSERT INTO proof (incident, reference) VALUES ($1, $2)
ON CONFLICT (incident) DO UPDATE SET reference = excluded.reference
WHERE (proof.reference ->> 'sequence')::bigint < (excluded.reference ->> 'sequence')::bigint`
	noteTold = `UPDATE consequence SET content = content || $2::jsonb WHERE id = $1 AND state = 'requested'`
)

// Notes implements journal.Notes.
type Notes struct{}

// Proven implements journal.Notes. An entry that waited does not take the place of a later one.
func (Notes) Proven(ctx context.Context, tx pgx.Tx, incident wire.ID, reference wire.EvidenceRef) error {
	content, err := json.Marshal(reference)
	if err != nil {
		return fmt.Errorf("proof of incident %s: %w", incident, err)
	}
	_, err = tx.Exec(ctx, noteProof, string(incident), content)
	return err
}

// Told implements journal.Notes: a notification is done when its event is with the event transport.
func (Notes) Told(ctx context.Context, tx pgx.Tx, notification wire.ID) error {
	content, err := json.Marshal(map[string]any{"state": incidents.Done, "changed": wire.At(time.Now())})
	if err != nil {
		return fmt.Errorf("notification %s: %w", notification, err)
	}
	_, err = tx.Exec(ctx, noteTold, string(notification), content)
	return err
}
