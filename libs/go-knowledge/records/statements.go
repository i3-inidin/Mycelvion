// Statements with their sources and what a second person has decided about them.

package records

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	statements = `SELECT id, area, space, status, generated, author, owners, scope, language, valid_from, valid_until,
  passages::text[], objects::text[], revisions, relations, text, text_hash, reviewer, reviewed, justification,
  created, evidence FROM statement WHERE `
	knownStatements = statements + "id = ANY($1::uuid[])"
	// Whoever takes several statements takes them in the same order, so nobody waits for somebody who waits
	// in turn.
	heldStatements = knownStatements + " ORDER BY id FOR UPDATE"
	// The status is looked at again once the row is free, so a statement that somebody has rejected
	// meanwhile is not among them.
	restingOn = statements + `status NOT IN ('invalid', 'rejected') AND id IN (
  SELECT derivative FROM derivative_input WHERE object = ANY($1::uuid[])) ORDER BY id FOR UPDATE`

	// An ID begins with the time at which it was made.
	newestStatements = `SELECT id::text FROM statement
WHERE area = $1 AND space = ANY($2) AND text IS NOT NULL AND ($3 = '' OR status = $3)
  AND id < coalesce(nullif($4, '')::uuid, 'ffffffff-ffff-ffff-ffff-ffffffffffff') ORDER BY id DESC LIMIT $5`

	saveAsDerivative = `INSERT INTO derivative (id, kind, area, generation, generator, complete, valid, evidence)
VALUES ($1, 'statement', $2, 0, $3, true, $4, $5) ON CONFLICT (id) DO UPDATE SET valid = excluded.valid`
	saveSources = saveInputs + " ON CONFLICT DO NOTHING"
	// Whoever ends a statement whose text is gone does not bring the justification back.
	saveStatement = `INSERT INTO statement (id, area, space, status, generated, author, owners, scope, language,
  valid_from, valid_until, passages, objects, revisions, relations, text, text_hash, reviewer, reviewed,
  justification, created, evidence)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22)
ON CONFLICT (id) DO UPDATE SET status = excluded.status, reviewer = excluded.reviewer,
  reviewed = excluded.reviewed, evidence = excluded.evidence,
  justification = CASE WHEN statement.text IS NOT NULL THEN excluded.justification END`

	// The content that was erased can also be in what somebody has said about it.
	forgetTexts = `UPDATE statement SET text = NULL, justification = NULL WHERE id IN (
  SELECT derivative FROM derivative_input JOIN deletion USING (object)
  WHERE object = ANY($1::uuid[]) AND reason <> 'source_deleted')`

	marks = `SELECT id, source, label, container, external_author, coalesce(media_type, '')
FROM object LEFT JOIN revision ON revision.object = object.id AND number = object.revision
WHERE id = ANY($1::uuid[])`
)

// Statements returns the statements with these IDs. What nobody knows is missing.
func (d *Database) Statements(ctx context.Context, ids []wire.ID) (map[wire.ID]knowledge.Statement, error) {
	return byID(d.statements(ctx, d.read, knownStatements, ids))
}

// NewestStatements returns the IDs of statements that have a text, the newest first.
func (d *Database) NewestStatements(ctx context.Context, wanted knowledge.Selection) (ids []wire.ID, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, newestStatements, string(wanted.Area), wanted.Spaces, string(wanted.Status),
			string(wanted.Before), wanted.Limit)
		ids, err = pgx.CollectRows(rows, pgx.RowTo[wire.ID])
		return err
	})
	return ids, err
}

// HoldStatements returns statements and makes the current change the only one of them until it ends.
func (d *Database) HoldStatements(ctx context.Context, ids []wire.ID) (map[wire.ID]knowledge.Statement, error) {
	return byID(d.statements(ctx, d.write, heldStatements, ids))
}

// RestingOn returns the statements in force that name one of these objects as a source, and makes the
// current change the only one of them until it ends.
func (d *Database) RestingOn(ctx context.Context, objects []wire.ID) ([]knowledge.Statement, error) {
	return d.statements(ctx, d.write, restingOn, objects)
}

// statements returns the statements that a query finds.
func (d *Database) statements(
	ctx context.Context, begin func(context.Context, func(context.Context, pgx.Tx) error) error,
	query string, ids []wire.ID,
) (found []knowledge.Statement, err error) {
	err = begin(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, query, convert[string](ids))
		found, err = pgx.CollectRows(rows, readStatement)
		return err
	})
	return found, err
}

// SaveStatements adds statements. Of those that exist it changes what can change: the status, the review
// and the entry about the last change.
func (d *Database) SaveStatements(ctx context.Context, statements ...knowledge.Statement) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var all pgx.Batch
		for index := range statements {
			if err := queue(&all, &statements[index]); err != nil {
				return fmt.Errorf("save statement %s: %w", statements[index].ID, err)
			}
		}
		return tx.SendBatch(ctx, &all).Close()
	})
}

// queue adds what saves a statement: its derivative, the inputs of it, and the statement itself.
func queue(all *pgx.Batch, statement *knowledge.Statement) error {
	relations, err := json.Marshal(statement.Relations)
	if err != nil {
		return err
	}
	text, err := sealed(statement.Text)
	if err != nil {
		return err
	}
	review := knowledge.Review{}
	if statement.Review != nil {
		review = *statement.Review
	}
	justification, err := sealed(review.Justification)
	if err != nil {
		return err
	}
	count := len(statement.Sources)
	passages, objects, revisions := make([]string, count), make([]string, count), make([]int, count)
	for index, source := range statement.Sources {
		passages[index], objects[index] = string(source.Passage), string(source.Object)
		revisions[index] = source.Revision
	}
	id, area, evidence := string(statement.ID), string(statement.Area), statement.Evidence.Form()
	all.Queue(saveAsDerivative, id, area, statement.Origin(), statement.Status.InForce(), evidence)
	all.Queue(saveSources, id, objects, revisions)
	all.Queue(saveStatement, id, area, statement.Space, string(statement.Status), statement.Generated,
		string(statement.Author), convert[string](statement.Owners), statement.Scope, statement.Language,
		moment(statement.ValidFrom), moment(statement.ValidUntil), passages, objects, revisions, relations, text,
		string(statement.Hash), string(review.By), moment(review.At), justification, statement.Created, evidence)
	return nil
}

// Marks returns what decides the data class of these objects and the trust in them, also of deleted ones.
// What nobody knows is missing.
func (d *Database) Marks(ctx context.Context, objects []wire.ID) (map[wire.ID]knowledge.Mark, error) {
	found := map[wire.ID]knowledge.Mark{}
	err := d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var object wire.ID
		var mark knowledge.Mark
		rows, _ := tx.Query(ctx, marks, convert[string](objects))
		into := []any{
			&object, &mark.Source, &mark.Label, &mark.Origin.Container, &mark.Origin.ExternalAuthor,
			&mark.Origin.MediaType,
		}
		_, err := pgx.ForEachRow(rows, into, func() error {
			found[object] = mark
			return nil
		})
		return err
	})
	return found, err
}

// byID returns statements by their ID.
func byID(list []knowledge.Statement, err error) (map[wire.ID]knowledge.Statement, error) {
	found := make(map[wire.ID]knowledge.Statement, len(list))
	for _, each := range list {
		found[each.ID] = each
	}
	return found, err
}

// readStatement reads a row of the query statements.
func readStatement(row pgx.CollectableRow) (statement knowledge.Statement, err error) {
	var owners, passages, objects []string
	var revisions []int
	var relations, text, justification []byte
	var from, until, reviewed *time.Time
	var reviewer, evidence string
	err = row.Scan(&statement.ID, &statement.Area, &statement.Space, &statement.Status, &statement.Generated,
		&statement.Author, &owners, &statement.Scope, &statement.Language, &from, &until, &passages, &objects,
		&revisions, &relations, &text, &statement.Hash, &reviewer, &reviewed, &justification, &statement.Created,
		&evidence)
	if err != nil {
		return statement, err
	}
	statement.Owners = convert[wire.Pseudonym](owners)
	statement.ValidFrom, statement.ValidUntil = instant(from), instant(until)
	for index, passage := range passages {
		statement.Sources = append(statement.Sources, knowledge.Support{
			Passage: wire.ID(passage), Object: wire.ID(objects[index]), Revision: revisions[index],
		})
	}
	if err := json.Unmarshal(relations, &statement.Relations); err != nil {
		return statement, fmt.Errorf("relations of statement %s: %w", statement.ID, err)
	}
	if statement.Text, err = unsealed(text); err != nil {
		return statement, fmt.Errorf("text of statement %s: %w", statement.ID, err)
	}
	if reviewed != nil {
		review := knowledge.Review{By: wire.Pseudonym(reviewer), At: *reviewed}
		if review.Justification, err = unsealed(justification); err != nil {
			return statement, fmt.Errorf("review of statement %s: %w", statement.ID, err)
		}
		statement.Review = &review
	}
	statement.Evidence, err = wire.ParseEvidenceRef(evidence)
	return statement, err
}

// sealed returns the form in which a sealed value is stored; nothing is stored for one that is empty.
func sealed(value keys.Sealed) ([]byte, error) {
	if len(value.Data) == 0 {
		return nil, nil
	}
	return json.Marshal(value)
}

// unsealed reads the form of sealed.
func unsealed(text []byte) (value keys.Sealed, err error) {
	if len(text) > 0 {
		err = json.Unmarshal(text, &value)
	}
	return value, err
}

// moment returns nothing for the time that stands for none.
func moment(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

// instant returns the time that stands for none when a column has nothing.
func instant(at *time.Time) time.Time {
	if at == nil {
		return time.Time{}
	}
	return *at
}
