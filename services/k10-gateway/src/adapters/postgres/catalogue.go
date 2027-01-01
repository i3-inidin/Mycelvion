// Package postgres keeps the catalogue in the unit's own database (K10 LLD 5). Every call reads it
// there, so a change takes effect with the next call and no instance works with an old copy.
package postgres

import (
	"context"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync/atomic"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/once"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

//go:embed migrations/*.sql
var migrations embed.FS

const (
	allProviders = "SELECT entry FROM provider ORDER BY id"
	allModels    = "SELECT entry FROM model ORDER BY id"
	rulesOfArea  = "SELECT revision, rules FROM routing_rule WHERE area = $1"
	// currentResults are the newest ones of the current versions, of one model or of all.
	currentResults = `SELECT DISTINCT ON (score.model, score.task) score.model, score.entry
FROM quality_score score JOIN model ON model.id = score.model AND model.version = score.version
WHERE $1 IN ('', score.model)
ORDER BY score.model, score.task, score.measured DESC`
)

// Prover proves a change in the evidence chain and keeps its events in the same transaction.
type Prover interface {
	Prove(ctx context.Context, tx pgx.Tx, change catalogue.Change) error
}

// Catalogue is the database of providers, models, quality results and routing rules.
type Catalogue struct {
	store    *store.Store
	problems *problem.Catalogue
	prover   Prover
	// misplaced are the providers that get no call because of their entry, as the last reading has found them.
	misplaced atomic.Pointer[[]string]
}

// Open connects the unit with its database and brings the schema to this version.
func Open(ctx context.Context, base *unit.Base) (*store.Store, error) {
	steps, err := Migrations()
	if err != nil {
		return nil, err
	}
	return store.Open(ctx, base, steps, "")
}

// Migrations returns the steps to the schema of this version.
func Migrations() (fs.FS, error) {
	steps, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	return steps, nil
}

// NewCatalogue returns the catalogue in a database.
func NewCatalogue(database *store.Store, problems *problem.Catalogue, prover Prover) *Catalogue {
	return &Catalogue{store: database, problems: problems, prover: prover}
}

// Read returns the catalogue with the rules of an area.
func (c *Catalogue) Read(ctx context.Context, area wire.Area) (*catalogue.View, error) {
	view := &catalogue.View{}
	err := c.store.Read(ctx, func(tx pgx.Tx) (err error) {
		if view.Providers, err = all[catalogue.Provider](ctx, tx, allProviders); err != nil {
			return err
		}
		if view.Models, err = all[catalogue.Model](ctx, tx, allModels); err != nil {
			return err
		}
		results, err := resultsOf(ctx, tx, "")
		if err != nil {
			return err
		}
		for index, model := range view.Models {
			view.Models[index] = model.WithResults(results[model.ID])
		}
		view.Rules, err = rulesOf(ctx, tx, area)
		return err
	})
	if err != nil {
		return nil, err
	}
	c.look(view.Providers)
	return view, nil
}

// look keeps the names of the providers that get no call because of their entry.
func (c *Catalogue) look(providers []catalogue.Provider) {
	var found []string
	for _, provider := range providers {
		if provider.State != catalogue.Withdrawn && provider.Misplaced() {
			found = append(found, provider.ID)
		}
	}
	c.misplaced.Store(&found)
}

// Misplaced says for the health report which providers get no call because of their entry, and what to do.
func (c *Catalogue) Misplaced() error {
	found := c.misplaced.Load()
	if found == nil || len(*found) == 0 {
		return nil
	}
	return fmt.Errorf("%s: the location is local, but no program of the installation is named, so no call goes "+
		"there; withdraw the provider and add a new one with its program or its real location",
		strings.Join(*found, ", "))
}

// Change carries out a request in one transaction. A repeat with the same Idempotency-Key gets the
// first answer and changes nothing.
func (c *Catalogue) Change(
	ctx context.Context, request *server.Request, work func(catalogue.Records) (*server.Answer, error),
) (*server.Answer, error) {
	var answer *server.Answer
	err := c.store.Write(ctx, func(tx pgx.Tx) (err error) {
		answer, err = once.Do(ctx, tx, c.problems, request, func() (*server.Answer, error) {
			return work(&records{c, tx})
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return answer, nil
}

// all reads the entries a statement finds.
func all[T any](ctx context.Context, tx pgx.Tx, statement string) ([]T, error) {
	rows, err := tx.Query(ctx, statement)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (T, error) {
		var text []byte
		var entry T
		if err := row.Scan(&text); err != nil {
			return entry, err
		}
		err := json.Unmarshal(text, &entry)
		return entry, err
	})
}

// one reads the entry a statement finds, or nil.
func one[T any](ctx context.Context, tx pgx.Tx, statement, id string) (*T, error) {
	var text []byte
	err := tx.QueryRow(ctx, statement, id).Scan(&text)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	entry := new(T)
	if err := json.Unmarshal(text, entry); err != nil {
		return nil, fmt.Errorf("stored entry %s: %w", id, err)
	}
	return entry, nil
}

// resultsOf returns the results that count, by model; an empty name means all models.
func resultsOf(ctx context.Context, tx pgx.Tx, model string) (map[string][]catalogue.Result, error) {
	rows, err := tx.Query(ctx, currentResults, model)
	if err != nil {
		return nil, err
	}
	found := map[string][]catalogue.Result{}
	var name string
	var text []byte
	_, err = pgx.ForEachRow(rows, []any{&name, &text}, func() error {
		var result catalogue.Result
		if err := json.Unmarshal(text, &result); err != nil {
			return fmt.Errorf("stored result of %s: %w", name, err)
		}
		found[name] = append(found[name], result)
		return nil
	})
	return found, err
}

// rulesOf returns the rules of an area.
func rulesOf(ctx context.Context, tx pgx.Tx, area wire.Area) (catalogue.Rules, error) {
	rules := catalogue.Rules{Area: area}
	var text []byte
	err := tx.QueryRow(ctx, rulesOfArea, string(area)).Scan(&rules.Revision, &text)
	if errors.Is(err, pgx.ErrNoRows) {
		return rules, nil
	}
	if err != nil {
		return rules, err
	}
	if err := json.Unmarshal(text, &rules.List); err != nil {
		return rules, fmt.Errorf("stored rules of %s: %w", area, err)
	}
	return rules, nil
}
