// What guardians say about the actions they have stopped (K11 LLD 4). A statement can come before the
// outcome of the execution is stored and after it, so both sides look for the other one under the same lock.

package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
)

const (
	declarationOfToken     = selectDeclaration + "WHERE record->>'token' = $1"
	executionOfDeclaration = selectExecution + "WHERE declaration = $1"

	insertBlock = "INSERT INTO block (declaration, guardian, reason) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING"
	selectBlock = "SELECT reason FROM block WHERE declaration = $1 AND guardian = $2"
	// followedAttempt needs a statement of its own after lockAttempt: one that waits for the lock does not see
	// the attempt that has begun in the meantime.
	followedAttempt = "SELECT EXISTS (SELECT FROM attempt WHERE plan = $1 AND step = $2 AND number > $3)"
	// firstAttempt finds the end of the first attempt, and whether the guardian that got its action has said
	// that it has sent nothing.
	firstAttempt = `SELECT ending, EXISTS (
  SELECT FROM declaration d JOIN execution e ON e.declaration = d.id JOIN block b ON b.declaration = d.id
  WHERE (d.plan, d.step, d.number) = (a.plan, a.step, a.number) AND b.guardian = e.record->>'guardian')
FROM attempt a WHERE plan = $1 AND step = $2 AND number = 1`
	// resolveExecution stores an outcome that nobody knew before. The entry about it follows.
	resolveExecution = `UPDATE execution SET state = $2, record = $3, parameters = NULL, evidence = NULL
WHERE id = $1 AND state = 'unresolved'`
)

// Heard implements execution.Records.
func (e *Executions) Heard(ctx context.Context, begun execution.Execution) (heard bool, err error) {
	err = e.beside.database.Read(ctx, func(tx pgx.Tx) error {
		_, heard, err = blockOf(ctx, tx, begun)
		return err
	})
	return heard, err
}

// blockOf returns what the guardian of an execution has said about it, and whether it has.
func blockOf(ctx context.Context, tx pgx.Tx, about execution.Execution) (execution.Block, bool, error) {
	said := execution.Block{Token: about.Declared.Token.ID, Guardian: about.Guardian}
	if said.Guardian == "" {
		return said, false, nil
	}
	err := tx.QueryRow(ctx, selectBlock, string(about.Declared.ID), said.Guardian).Scan(&said.Reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return said, false, nil
	}
	return said, err == nil, err
}

// Blocked keeps what a guardian has said, and resolves the execution if its outcome was not known. The same
// statement a second time changes nothing, but gets the same error again. declaration.ErrUnknown means that K11
// does not know the token.
// After execution.ErrContradiction and execution.ErrFollowed the statement is kept for whoever has to look, but
// it changes no outcome, and never will.
func (e *Executions) Blocked(ctx context.Context, said execution.Block) error {
	var doubt error
	err := e.beside.database.Write(ctx, func(tx pgx.Tx) error {
		declared, err := one(ctx, tx, declarationOfToken, string(said.Token))
		if err != nil {
			return err
		}
		other, err := lockStep(ctx, tx, declared.Attempt)
		if err != nil {
			return err
		}
		// A statement that is there already is compared all the same. The instance that has kept it may have
		// stopped before anybody heard of a contradiction.
		if _, err := tx.Exec(ctx, insertBlock, string(declared.ID), said.Guardian, said.Reason); err != nil {
			return err
		}
		found, err := executionsOf(ctx, tx, executionOfDeclaration, string(declared.ID))
		if err != nil || len(found) == 0 {
			return err
		}
		var resolved execution.Execution
		resolved, doubt = found[0].Resolved(said, other, e.beside.Now())
		if doubt != nil || resolved.State == found[0].State {
			return nil
		}
		return e.resolve(ctx, tx, found[0], resolved)
	})
	if err != nil {
		return err
	}
	return doubt
}

// lockStep locks an attempt against its outcome and against a second attempt, and returns what the other attempt
// of the step means for it.
func lockStep(ctx context.Context, tx pgx.Tx, at declaration.Attempt) (other execution.Beside, err error) {
	step := []any{string(at.Plan), at.Step, at.Number}
	if _, err := tx.Exec(ctx, lockAttempt, step...); err != nil {
		return other, err
	}
	if err := tx.QueryRow(ctx, followedAttempt, step...).Scan(&other.Followed); err != nil {
		return other, err
	}
	other.MayHaveActed, err = firstMayHaveActed(ctx, tx, at)
	return other, err
}

// firstMayHaveActed reports whether an attempt is the second one of its step and the first one may have acted.
func firstMayHaveActed(ctx context.Context, tx pgx.Tx, at declaration.Attempt) (bool, error) {
	if at.Number == 1 {
		return false, nil
	}
	var first *ending
	var stopped bool
	err := tx.QueryRow(ctx, firstAttempt, string(at.Plan), at.Step).Scan(&first, &stopped)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && first == nil {
		// A second attempt cites the end of the first one, so without it nobody knows.
		return true, nil
	}
	if err != nil {
		return true, err
	}
	known := stopped && first.Result == declaration.Unresolved
	return declaration.End(*first).MayHaveActed() && !known, nil
}

// resolve stores the outcome that a guardian has cleared up.
func (e *Executions) resolve(ctx context.Context, tx pgx.Tx, found, resolved execution.Execution) error {
	if none := (wire.EvidenceRef{}); found.Evidence == none || found.StepEvidence == none {
		// The entries about the new outcome have to follow those about the old one.
		return fmt.Errorf("the entries about the end of execution %s are not there yet", found.ID)
	}
	err := changed(tx.Exec(ctx, resolveExecution, string(found.ID), string(resolved.State), courseOf(resolved)))
	if err != nil {
		return err
	}
	if err := endAttempt(ctx, tx, resolved.Declared.Attempt, resolved.End()); err != nil {
		return err
	}
	return e.beside.journal.Resolved(ctx, tx, resolved)
}
