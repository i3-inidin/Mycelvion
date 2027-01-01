// Rows of attempts and declarations.

package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

const (
	insertAttempt = `INSERT INTO attempt (plan, step, number, token, expires) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT DO NOTHING`
	lockAttempts = `SELECT number, token::text, ending FROM attempt WHERE plan = $1 AND step = $2
ORDER BY number FOR UPDATE`
	lockAttempt = `SELECT ending IS NULL FROM attempt WHERE plan = $1 AND step = $2 AND number = $3
FOR UPDATE`
	setEnding = "UPDATE attempt SET ending = $4 WHERE plan = $1 AND step = $2 AND number = $3"
	setProof  = `UPDATE attempt SET ending = ending || jsonb_build_object('evidence', $4::jsonb)
WHERE plan = $1 AND step = $2 AND number = $3`

	selectDeclaration = `SELECT id::text, plan::text, step, number, caller, request, run::text, created, state,
  round, until, coalesce(referral::text, ''), record, token, (SELECT ending->'evidence' FROM attempt a
    WHERE (a.plan, a.step, a.number) = (declaration.plan, declaration.step, declaration.number)),
  coalesce((SELECT e.id::text FROM execution e WHERE e.declaration = declaration.id), '')
FROM declaration `
	declarationByID = selectDeclaration + "WHERE id = $1"
	// declarationsBeside finds those of an attempt and the one of the same request.
	declarationsBeside = selectDeclaration + `WHERE plan = $1 AND step = $2 AND number = $3
  OR caller = $4 AND request = $5`

	insertDeclaration = `INSERT INTO declaration (id, plan, step, number, caller, request, run, created, state,
  round, until, record) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`
	nextRound = "UPDATE declaration SET round = $2, until = $3 WHERE id = $1"
	endRound  = "UPDATE declaration SET until = $3 WHERE id = $1 AND round = $2 AND state = 'open'"
	// finishRound stores a decision, unless the time for it is over: then somebody else may have begun.
	finishRound = `UPDATE declaration SET state = $3, referral = nullif($4, '')::uuid, record = $5, token = $6
WHERE id = $1 AND round = $2 AND state = 'open' AND until > $7`

	// earlier finds what came to nothing in a run beside a declaration, the newest first. An action that K11
	// does not know has no parameters and says nothing to the rules. A second attempt that a guardian has blocked
	// ends without this result when the first one may have acted, so there the execution says it.
	earlier = `SELECT d.record->>'action', d.record->>'target', d.record->>'params',
  CASE WHEN d.state = 'executed' THEN 'blocked' ELSE d.state END, coalesce(d.record->'decision'->>'step', '')
FROM declaration d JOIN attempt a USING (plan, step, number) LEFT JOIN execution e ON e.declaration = d.id
WHERE d.run = $1 AND d.id <> $2 AND d.record ? 'params'
  AND (d.state IN ('denied', 'rejected') OR d.state = 'executed' AND
    (a.ending->>'result' = 'blocked' OR e.record ? 'block_reason'))
ORDER BY d.created DESC LIMIT $3`
)

// mostPast is how much of its history a run shows to the rules (RuleInput in k11.rulebook.v1).
const mostPast = 200

// kept is a declaration with its action token as it is stored.
type kept struct {
	declaration.Declaration

	token *keys.Sealed
}

// record is what a row has beside the columns by which declarations are found.
type record struct {
	StepToken   wire.ID          `json:"step_token"`
	StepEnds    time.Time        `json:"step_ends"`
	RetryOf     wire.EvidenceRef `json:"retry_of,omitzero"`
	Content     wire.Hash        `json:"content"`
	Area        wire.Area        `json:"area"`
	Purpose     string           `json:"purpose"`
	Principal   wire.Pseudonym   `json:"principal"`
	Acting      wire.Pseudonym   `json:"acting,omitzero"`
	Delegation  wire.ID          `json:"delegation,omitzero"`
	Action      string           `json:"action"`
	Tool        string           `json:"tool"`
	Target      string           `json:"target"`
	Params      wire.Hash        `json:"params,omitzero"`
	Decision    decision         `json:"decision,omitzero"`
	Reservation wire.ID          `json:"reservation,omitzero"`
	Token       wire.ID          `json:"token,omitzero"`
	TokenEnds   time.Time        `json:"token_ends,omitzero"`
}

// decision is a declaration.Decision with the names of its members in the database. What has none is not
// stored: Access and Limits are only for the entry of the decision, which is never written from a stored
// one, and StepEvidence stands with the attempt, which can also end later.
type decision struct {
	Result       rulebook.Result    `json:"result,omitzero"`
	Step         declaration.Step   `json:"step,omitzero"`
	Reason       declaration.Reason `json:"reason,omitzero"`
	Rules        []string           `json:"rules,omitempty"`
	Rulebook     string             `json:"rulebook,omitzero"`
	Facts        wire.Hash          `json:"facts,omitzero"`
	Access       wire.EvidenceRef   `json:"-"`
	Limits       wire.EvidenceRef   `json:"-"`
	Referral     wire.ID            `json:"referral,omitzero"`
	Evidence     wire.EvidenceRef   `json:"evidence,omitzero"`
	StepEvidence wire.EvidenceRef   `json:"-"`
}

// ending is a declaration.End with the names of its members in the database.
type ending struct {
	Result     declaration.Result `json:"result"`
	Reason     string             `json:"reason,omitzero"`
	Repeatable bool               `json:"repeatable,omitzero"`
	Evidence   wire.EvidenceRef   `json:"evidence,omitzero"`
	Action     string             `json:"action,omitzero"`
	Tool       string             `json:"tool,omitzero"`
	Params     wire.Hash          `json:"params,omitzero"`
}

// write returns the record of a declaration.
func write(from declaration.Declaration) record {
	return record{
		StepToken: from.StepToken, StepEnds: from.StepEnds, RetryOf: from.RetryOf, Content: from.Content,
		Area: from.Area, Purpose: from.Purpose, Principal: from.Principal, Acting: from.Acting,
		Delegation: from.Delegation, Action: from.Action, Tool: from.Tool, Target: from.Target,
		Params: from.Params, Decision: decision(from.Decision), Reservation: from.Reservation,
		Token: from.Token.ID, TokenEnds: from.Token.Expires,
	}
}

// read adds a record to a declaration that has what stands in the columns.
func (r record) read(into *declaration.Declaration) {
	into.StepToken, into.StepEnds, into.RetryOf, into.Content = r.StepToken, r.StepEnds, r.RetryOf, r.Content
	into.Area, into.Purpose, into.Principal, into.Acting = r.Area, r.Purpose, r.Principal, r.Acting
	into.Delegation, into.Action, into.Tool, into.Target = r.Delegation, r.Action, r.Tool, r.Target
	into.Params, into.Reservation = r.Params, r.Reservation
	into.Decision = declaration.Decision(r.Decision)
	into.Token = declaration.Token{ID: r.Token, Expires: r.TokenEnds}
}

// look adds the attempt of a wish when it is new, locks the attempts of its plan step, and returns what is
// known about them. With a known declaration comes its action token as it is stored.
func look(
	ctx context.Context, tx pgx.Tx, wish declaration.Declaration,
) (beside declaration.Beside, token *keys.Sealed, err error) {
	at := wish.Attempt
	_, err = tx.Exec(ctx, insertAttempt, string(at.Plan), at.Step, at.Number, string(wish.StepToken), wish.StepEnds)
	if err != nil {
		return beside, nil, err
	}
	rows, err := tx.Query(ctx, lockAttempts, string(at.Plan), at.Step)
	if err != nil {
		return beside, nil, err
	}
	attempts, err := pgx.CollectRows(rows, readAttempt)
	if err != nil {
		return beside, nil, err
	}
	for _, each := range attempts {
		switch each.Attempt.Number {
		case at.Number:
			beside.This = each
		case 1:
			beside.First = &each
		}
	}
	rows, err = tx.Query(ctx, declarationsBeside, string(at.Plan), at.Step, at.Number, wish.Caller, wish.Key)
	if err != nil {
		return beside, nil, err
	}
	others, err := pgx.CollectRows(rows, readDeclaration)
	for _, each := range others {
		if each.Caller == wish.Caller && each.Key == wish.Key {
			beside.Known, token = &each.Declaration, each.token
		} else {
			beside.Others = append(beside.Others, each.Declaration)
		}
	}
	return beside, token, err
}

// readAttempt reads a row of lockAttempts.
func readAttempt(row pgx.CollectableRow) (declaration.Seen, error) {
	var found declaration.Seen
	var ended *ending
	err := row.Scan(&found.Attempt.Number, &found.Token, &ended)
	if ended != nil {
		found.End = new(declaration.End(*ended))
	}
	return found, err
}

// lockUsable locks an attempt, or returns ErrOvertaken when it has ended in the meantime.
func lockUsable(ctx context.Context, tx pgx.Tx, at declaration.Attempt) error {
	var usable bool
	err := tx.QueryRow(ctx, lockAttempt, string(at.Plan), at.Step, at.Number).Scan(&usable)
	if err == nil && !usable {
		return declaration.ErrOvertaken
	}
	return err
}

// endAttempt stores how an attempt has ended.
func endAttempt(ctx context.Context, tx pgx.Tx, at declaration.Attempt, ended declaration.End) error {
	_, err := tx.Exec(ctx, setEnding, string(at.Plan), at.Step, at.Number, ending(ended))
	return err
}

// Notes keeps the entries that prove something, because others cite them.
type Notes struct{}

// End keeps the entry that proves the end of an attempt. A second attempt cites it.
func (Notes) End(ctx context.Context, tx pgx.Tx, at declaration.Attempt, entry wire.EvidenceRef) error {
	_, err := tx.Exec(ctx, setProof, string(at.Plan), at.Step, at.Number, entry)
	return err
}

// Outcome keeps the entry about the outcome of an execution. The answer to who has asked for it cites it.
func (Notes) Outcome(ctx context.Context, tx pgx.Tx, id wire.ID, entry wire.EvidenceRef) error {
	_, err := tx.Exec(ctx, setOutcomeProof, string(id), entry)
	return err
}

// one returns the declaration that a statement finds.
func one(ctx context.Context, tx pgx.Tx, statement string, arguments ...any) (kept, error) {
	rows, err := tx.Query(ctx, statement, arguments...)
	if err != nil {
		return kept{}, err
	}
	found, err := pgx.CollectExactlyOneRow(rows, readDeclaration)
	if errors.Is(err, pgx.ErrNoRows) {
		return kept{}, declaration.ErrUnknown
	}
	return found, err
}

// readDeclaration reads a row of selectDeclaration.
func readDeclaration(row pgx.CollectableRow) (kept, error) {
	var found kept
	var rest record
	var asked wire.ID
	var ended *wire.EvidenceRef
	err := row.Scan(&found.ID, &found.Attempt.Plan, &found.Attempt.Step, &found.Attempt.Number, &found.Caller,
		&found.Key, &found.Run, &found.Created, &found.State, &found.Round, &found.Until, &asked, &rest, &found.token,
		&ended, &found.Execution)
	rest.read(&found.Declaration)
	found.Decision.Referral = asked
	if ended != nil {
		found.Decision.StepEvidence = *ended
	}
	return found, err
}

// insert writes a new declaration.
func insert(ctx context.Context, tx pgx.Tx, made declaration.Declaration) error {
	at := made.Attempt
	_, err := tx.Exec(ctx, insertDeclaration, string(made.ID), string(at.Plan), at.Step, at.Number, made.Caller,
		made.Key, string(made.Run), made.Created, string(made.State), made.Round, made.Until, write(made))
	return err
}

// finish writes a decision, or returns ErrOvertaken when somebody else can have gone on already.
func finish(
	ctx context.Context, tx pgx.Tx, decided declaration.Declaration, token *keys.Sealed, now time.Time,
) error {
	done, err := tx.Exec(ctx, finishRound, string(decided.ID), decided.Round, string(decided.State),
		string(decided.Decision.Referral), write(decided), token, now)
	if err == nil && done.RowsAffected() == 0 {
		return declaration.ErrOvertaken
	}
	return err
}
