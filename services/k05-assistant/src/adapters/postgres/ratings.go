// Answers that somebody rates (K05 LLD 4).

package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/rating"
)

const selectRated = `SELECT turn.run::text, turn.preferences::text[]
FROM turn JOIN conversation ON conversation.id = turn.conversation
WHERE turn.answer = $1 AND conversation.person = $2 AND conversation.area = $3 AND conversation.closed IS NULL`

// Rated returns an answer in an open conversation of its owner, or conversations.ErrUnknown.
func (s *Store) Rated(
	ctx context.Context, owner conversations.Owner, answer wire.ID,
) (rating.Rated, error) {
	var found rating.Rated
	err := s.database.Read(ctx, func(tx pgx.Tx) error {
		var preferences []string
		row := tx.QueryRow(ctx, selectRated, string(answer), string(owner.Person), string(owner.Area))
		err := row.Scan(&found.Run, &preferences)
		if errors.Is(err, pgx.ErrNoRows) {
			return conversations.ErrUnknown
		}
		found.Preferences = identifiers(preferences)
		return err
	})
	return found, err
}

// Announce tells other components that an answer was rated, and how.
func (s *Store) Announce(ctx context.Context, given rating.Rating) error {
	return s.database.Write(ctx, func(tx pgx.Tx) error { return s.announcer.Rated(ctx, tx, given) })
}
