// Executions beside their declarations (K11 LLD 4). A row says that an action may leave K11 before it can,
// and it changes once more when the outcome is known, or known to be lost.

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

const (
	executeDeclaration = "UPDATE declaration SET state = 'executed' WHERE id = $1 AND state = 'allowed'"
	insertExecution    = `INSERT INTO execution (id, declaration, caller, request, state, started, until, record,
  parameters) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
	// settleExecution stores the first outcome. Parameters stay only as long as nobody knows what became of
	// the action.
	settleExecution = `UPDATE execution SET state = $2::text, record = $3,
  parameters = CASE WHEN $2::text = 'unresolved' THEN parameters END WHERE id = $1 AND state = 'sending'`
	setOutcomeProof = "UPDATE execution SET evidence = $2 WHERE id = $1"

	selectExecution = `SELECT id::text, declaration::text, caller, request, state, started, until, record, evidence
FROM execution `
	executionByID       = selectExecution + "WHERE id = $1"
	executionOfRequest  = selectExecution + "WHERE caller = $1 AND request = $2"
	abandonedExecutions = selectExecution + "WHERE state = 'sending' AND until <= $1 ORDER BY until LIMIT $2"

	// denyAllowed takes a permission back. The action token goes with it.
	denyAllowed = `UPDATE declaration SET state = 'denied', record = $2, token = NULL
WHERE id = $1 AND state = 'allowed'`
)

// Executions keeps what becomes of allowed actions. It implements execution.Records and execution.Proofs.
type Executions struct {
	beside *Records
}

// NewExecutions returns the executions in the same database as the declarations.
func NewExecutions(beside *Records) *Executions { return &Executions{beside: beside} }

// course is what a row has beside the columns by which executions are found.
type course struct {
	Content   wire.Hash              `json:"content"`
	Guarantee installation.Guarantee `json:"guarantee"`
	Rulebook  string                 `json:"rulebook,omitzero"`
	Sent      wire.Hash              `json:"sent"`
	Receipt   jose.SignatureSet      `json:"receipt,omitzero"`
	// Statement is the hash of what the receipt says.
	Statement wire.Hash `json:"statement,omitzero"`
	Reason    string    `json:"reason,omitzero"`
	Reference string    `json:"reference,omitzero"`
	Status    string    `json:"status,omitzero"`
	Ended     time.Time `json:"ended,omitzero"`

	Guardian     string `json:"guardian,omitzero"`
	BlockReason  string `json:"block_reason,omitzero"`
	Contradicted bool   `json:"contradicted,omitzero"`
	Doubted      bool   `json:"doubted,omitzero"`
	ResolvedBy   string `json:"resolved_by,omitzero"`
}

// courseOf returns what is stored of an execution.
func courseOf(from execution.Execution) course {
	return course{
		Content: from.Content, Guarantee: from.Guarantee, Rulebook: from.Rulebook, Sent: from.Sent,
		Receipt: from.Receipt.Signed, Statement: from.Receipt.Hash, Reason: from.Reason,
		Reference: from.Reference, Status: from.Status, Ended: from.Ended,
		Guardian: from.Guardian, BlockReason: from.BlockReason, Contradicted: from.Contradicted,
		Doubted: from.Doubted, ResolvedBy: from.ResolvedBy,
	}
}

// read adds it to an execution that has what stands in the columns.
func (c course) read(into *execution.Execution) {
	into.Content, into.Guarantee, into.Rulebook, into.Sent = c.Content, c.Guarantee, c.Rulebook, c.Sent
	into.Receipt = execution.Receipt{Signed: c.Receipt, Hash: c.Statement}
	into.Reason, into.Reference, into.Status, into.Ended = c.Reason, c.Reference, c.Status, c.Ended
	into.Guardian, into.BlockReason = c.Guardian, c.BlockReason
	into.Contradicted, into.Doubted, into.ResolvedBy = c.Contradicted, c.Doubted, c.ResolvedBy
}

// parametersPlace is where the parameters of an execution are sealed for.
func parametersPlace(id wire.ID) string { return "execution/" + string(id) + "/parameters" }

// Declaration implements execution.Records.
func (e *Executions) Declaration(ctx context.Context, id wire.ID) (declaration.Declaration, error) {
	return e.beside.Declaration(ctx, id)
}

// Begin implements execution.Records.
func (e *Executions) Begin(ctx context.Context, begun execution.Execution) error {
	var parameters *keys.Sealed
	if begun.Parameters != nil {
		sealed, err := e.beside.box.Seal(ctx, begun.Parameters, parametersPlace(begun.ID))
		if err != nil {
			return err
		}
		parameters = &sealed
	}
	err := e.beside.database.Write(ctx, func(tx pgx.Tx) error {
		if err := lockUsable(ctx, tx, begun.Declared.Attempt); err != nil {
			return err
		}
		if err := changed(tx.Exec(ctx, executeDeclaration, string(begun.Declared.ID))); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, insertExecution, string(begun.ID), string(begun.Declared.ID), begun.Caller, begun.Key,
			string(begun.State), begun.Started, begun.Until, courseOf(begun), parameters)
		return err
	})
	if store.Repeats(err, "execution_once") {
		// The same key for another declaration at the same moment.
		return declaration.ErrOtherRequest
	}
	return allowedNoMore(err)
}

// allowedNoMore returns ErrState when somebody else was faster: before the action began, that means that it
// is not allowed any more.
func allowedNoMore(err error) error {
	if errors.Is(err, declaration.ErrOvertaken) {
		return declaration.ErrState
	}
	return err
}

// Settle implements execution.Records. It needs nobody but the database, because an outcome that is not
// stored is lost.
func (e *Executions) Settle(ctx context.Context, settled execution.Execution) (execution.Execution, error) {
	var stored execution.Execution
	err := e.beside.database.Write(ctx, func(tx pgx.Tx) error {
		at := settled.Declared.Attempt
		if err := lockUsable(ctx, tx, at); err != nil {
			return err
		}
		said, heard, err := blockOf(ctx, tx, settled)
		if err != nil {
			return err
		}
		stored = settled
		if heard {
			stored = settled.Against(said)
		}
		acted, err := firstMayHaveActed(ctx, tx, at)
		if err != nil {
			return err
		}
		if acted {
			stored = stored.Following()
		}
		err = changed(tx.Exec(ctx, settleExecution, string(stored.ID), string(stored.State), courseOf(stored)))
		if err != nil {
			return err
		}
		if err := endAttempt(ctx, tx, at, stored.End()); err != nil {
			return err
		}
		return e.beside.journal.Settled(ctx, tx, stored)
	})
	return stored, err
}

// Recant implements execution.Records.
func (e *Executions) Recant(ctx context.Context, denied declaration.Declaration) error {
	return allowedNoMore(e.beside.database.Write(ctx, func(tx pgx.Tx) error {
		if err := lockUsable(ctx, tx, denied.Attempt); err != nil {
			return err
		}
		if err := changed(tx.Exec(ctx, denyAllowed, string(denied.ID), write(denied))); err != nil {
			return err
		}
		return e.beside.refuse(ctx, tx, denied)
	}))
}

// Known implements execution.Records. It comes without the parameters: only a person who has to find out
// what became of the action sees them.
func (e *Executions) Known(ctx context.Context, caller, key string) (execution.Execution, bool, error) {
	found, err := e.find(ctx, executionOfRequest, caller, key)
	if err != nil || len(found) == 0 {
		return execution.Execution{}, false, err
	}
	return found[0], true, nil
}

// Abandoned implements execution.Records. The next call returns what is left of many.
func (e *Executions) Abandoned(ctx context.Context, now time.Time) ([]execution.Execution, error) {
	return e.find(ctx, abandonedExecutions, now, atOnce)
}

// Settled implements execution.Proofs.
func (e *Executions) Settled(ctx context.Context, id wire.ID) (outcome, step wire.EvidenceRef, err error) {
	if err := e.beside.journal.Prove(ctx); err != nil {
		return outcome, step, err
	}
	found, err := e.find(ctx, executionByID, string(id))
	if err != nil {
		return outcome, step, err
	}
	var none wire.EvidenceRef
	if len(found) == 0 || found[0].Evidence == none || found[0].StepEvidence == none {
		return none, none, fmt.Errorf("nothing proves an outcome of execution %s", id)
	}
	return found[0].Evidence, found[0].StepEvidence, nil
}

// find returns the executions that a statement finds, with their declarations.
func (e *Executions) find(ctx context.Context, statement string, arguments ...any) ([]execution.Execution, error) {
	var found []execution.Execution
	err := e.beside.database.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = executionsOf(ctx, tx, statement, arguments...)
		return err
	})
	return found, err
}

// executionsOf does the same in a transaction that has begun.
func executionsOf(ctx context.Context, tx pgx.Tx, statement string, arguments ...any) ([]execution.Execution, error) {
	rows, err := tx.Query(ctx, statement, arguments...)
	if err != nil {
		return nil, err
	}
	found, err := pgx.CollectRows(rows, readExecution)
	if err != nil {
		return nil, err
	}
	for index := range found {
		declared, err := one(ctx, tx, declarationByID, string(found[index].Declared.ID))
		if err != nil {
			return nil, err
		}
		found[index].Declared = declared.Declaration
		found[index].StepEvidence = declared.Decision.StepEvidence
	}
	return found, nil
}

// readExecution reads a row of selectExecution. Of its declaration it knows the ID.
func readExecution(row pgx.CollectableRow) (execution.Execution, error) {
	var found execution.Execution
	var rest course
	var proof *wire.EvidenceRef
	err := row.Scan(&found.ID, &found.Declared.ID, &found.Caller, &found.Key, &found.State, &found.Started,
		&found.Until, &rest, &proof)
	rest.read(&found)
	if proof != nil {
		found.Evidence = *proof
	}
	return found, err
}
