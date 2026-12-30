// Drafts in the database.

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
)

// The statements about drafts. What can never change is not among what an update writes.
const (
	summaryColumns = "id, entry, area, template, revision, state_hash, created, updated, published"
	draftByID      = "SELECT " + summaryColumns + ", manifest, manifest_hash, suite FROM draft WHERE id = $1"
	// lockDraft keeps out every other change of the draft.
	lockDraft = draftByID + " FOR UPDATE"

	draftsOfEntries = "SELECT " + summaryColumns + ` FROM draft
WHERE entry = ANY ($1::text[]) AND id > $2::text COLLATE "C" ORDER BY id LIMIT $3`

	saveDraft = "INSERT INTO draft (" + summaryColumns + `, manifest, manifest_hash, suite)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (id) DO UPDATE SET revision = excluded.revision, state_hash = excluded.state_hash,
  updated = excluded.updated, published = excluded.published, manifest = excluded.manifest,
  manifest_hash = excluded.manifest_hash, suite = excluded.suite`

	deleteDraft = "DELETE FROM draft WHERE id = $1"
)

// summaryOf reads a draft without its content from a row that can have more columns.
func summaryOf(row pgx.CollectableRow, more ...any) (drafts.Summary, error) {
	var found drafts.Summary
	var created, updated time.Time
	err := row.Scan(append([]any{
		&found.ID, &found.Entry, &found.Area, &found.Template, &found.Revision, &found.StateHash,
		&created, &updated, &found.Published,
	}, more...)...)
	found.Created, found.Updated = wire.At(created), wire.At(updated)
	return found, err
}

// draftOf reads a draft from its row.
func draftOf(row pgx.CollectableRow) (drafts.Draft, error) {
	var found drafts.Draft
	var manifest, suite []byte
	summary, err := summaryOf(row, &manifest, &found.ManifestHash, &suite)
	if err != nil {
		return drafts.Draft{}, err
	}
	found.Summary, found.Manifest = summary, manifest
	if err := json.Unmarshal(suite, &found.Suite); err != nil {
		return drafts.Draft{}, fmt.Errorf("test set of draft %s: %w", found.ID, err)
	}
	return found, nil
}

// Draft implements drafts.Records.
func (b *Builder) Draft(ctx context.Context, id wire.ID) (*drafts.Draft, error) {
	var found *drafts.Draft
	err := b.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = one(ctx, tx, draftOf, draftByID, string(id))
		return err
	})
	return found, err
}

// Drafts implements drafts.Records.
func (b *Builder) Drafts(ctx context.Context, of []wire.ID, after wire.ID, limit int) ([]drafts.Summary, error) {
	entries := make([]string, len(of))
	for index, entry := range of {
		entries[index] = string(entry)
	}
	var found []drafts.Summary
	err := b.store.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, draftsOfEntries, entries, string(after), limit)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (drafts.Summary, error) {
			return summaryOf(row)
		})
		return err
	})
	return found, err
}

// Draft implements drafts.Book.
func (b *book) Draft(ctx context.Context, id wire.ID) (*drafts.Draft, error) {
	return one(ctx, b.tx, draftOf, lockDraft, string(id))
}

// SaveDraft implements drafts.Book.
func (b *book) SaveDraft(ctx context.Context, draft drafts.Draft) error {
	suite, err := json.Marshal(draft.Suite)
	if err != nil {
		return fmt.Errorf("test set of draft %s: %w", draft.ID, err)
	}
	_, err = b.tx.Exec(ctx, saveDraft, string(draft.ID), string(draft.Entry), string(draft.Area), draft.Template,
		draft.Revision, string(draft.StateHash), draft.Created.Time, draft.Updated.Time, draft.Published,
		string(draft.Manifest), string(draft.ManifestHash), string(suite))
	return err
}

// DeleteDraft implements drafts.Book.
func (b *book) DeleteDraft(ctx context.Context, id wire.ID) error {
	_, err := b.tx.Exec(ctx, deleteDraft, string(id))
	return err
}
