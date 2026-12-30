// Package postgres keeps legal holds in the database of the unit (K17 LLD 3.1). The proof of a change is
// written in its transaction, before the change takes effect: without K13 nothing changes.
package postgres

import (
	"context"
	"embed"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/once"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/holds"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) { return fs.Sub(migrations, "migrations") }

// Journal proves what happens and tells the other components.
type Journal interface {
	// Held proves the last change of a hold.
	Held(ctx context.Context, hold holds.Hold) error
	// ReviewDue adds the event about a review to the transaction.
	ReviewDue(ctx context.Context, tx pgx.Tx, hold holds.Hold) error
}

// Sealer encrypts and decrypts what people have written; keys.Box is one.
type Sealer interface {
	Seal(ctx context.Context, value []byte, place string) (keys.Sealed, error)
	Open(ctx context.Context, sealed keys.Sealed, place string) ([]byte, error)
}

// Records is what all tables of the unit need.
type Records struct {
	Database  *store.Store
	Catalogue *problem.Catalogue
	Texts     Sealer
	Journal   Journal
	Now       func() time.Time
}

// seal encrypts a text for its place in the database. An empty text is NULL there.
func (r Records) seal(ctx context.Context, text, place string) (*keys.Sealed, error) {
	if text == "" {
		return nil, nil
	}
	sealed, err := r.Texts.Seal(ctx, []byte(text), place)
	return &sealed, err
}

// open decrypts a text from its place.
func (r Records) open(ctx context.Context, sealed *keys.Sealed, place string) (string, error) {
	if sealed == nil {
		return "", nil
	}
	text, err := r.Texts.Open(ctx, *sealed, place)
	return string(text), err
}

// change carries out what a person asks for one time and returns the ID of the record. A repeat of the
// request returns the same ID and changes nothing. Only the ID is remembered, because answers have texts
// in them that the unit does not keep in the clear.
func (r Records) change(
	ctx context.Context, request *server.Request, work func(tx pgx.Tx) (wire.ID, error),
) (wire.ID, error) {
	var changed struct {
		ID wire.ID `json:"id"`
	}
	err := r.Database.Write(ctx, func(tx pgx.Tx) error {
		answer, err := once.Do(ctx, tx, r.Catalogue, request, func() (*server.Answer, error) {
			id, err := work(tx)
			changed.ID = id
			return server.JSON(http.StatusOK, changed), err
		})
		if err != nil || answer.Raw == nil {
			return err
		}
		if err := json.Unmarshal(answer.Raw, &changed); err != nil {
			return fmt.Errorf("read which record a repeated request has changed: %w", err)
		}
		return nil
	})
	return changed.ID, err
}

// moment returns a time for a column in which a time that is zero is NULL.
func moment(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

// texts returns values with an own type as texts, which the driver knows.
func texts[T ~string](values []T) []string {
	written := make([]string, len(values))
	for index, each := range values {
		written[index] = string(each)
	}
	return written
}
