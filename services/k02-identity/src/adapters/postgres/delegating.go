// How delegations begin and end in the database (K02 LLD part 5, 2).

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// The statements that change delegations. Whoever ends several locks them in the order of their
// identifiers, after the person or the agent because of whom they end; so nobody waits in a circle.
const (
	receivingAgent = agentByID + " FOR SHARE"

	// A token carries whole seconds.
	freshSignIn = `SELECT s.assertion_hash, s.signed_in, s.class, s.methods, p.issuer
FROM session s JOIN person p ON p.pseudonym = s.person
WHERE s.person = $1 AND date_trunc('second', s.signed_in) = $2 AND s.assertion_hash IS NOT NULL
  AND s.signed_in > clock_timestamp() - make_interval(secs => $3) AND s.ends > now()
ORDER BY s.id LIMIT 1`

	insertDelegation = `INSERT INTO delegation (id, delegator, agent, area, scopes, reason_code, reason_text,
  task_ref, mode, autonomy, valid_from, expires, review_due, sign_in_hash, signed_in, class, methods, idm_class,
  evidence_sequence, evidence_hash)
VALUES ($1, $2, $3, $4, $5, $6, $7, nullif($8::text, ''), $9, $10, $11, $12, $13, $14, $15, $16, $17, $18,
  $19, $20)`

	lockDelegations = "SELECT id FROM delegation WHERE " + notEnded + " AND "
	inOrder         = " ORDER BY id FOR UPDATE"
	lockOne         = lockDelegations + "id = $1" + inOrder
	lockOfAgent     = lockDelegations + "agent = $1" + inOrder
	lockOfPerson    = lockDelegations + "delegator = $1" + inOrder
	lockElsewhere   = lockDelegations + "delegator = $1 AND area <> ALL ($2)" + inOrder

	endDelegations = `WITH cut AS MATERIALIZED (SELECT clock_timestamp() AS moment, ` + cutOffTime + ` AS before)
UPDATE delegation SET revoked_at = cut.moment, revoked_reason = $2 FROM cut WHERE id = ANY ($1)
RETURNING ` + delegationColumns + ", cut.moment, cut.before"
	cutOffDelegations = `INSERT INTO revocation (kind, id, revoked_before)
SELECT 'delegation', unnest($1::text[]), $2::timestamptz`

	proveDelegation = "UPDATE delegation SET evidence_sequence = $2, evidence_hash = $3 WHERE id = $1"
	clearReasons    = "UPDATE delegation SET reason_text = NULL, task_ref = NULL WHERE delegator = $1"
)

// Receiver implements delegations.Book.
func (b *book) Receiver(ctx context.Context, agent wire.Pseudonym) (*agents.Definition, error) {
	return one(ctx, b.tx, agentOf, receivingAgent, string(agent))
}

// SignedIn implements delegations.Book.
func (b *book) SignedIn(
	ctx context.Context, person wire.Pseudonym, at time.Time, age time.Duration,
) (*delegations.Proof, error) {
	return one(ctx, b.tx, func(row pgx.CollectableRow) (proof delegations.Proof, err error) {
		var signedIn time.Time
		err = row.Scan(&proof.Assertion, &signedIn, &proof.Class, &proof.Methods, &proof.Issuer)
		proof.Time = wire.At(signedIn)
		return proof, err
	}, freshSignIn, string(person), at, age.Seconds())
}

// Delegate implements delegations.Book.
func (b *book) Delegate(
	ctx context.Context, made delegations.Delegation,
) (delegations.Delegation, error) {
	words, err := seal(ctx, b.words, made)
	if err != nil {
		return delegations.Delegation{}, err
	}
	record, err := journal.OfDelegation(made)
	if err != nil {
		return delegations.Delegation{}, err
	}
	if made.Evidence, err = b.journal.Prove(ctx, b.tx, record); err != nil {
		return delegations.Delegation{}, err
	}
	_, err = b.tx.Exec(ctx, insertDelegation, string(made.ID), string(made.Delegator), string(made.Agent),
		string(made.Area), made.Scopes, made.Reason.Code, words, made.Task, string(made.Mode), string(made.Autonomy),
		given(made.From), made.Expires.Time, given(made.ReviewDue), string(made.SignIn.Assertion),
		made.SignIn.Time.Time, made.SignIn.Class, list(made.SignIn.Methods), string(made.IDM),
		made.Evidence.Sequence, string(made.Evidence.Hash))
	return made, err
}

// Revoke implements delegations.Book.
func (b *book) Revoke(ctx context.Context, id wire.ID, why delegations.End) error {
	ended, err := endThose(ctx, b.tx, why, lockOne, string(id))
	if err != nil || len(ended) == 0 {
		return err
	}
	// The person who asks for it is named by their token.
	ended[0].Person = ""
	proof, err := b.journal.Prove(ctx, b.tx, ended[0])
	if err != nil {
		return err
	}
	_, err = b.tx.Exec(ctx, proveDelegation, string(id), proof.Sequence, string(proof.Hash))
	return err
}

// endOf ends everything that an agent may do for others, because it is retired.
func (b *book) endOf(ctx context.Context, agent wire.Pseudonym) error {
	ended, err := endThose(ctx, b.tx, delegations.AgentRetired, lockOfAgent, string(agent))
	if err != nil {
		return err
	}
	return putAll(ctx, b.tx, b.journal, ended)
}

// follow ends the delegations that a person must not have any more after a change: all when they have left,
// and those of an area that is not theirs any more. For somebody who is suspended they stay, because K03
// allows nothing in the name of this person anyway.
func (d *Directory) follow(ctx context.Context, tx pgx.Tx, saved directory.Person) error {
	var ended []journal.Record
	var err error
	switch person := string(saved.Pseudonym); saved.State {
	case directory.Deprovisioned:
		ended, err = endThose(ctx, tx, delegations.Deprovisioned, lockOfPerson, person)
	case directory.Active:
		ended, err = endThose(ctx, tx, delegations.AreaChange, lockElsewhere, person, list(saved.Areas))
	}
	if err != nil {
		return err
	}
	return putAll(ctx, tx, d.journal, ended)
}

// putAll adds the records of what K02 has ended by itself. That takes effect at once; the entries follow.
func putAll(ctx context.Context, tx pgx.Tx, changes *journal.Journal, records []journal.Record) error {
	for _, record := range records {
		if err := changes.Put(ctx, tx, record); err != nil {
			return err
		}
	}
	return nil
}

// EraseDelegations ends what somebody lets agents do whose data is erased, and takes their words and tasks
// away, also those of ended delegations. The caller proves the records in the same transaction.
func EraseDelegations(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) ([]journal.Record, error) {
	ended, err := endThose(ctx, tx, delegations.Erasure, lockOfPerson, string(person))
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, clearReasons, string(person))
	return ended, err
}

// endThose ends the delegations that a query finds, puts them on the list of what was cut off, and returns
// their records.
func endThose(
	ctx context.Context, tx pgx.Tx, why delegations.End, query string, arguments ...any,
) ([]journal.Record, error) {
	found, err := all(ctx, tx, pgx.RowTo[string], query, arguments...)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	ended, err := all(ctx, tx, endedOf, endDelegations, found, string(why))
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, cutOffDelegations, found, ended[0].cut); err != nil {
		return nil, err
	}
	records := make([]journal.Record, len(ended))
	for index, row := range ended {
		if records[index], err = journal.OfDelegationEnd(row.Delegation, row.cut); err != nil {
			return nil, err
		}
	}
	return records, nil
}
