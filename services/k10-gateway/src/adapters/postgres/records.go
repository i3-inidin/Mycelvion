// The catalogue within the transaction of a change.

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

const (
	lockProvider = "SELECT entry FROM provider WHERE id = $1 FOR UPDATE"
	lockModel    = "SELECT entry FROM model WHERE id = $1 FOR UPDATE"
	lockRules    = "SELECT 1 FROM routing_rule WHERE area = $1 FOR UPDATE"
	providerIDs  = "SELECT id FROM provider"
	modelIDs     = "SELECT id FROM model"

	// onlyProvider lets others read providers and keeps their changes away until the transaction ends.
	onlyProvider = "LOCK TABLE provider IN SHARE ROW EXCLUSIVE MODE"
	holderOf     = "SELECT id FROM provider WHERE entry->>'credential_ref' = $1 ORDER BY id LIMIT 1"

	insertProvider = "INSERT INTO provider (id, entry) VALUES ($1, $2)"
	updateProvider = "UPDATE provider SET entry = $2, changed = now() WHERE id = $1"
	insertModel    = "INSERT INTO model (id, provider, version, entry) VALUES ($1, $2, $3, $4)"
	updateModel    = "UPDATE model SET provider = $2, version = $3, entry = $4, changed = now() WHERE id = $1"
	insertResult   = "INSERT INTO quality_score (model, version, task, measured, entry) VALUES ($1, $2, $3, $4, $5)"
	insertRules    = "INSERT INTO routing_rule (area, revision, rules) VALUES ($1, $2, $3)"
	updateRules    = "UPDATE routing_rule SET revision = $2, rules = $3, changed = now() WHERE area = $1"
)

// records implements catalogue.Records.
type records struct {
	*Catalogue

	tx pgx.Tx
}

// Provider implements catalogue.Records.
func (r *records) Provider(ctx context.Context, id string) (*catalogue.Provider, error) {
	return one[catalogue.Provider](ctx, r.tx, lockProvider, id)
}

// Model implements catalogue.Records.
func (r *records) Model(ctx context.Context, id string) (*catalogue.Model, error) {
	found, err := one[catalogue.Model](ctx, r.tx, lockModel, id)
	if err != nil || found == nil {
		return nil, err
	}
	results, err := resultsOf(ctx, r.tx, id)
	if err != nil {
		return nil, err
	}
	model := found.WithResults(results[id])
	return &model, nil
}

// Rules implements catalogue.Records.
func (r *records) Rules(ctx context.Context, area wire.Area) (catalogue.Rules, error) {
	if _, err := r.tx.Exec(ctx, lockRules, string(area)); err != nil {
		return catalogue.Rules{}, err
	}
	return rulesOf(ctx, r.tx, area)
}

// Names implements catalogue.Records.
func (r *records) Names(ctx context.Context) (catalogue.Names, error) {
	var known catalogue.Names
	for _, part := range []struct {
		statement string
		into      *[]string
	}{{providerIDs, &known.Providers}, {modelIDs, &known.Models}} {
		rows, err := r.tx.Query(ctx, part.statement)
		if err != nil {
			return known, err
		}
		if *part.into, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return known, err
		}
	}
	return known, nil
}

// Holder implements catalogue.Records.
func (r *records) Holder(ctx context.Context, credential string) (string, error) {
	if _, err := r.tx.Exec(ctx, onlyProvider); err != nil {
		return "", err
	}
	var holder string
	err := r.tx.QueryRow(ctx, holderOf, credential).Scan(&holder)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return holder, err
}

// KeepProvider implements catalogue.Records.
func (r *records) KeepProvider(ctx context.Context, entry catalogue.Provider) error {
	text, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("encode provider: %w", err)
	}
	statement := updateProvider
	if entry.Revision == 1 {
		statement = insertProvider
	}
	_, err = r.tx.Exec(ctx, statement, entry.ID, text)
	return r.taken(err, "provider_pkey", "conflict.exists")
}

// KeepModel implements catalogue.Records. The results have a table of their own, and all of the state
// that is stored is whether a person has withdrawn the model.
func (r *records) KeepModel(ctx context.Context, entry catalogue.Model) error {
	entry.Results, entry.Quality = nil, nil
	if entry.State != catalogue.Withdrawn {
		entry.State = ""
	}
	text, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("encode model: %w", err)
	}
	statement := updateModel
	if entry.Revision == 1 {
		statement = insertModel
	}
	_, err = r.tx.Exec(ctx, statement, entry.ID, entry.Provider, entry.Version, text)
	return r.taken(err, "model_pkey", "conflict.exists")
}

// KeepResult implements catalogue.Records.
func (r *records) KeepResult(ctx context.Context, model string, result catalogue.Result) error {
	text, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encode result: %w", err)
	}
	_, err = r.tx.Exec(ctx, insertResult, model, result.Version, result.Task, result.MeasuredAt.Time, text)
	return err
}

// KeepRules implements catalogue.Records. Two first versions at the same time are the only case that
// the lock does not cover.
func (r *records) KeepRules(ctx context.Context, rules catalogue.Rules) error {
	text, err := json.Marshal(rules.List)
	if err != nil {
		return fmt.Errorf("encode rules: %w", err)
	}
	statement := updateRules
	if rules.Revision == 1 {
		statement = insertRules
	}
	_, err = r.tx.Exec(ctx, statement, string(rules.Area), rules.Revision, text)
	return r.taken(err, "routing_rule_pkey", "conflict.revision")
}

// Prove implements catalogue.Records.
func (r *records) Prove(ctx context.Context, change catalogue.Change) error {
	return r.prover.Prove(ctx, r.tx, change)
}

// taken gives the violation of a key the reason that it has for the caller.
func (r *records) taken(err error, key, reason string) error {
	if store.Repeats(err, key) {
		return r.problems.New(reason)
	}
	return err
}
