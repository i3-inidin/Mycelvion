// Versions of rule documents (K11 LLD 3.2).

package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

const (
	// supersedeRule ends the older version in force, if there is one.
	supersedeRule = `UPDATE rule_document SET state = 'superseded', changed = $3
WHERE id = $1 AND version < $2 AND state = 'active'`
	// insertRule adds nothing when another instance has added the version, or a newer one, in the meantime.
	insertRule = `INSERT INTO rule_document (id, version, area, state, changed, hash, content, signature)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT DO NOTHING`
	setRuleProof = "UPDATE rule_document SET evidence = $3 WHERE id = $1 AND version = $2"

	selectRules = `SELECT content, version, state, changed, hash, signature, evidence FROM rule_document `
	activeRules = selectRules + "WHERE state = 'active' ORDER BY id"
	rulesOfArea = selectRules + "WHERE area IN ('', $1) ORDER BY changed DESC, id, version DESC"
)

// Rules keeps the rule documents. It implements rulebook.Shelf.
type Rules struct {
	beside *Records
}

// NewRules returns the rule documents in the same database as the declarations.
func NewRules(beside *Records) *Rules { return &Rules{beside: beside} }

// Active implements rulebook.Shelf.
func (r *Rules) Active(ctx context.Context) ([]rulebook.Document, error) {
	return r.find(ctx, activeRules)
}

// Of implements rulebook.Shelf.
func (r *Rules) Of(ctx context.Context, area wire.Area) ([]rulebook.Document, error) {
	return r.find(ctx, rulesOfArea, string(area))
}

// Adopt implements rulebook.Shelf.
func (r *Rules) Adopt(ctx context.Context, fresh []rulebook.Document) error {
	return r.beside.database.Write(ctx, func(tx pgx.Tx) error {
		for _, each := range fresh {
			if _, err := tx.Exec(ctx, supersedeRule, each.ID, each.Version, each.Changed); err != nil {
				return err
			}
			added, err := tx.Exec(ctx, insertRule, each.ID, each.Version, string(each.Area), string(each.State),
				each.Changed, string(each.Hash), each.Content, each.Signature)
			if err != nil {
				return err
			}
			if added.RowsAffected() == 0 {
				continue
			}
			if err := r.beside.journal.Adopted(ctx, tx, each); err != nil {
				return err
			}
		}
		return nil
	})
}

// Prove implements rulebook.Shelf.
func (r *Rules) Prove(ctx context.Context) error { return r.beside.journal.Prove(ctx) }

// Rule keeps the entry about a version of a rule that has come into force.
func (Notes) Rule(ctx context.Context, tx pgx.Tx, id string, version int, entry wire.EvidenceRef) error {
	_, err := tx.Exec(ctx, setRuleProof, id, version, entry)
	return err
}

// find returns the documents that a statement finds.
func (r *Rules) find(ctx context.Context, statement string, arguments ...any) ([]rulebook.Document, error) {
	var found []rulebook.Document
	err := r.beside.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, statement, arguments...)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, readRule)
		return err
	})
	return found, err
}

// readRule reads a row of selectRules.
func readRule(row pgx.CollectableRow) (rulebook.Document, error) {
	var found rulebook.Document
	var signature *jose.SignatureSet
	var proof *wire.EvidenceRef
	err := row.Scan(&found.Content, &found.Version, &found.State, &found.Changed, &found.Hash, &signature, &proof)
	if signature != nil {
		found.Signature = *signature
	}
	if proof != nil {
		found.Evidence = *proof
	}
	return found, err
}
