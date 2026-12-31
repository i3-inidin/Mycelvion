// What was said in a session. It is kept sealed, and only those who may see the session open it.

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

const saidIn = "SELECT id::text, sealed FROM said WHERE session = $1 AND id = ANY ($2::text[]::uuid[])"

// sealed is a text as it is kept.
type sealed struct {
	id      string
	content []byte
}

// seal seals texts, each for its own ID, so that no text can take the place of another one. It happens
// before a transaction, because K18 may have to make a key for it.
func (s *Sessions) seal(ctx context.Context, texts []session.Text) ([]sealed, error) {
	made := make([]sealed, len(texts))
	for index, text := range texts {
		kept, err := s.box.Seal(ctx, []byte(text.Content), string(text.ID))
		if err != nil {
			return nil, err
		}
		content, err := json.Marshal(kept)
		if err != nil {
			return nil, fmt.Errorf("sealed text: %w", err)
		}
		made[index] = sealed{string(text.ID), content}
	}
	return made, nil
}

// Said returns texts of a session by their IDs. One that was deleted is missing.
func (s *Sessions) Said(ctx context.Context, id wire.ID, wanted ...wire.ID) (map[wire.ID]string, error) {
	kept := map[wire.ID]keys.Sealed{}
	err := s.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, saidIn, string(id), texts(wanted))
		if err != nil {
			return err
		}
		var name string
		var content []byte
		_, err = pgx.ForEachRow(rows, []any{&name, &content}, func() error {
			var each keys.Sealed
			if err := json.Unmarshal(content, &each); err != nil {
				return fmt.Errorf("sealed text in the database: %w", err)
			}
			kept[wire.ID(name)] = each
			return nil
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	opened := make(map[wire.ID]string, len(kept))
	for name, each := range kept {
		content, err := s.box.Open(ctx, each, string(name))
		if err != nil {
			return nil, err
		}
		opened[name] = string(content)
	}
	return opened, nil
}
