// The step tokens that were used, for all instances together (K10 LLD 3.3).

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	useToken = "INSERT INTO step_token (id, expires) VALUES ($1, $2) ON CONFLICT DO NOTHING"
	// Nobody asks for a token that has expired, because it is refused before. The hour is for clocks
	// that differ. Every use removes a few.
	forgetTokens = `DELETE FROM step_token WHERE ctid = ANY (ARRAY(SELECT ctid FROM step_token
		WHERE expires < now() - interval '1 hour' LIMIT 10 FOR UPDATE SKIP LOCKED))`
)

// StepTokens implements steps.Tokens.
type StepTokens struct{ Database *store.Store }

// Use keeps the token. Of several uses at the same time the database lets one be the first.
func (s StepTokens) Use(ctx context.Context, id wire.ID, expires time.Time) (first bool, err error) {
	err = s.Database.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, forgetTokens); err != nil {
			return err
		}
		added, err := tx.Exec(ctx, useToken, string(id), expires)
		first = added.RowsAffected() == 1
		return err
	})
	return first && err == nil, err
}
