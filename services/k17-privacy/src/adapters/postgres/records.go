// Package postgres keeps data requests, legal holds and the fact sheet in the database of the unit (K17 LLD
// 3 to 5). The proof of a change is written in its transaction, before the change takes effect: without K13
// nothing changes.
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
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/losses"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) { return fs.Sub(migrations, "migrations") }

// Journal proves what happens and tells the other components.
type Journal interface {
	// Held proves the last change of a hold and returns the entry.
	Held(ctx context.Context, hold holds.Hold) (wire.EvidenceRef, error)
	// ReviewDue adds the event that somebody has to review a hold to the transaction.
	ReviewDue(ctx context.Context, tx pgx.Tx, hold holds.Hold) error
	// Reviewed adds the event about the outcome of a review, with the entry about it.
	Reviewed(ctx context.Context, tx pgx.Tx, hold holds.Hold, entry wire.EvidenceRef) error
	// Changed proves a step of a data request and returns the entry.
	Changed(ctx context.Context, request requests.Request, step requests.Step) (wire.EvidenceRef, error)
	// Ask adds the event that asks holders to act to the transaction.
	Ask(ctx context.Context, tx pgx.Tx, request requests.Request, asking requests.Asking) error
	// Late adds the event about holders that are missing for too long, with the entry about it.
	Late(ctx context.Context, tx pgx.Tx, request requests.Request, missing []string, entry wire.EvidenceRef) error
	// Erased proves that nothing of a person is left and returns the entry.
	Erased(ctx context.Context, request requests.Request) (wire.EvidenceRef, error)
	// Ended adds the event about the end of a request, with the entry about it.
	Ended(ctx context.Context, tx pgx.Tx, request requests.Request, entry wire.EvidenceRef) error
	// HandedOver proves that somebody gets a page of what a holder has about the person of a request.
	HandedOver(ctx context.Context, request wire.ID, holder string) error
	// Configured proves a change of a setting or of the fact sheet, by the hash of what it is now.
	Configured(ctx context.Context, object, change string, hash wire.Hash) error
	// Handled proves that losses count as dealt with, because the configuration names a time.
	Handled(ctx context.Context, found []losses.Loss, until time.Time) error
	// SheetChanged adds the event about another fact sheet to the transaction.
	SheetChanged(ctx context.Context, tx pgx.Tx, hash wire.Hash) error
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
	// Comparison knows whether the database can lack what was decided.
	Comparison *Comparison
	Now        func() time.Time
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

// filled returns a value for a column in which nothing is NULL, e.g. a time that is not known yet.
func filled[T comparable](value T) *T {
	var nothing T
	if value == nothing {
		return nil
	}
	return &value
}

// value returns what such a column has.
func value[T any](column *T) (found T) {
	if column != nil {
		found = *column
	}
	return found
}

// texts returns values with an own type as texts, which the driver knows.
func texts[T ~string](values []T) []string {
	written := make([]string, len(values))
	for index, each := range values {
		written[index] = string(each)
	}
	return written
}
