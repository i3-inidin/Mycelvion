// Rows of tokens and revocations.

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

const (
	readPosition  = "SELECT epoch, number, chain FROM ledger"
	sharePosition = readPosition + " FOR SHARE"
	// lockStep lets requests for the same plan step wait for each other, before the step has any row.
	lockStep = "SELECT pg_advisory_xact_lock(hashtextextended($1, 19))"

	selectRow = `SELECT claims, state, reason, has_left, key, coalesce(request, ''), coalesce(content, ''),
  coalesce(run::text, ''), reaches, seen, authorized, signed_in FROM token `
	rowByID = selectRow + "WHERE id = $1"
	lockRow = rowByID + " FOR UPDATE"
	// rowsBeside finds the tokens of a plan step and the one of the same request.
	rowsBeside = selectRow + "WHERE plan = $1 AND step = $2 OR request = $3 FOR UPDATE"

	insertRow = `INSERT INTO token (id, plan, step, attempt, state, reason, has_left, expires, claims, key,
  request, content, run, reaches, seen, authorized, signed_in)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)`
	updateRow = "UPDATE token SET state = $2, reason = $3, has_left = $4, key = $5, reaches = $6 WHERE id = $1"

	revocationsReaching = "SELECT number, reach, before FROM revocation WHERE reach = ANY ($1)"
)

// position reads the row of the ledger.
func position(ctx context.Context, tx pgx.Tx, statement string) (at ledger.Position, err error) {
	err = tx.QueryRow(ctx, statement).Scan(&at.Epoch, &at.Number, &at.Chain)
	return at, err
}

// find returns the token that a statement finds by its identifier.
func find(ctx context.Context, tx pgx.Tx, statement string, id wire.ID) (ledger.Token, error) {
	rows, err := tx.Query(ctx, statement, string(id))
	if err != nil {
		return ledger.Token{}, err
	}
	found, err := pgx.CollectExactlyOneRow(rows, readToken)
	if errors.Is(err, pgx.ErrNoRows) {
		return ledger.Token{}, ledger.ErrUnknown
	}
	return found, err
}

// list returns the tokens that a statement finds.
func list(ctx context.Context, tx pgx.Tx, statement string, arguments ...any) ([]ledger.Token, error) {
	rows, err := tx.Query(ctx, statement, arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, readToken)
}

// readToken reads a row of selectRow.
func readToken(row pgx.CollectableRow) (ledger.Token, error) {
	var found ledger.Token
	var claims []byte
	var reaches []string
	var authorized, signedIn *time.Time
	err := row.Scan(&claims, &found.State, &found.Reason, &found.Left, &found.Key, &found.Request, &found.Content,
		&found.Run, &reaches, &found.Seen, &authorized, &signedIn)
	if err != nil {
		return found, err
	}
	// Both are missing only for a token that the ledger had lost.
	if authorized != nil && signedIn != nil {
		found.Authorized, found.SignedIn = *authorized, *signedIn
	}
	if err := json.Unmarshal(claims, &found.Claims); err != nil {
		return found, fmt.Errorf("claims in the ledger: %w", err)
	}
	for _, each := range reaches {
		found.Reaches = append(found.Reaches, revocations.ParseReach(each))
	}
	return found, nil
}

// insert writes a new token.
func insert(ctx context.Context, tx pgx.Tx, token ledger.Token) error {
	claims, err := json.Marshal(token.Claims)
	if err != nil {
		return fmt.Errorf("claims for the ledger: %w", err)
	}
	step := token.Claims.Step
	_, err = tx.Exec(ctx, insertRow, string(token.Claims.ID), string(step.Plan), step.Number, step.Attempt,
		string(token.State), string(token.Reason), token.Left, token.Claims.End(), claims, token.Key,
		string(token.Request), string(token.Content), string(token.Run),
		texts(token.Reaches, revocations.Reach.String), token.Seen, token.Authorized, token.SignedIn)
	return err
}

// update writes what can change about a token.
func update(ctx context.Context, tx pgx.Tx, token ledger.Token) error {
	_, err := tx.Exec(ctx, updateRow, string(token.Claims.ID), string(token.State), string(token.Reason),
		token.Left, token.Key, texts(token.Reaches, revocations.Reach.String))
	return err
}

// reachingTo returns the revocations that reach a token, whether they end it or not.
func reachingTo(ctx context.Context, tx pgx.Tx, reaches []revocations.Reach) ([]revocations.Revocation, error) {
	rows, err := tx.Query(ctx, revocationsReaching, texts(reaches, revocations.Reach.String))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (revocations.Revocation, error) {
		var found revocations.Revocation
		var reach string
		var before *time.Time
		if err := row.Scan(&found.Number, &reach, &before); err != nil {
			return found, err
		}
		found.Reach = revocations.ParseReach(reach)
		if before != nil {
			found.Before = *before
		}
		return found, nil
	})
}

// texts returns values in the form in which the database takes them. A list without any is empty and
// not NULL.
func texts[T any](values []T, form func(T) string) []string {
	list := make([]string, len(values))
	for index, each := range values {
		list[index] = form(each)
	}
	return list
}
