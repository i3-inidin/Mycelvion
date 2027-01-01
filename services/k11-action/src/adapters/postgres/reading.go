// Executions as people and agents see them (K11 LLD 4).

package postgres

import (
	"context"
	"encoding/json/jsontext"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
)

const selectParameters = "SELECT parameters FROM execution WHERE id = $1"

// Execution implements execution.Records.
func (e *Executions) Execution(ctx context.Context, id wire.ID) (execution.Execution, error) {
	var found execution.Execution
	err := e.beside.database.Read(ctx, func(tx pgx.Tx) error {
		all, err := executionsOf(ctx, tx, executionByID, string(id))
		if err != nil {
			return err
		}
		if len(all) == 0 {
			return declaration.ErrUnknown
		}
		found = all[0]
		if found.State != execution.Unresolved {
			return nil
		}
		said, heard, err := blockOf(ctx, tx, found)
		if heard {
			found.BlockReason = said.Reason
		}
		return err
	})
	return found, err
}

// Parameters implements execution.Records.
func (e *Executions) Parameters(ctx context.Context, id wire.ID) (jsontext.Value, error) {
	var sealed *keys.Sealed
	err := e.beside.database.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, selectParameters, string(id)).Scan(&sealed)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, declaration.ErrUnknown
	}
	if err != nil || sealed == nil {
		return nil, err
	}
	return e.beside.box.Open(ctx, *sealed, parametersPlace(id))
}
