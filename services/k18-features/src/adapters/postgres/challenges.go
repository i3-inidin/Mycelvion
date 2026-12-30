// The activations that people have prepared.

package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

const (
	challengeColumns = `id, feature, areas, phrase, warning_hash, warning, prepared_by, second_person, state,
 expires, refusals, coalesce(reason_hash, ''), reason, jurisdictions`
	oneChallenge      = "SELECT " + challengeColumns + " FROM challenge WHERE id = $1"
	waitingChallenges = "SELECT " + challengeColumns + ` FROM challenge
WHERE feature = $1 AND $2 = ANY (areas) AND state = 'waiting_second' AND expires > now() ORDER BY expires`
	keepChallenge = `INSERT INTO challenge (id, feature, areas, phrase, warning_hash, warning, prepared_by,
 second_person, state, expires, refusals, reason_hash, reason, jurisdictions)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, nullif($12, ''), $13, $14)
ON CONFLICT (id) DO UPDATE SET state = excluded.state, expires = excluded.expires, refusals = excluded.refusals,
 reason_hash = excluded.reason_hash, reason = excluded.reason, jurisdictions = excluded.jurisdictions`
)

// Challenge implements switches.Archive.
func (s *Switches) Challenge(ctx context.Context, id wire.ID) (*switches.Challenge, error) {
	var found *switches.Challenge
	err := s.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = challenge(ctx, tx, id)
		return err
	})
	return found, err
}

// Waiting implements switches.Archive.
func (s *Switches) Waiting(ctx context.Context, feature string, area wire.Area) ([]*switches.Challenge, error) {
	var found []*switches.Challenge
	err := s.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = challenges(ctx, tx, waitingChallenges, feature, string(area))
		return err
	})
	return found, err
}

// Challenge implements switches.Archive inside of a change.
func (b *book) Challenge(ctx context.Context, id wire.ID) (*switches.Challenge, error) {
	return challenge(ctx, b.tx, id)
}

// Waiting implements switches.Archive inside of a change.
func (b *book) Waiting(ctx context.Context, feature string, area wire.Area) ([]*switches.Challenge, error) {
	return challenges(ctx, b.tx, waitingChallenges, feature, string(area))
}

// KeepChallenge implements switches.Book.
func (b *book) KeepChallenge(ctx context.Context, kept *switches.Challenge) error {
	_, err := b.tx.Exec(ctx, keepChallenge, string(kept.ID), kept.Feature, texts(kept.Areas), kept.Phrase,
		string(kept.WarningHash), kept.KeptWarning.Sealed, string(kept.PreparedBy), kept.SecondPerson,
		string(kept.Progress), kept.Expires.Time, kept.Refusals, string(kept.KeptReason.Hash),
		kept.KeptReason.Sealed, kept.Jurisdictions)
	return err
}

// challenge reads one activation, or nil.
func challenge(ctx context.Context, tx pgx.Tx, id wire.ID) (*switches.Challenge, error) {
	found, err := challenges(ctx, tx, oneChallenge, string(id))
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return found[0], nil
}

// challenges reads the activations that a statement finds.
func challenges(ctx context.Context, tx pgx.Tx, statement string, arguments ...any) ([]*switches.Challenge, error) {
	rows, err := tx.Query(ctx, statement, arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*switches.Challenge, error) {
		found := &switches.Challenge{}
		var id, warning, person, state, reason string
		var areas []string
		err := row.Scan(&id, &found.Feature, &areas, &found.Phrase, &warning, &found.KeptWarning.Sealed, &person,
			&found.SecondPerson, &state, &found.Expires.Time, &found.Refusals, &reason, &found.KeptReason.Sealed,
			&found.Jurisdictions)
		for _, area := range areas {
			found.Areas = append(found.Areas, wire.Area(area))
		}
		found.ID, found.PreparedBy, found.Progress = wire.ID(id), wire.Pseudonym(person), switches.Progress(state)
		found.WarningHash, found.KeptWarning.Hash = wire.Hash(warning), wire.Hash(warning)
		found.KeptReason.Hash = wire.Hash(reason)
		return found, err
	})
}
