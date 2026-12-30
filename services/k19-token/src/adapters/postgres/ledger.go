// Package postgres keeps the tokens in the unit's own database (K19 LLD 7). It locks the rows that the
// rules of the ledger decide about, so several instances of the unit never decide about the same token
// at the same time.
package postgres

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) {
	return fs.Sub(migrations, "migrations")
}

// Journal proves what happens to tokens, and tells others. What it writes belongs to the transaction of
// the change, so the two cannot come apart.
type Journal interface {
	// Used says that a token was used up.
	Used(ctx context.Context, tx pgx.Tx, token ledger.Token) error
	// Replaced says that a token that never left K19 has made room for another one of its attempt.
	Replaced(ctx context.Context, tx pgx.Tx, token ledger.Token) error
	// Revoked says that a revocation has ended these tokens.
	Revoked(ctx context.Context, tx pgx.Tx, by revocations.Revocation, ended []wire.ID) error
}

// Ledger keeps the tokens.
type Ledger struct {
	// Now is the clock: time.Now outside of tests.
	Now func() time.Time

	database *store.Store
	journal  Journal
}

// NewLedger returns the ledger in a database that has the schema of Migrations.
func NewLedger(database *store.Store, journal Journal) *Ledger {
	return &Ledger{Now: time.Now, database: database, journal: journal}
}

// Position returns the epoch and the number of the last revocation. A request reads it before it looks
// at anything else, so that no revocation can come unseen after that.
func (l *Ledger) Position(ctx context.Context) (at ledger.Position, err error) {
	err = l.database.Read(ctx, func(tx pgx.Tx) (err error) {
		at, err = position(ctx, tx, readPosition)
		return err
	})
	return at, err
}

// Reserve takes a token into the ledger, or finds the one that an earlier try of the same request has
// made. Open tokens of the step that never left K19 make room for it.
func (l *Ledger) Reserve(ctx context.Context, wish ledger.Token) (ledger.Token, error) {
	var made ledger.Admission
	err := l.database.Write(ctx, func(tx pgx.Tx) error {
		at, err := position(ctx, tx, sharePosition)
		if err != nil {
			return err
		}
		if at.Epoch != wish.Claims.Epoch {
			return ledger.ErrOver
		}
		step := wish.Claims.Step
		if _, err := tx.Exec(ctx, lockStep, fmt.Sprintf("%s/%d", step.Plan, step.Number)); err != nil {
			return err
		}
		others, err := list(ctx, tx, rowsBeside, string(step.Plan), step.Number, string(wish.Request))
		if err != nil {
			return err
		}
		made, err = ledger.Admit(wish, others, l.Now())
		if err != nil || made.Known {
			return err
		}
		for _, each := range made.Replaced {
			ended := each.End(revocations.Replaced)
			if err := update(ctx, tx, ended); err != nil {
				return err
			}
			if err := l.journal.Replaced(ctx, tx, ended); err != nil {
				return err
			}
		}
		return insert(ctx, tx, wish)
	})
	if store.Repeats(err, "token_request") {
		// The same key for another step at the same moment.
		return ledger.Token{}, ledger.ErrOtherRequest
	}
	return made.Token, err
}

// Leave lets a token out that was signed with a key, unless something has ended it since it was asked
// for.
func (l *Ledger) Leave(ctx context.Context, id wire.ID, key string) (gone ledger.Token, err error) {
	err = l.database.Write(ctx, func(tx pgx.Tx) error {
		at, err := position(ctx, tx, sharePosition)
		if err != nil {
			return err
		}
		token, err := find(ctx, tx, lockRow, id)
		if err != nil {
			return err
		}
		token = token.Signed(key)
		reaching, err := reachingTo(ctx, tx, token.Reaches)
		if err != nil {
			return err
		}
		if gone, err = token.Leave(at.Epoch, reaching, l.Now()); err != nil {
			return err
		}
		return update(ctx, tx, gone)
	})
	return gone, err
}

// Use uses a token up for an action with these parameters. On an error the token comes back as it is.
func (l *Ledger) Use(ctx context.Context, id wire.ID, parameters wire.Hash) (token ledger.Token, err error) {
	err = l.database.Write(ctx, func(tx pgx.Tx) error {
		if token, err = find(ctx, tx, lockRow, id); err != nil {
			return err
		}
		if token, err = token.Use(parameters, l.Now()); err != nil {
			return err
		}
		if err := update(ctx, tx, token); err != nil {
			return err
		}
		return l.journal.Used(ctx, tx, token)
	})
	return token, err
}

// Find returns a token.
func (l *Ledger) Find(ctx context.Context, id wire.ID) (token ledger.Token, err error) {
	err = l.database.Read(ctx, func(tx pgx.Tx) (err error) {
		token, err = find(ctx, tx, rowByID, id)
		return err
	})
	return token, err
}
