// Revalidations in the database.

package postgres

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

const (
	addRevalidation  = "INSERT INTO revalidation (admission, cause) VALUES ($1, $2) ON CONFLICT DO NOTHING"
	saveRevalidation = `UPDATE revalidation SET run = $3, result = $4, reported = $5
WHERE admission = $1 AND cause = $2`
)

// AddRevalidation implements registry.Book.
func (b *book) AddRevalidation(ctx context.Context, admission, incident wire.ID) (bool, error) {
	added, err := b.tx.Exec(ctx, addRevalidation, string(admission), string(incident))
	return added.RowsAffected() == 1, err
}

// SaveRevalidation implements registry.Book.
func (b *book) SaveRevalidation(
	ctx context.Context, admission, incident wire.ID, found registry.Retest,
) error {
	_, err := b.tx.Exec(ctx, saveRevalidation, string(admission), string(incident), string(found.Run),
		found.Result, found.Reported.Time)
	return err
}
