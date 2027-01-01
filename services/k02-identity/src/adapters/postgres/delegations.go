// Delegations for reading (K02 LLD 3.2 and part 5, 2).

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/names"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
)

// The statements that read delegations.
const (
	delegationColumns = `id, delegator, agent, area, scopes, reason_code, coalesce(task_ref, ''), mode, autonomy,
  valid_from, expires, review_due, sign_in_hash, signed_in, class, methods, idm_class, revoked_at,
  coalesce(revoked_reason, ''), evidence_sequence, evidence_hash, reason_text`
	selectDelegation = "SELECT " + delegationColumns + ", clock_timestamp() FROM delegation "

	delegationByID = selectDelegation + "WHERE id = $1"

	// notEnded leaves out what nothing brings back.
	notEnded = "revoked_at IS NULL AND expires > now()"
	// filtered lets through what a filter names, without regard to its reader.
	filtered = `WHERE area = $1 AND ($2::text = '' OR delegator = $2) AND ($3::text = '' OR agent = $3)
  AND (NOT $4 OR ` + notEnded + `) `
	// concerning is what somebody has delegated, or lets an agent do for which they answer.
	concerning = `(delegator = $5 OR agent IN
  (SELECT pseudonym FROM agent_definition WHERE owner = $5 OR responsible = $5))`

	delegationsFor = selectDelegation + filtered + "AND (NOT $6 OR " + concerning + `)
  AND id > $7::text COLLATE "C" ORDER BY id LIMIT $8`
	delegationsHidden = "SELECT EXISTS (SELECT FROM delegation " + filtered + "AND NOT " + concerning + ")"

	delegationsTo = selectDelegation + "WHERE delegator = $1 AND agent = ANY ($2) ORDER BY id"
)

// Delegations reads the delegations. It implements delegations.Records.
type Delegations struct {
	store *store.Store
	words *keys.Box
}

// NewDelegations returns the delegations in a database, and with what the words of people are sealed.
func NewDelegations(database *store.Store, words *keys.Box) *Delegations {
	return &Delegations{store: database, words: words}
}

// Delegation implements delegations.Records.
func (d *Delegations) Delegation(
	ctx context.Context, id wire.ID, reader wire.Pseudonym,
) (*delegations.Delegation, error) {
	found, err := d.read(ctx, reader, delegationByID, string(id))
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// Delegations implements delegations.Records.
func (d *Delegations) Delegations(
	ctx context.Context, filter delegations.Filter,
) ([]delegations.Delegation, error) {
	return d.read(ctx, filter.Reader, delegationsFor, string(filter.Area), string(filter.Delegator),
		string(filter.Agent), filter.Open, string(filter.Reader), filter.Concerned, string(filter.After),
		filter.Limit)
}

// Hidden implements delegations.Records.
func (d *Delegations) Hidden(ctx context.Context, filter delegations.Filter) (hidden bool, err error) {
	err = d.store.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, delegationsHidden, string(filter.Area), string(filter.Delegator),
			string(filter.Agent), filter.Open, string(filter.Reader)).Scan(&hidden)
	})
	return hidden, err
}

// To returns what a person has let agents do, always with their own words: whoever asks for their data gets all
// of it, or an error.
func (d *Delegations) To(
	ctx context.Context, person wire.Pseudonym, agents []wire.Pseudonym,
) ([]delegations.Delegation, error) {
	rows, err := d.rows(ctx, delegationsTo, string(person), list(agents))
	if err != nil {
		return nil, err
	}
	found := make([]delegations.Delegation, len(rows))
	for index, row := range rows {
		if row.Reason.Text, err = open(ctx, d.words, row); err != nil {
			return nil, err
		}
		found[index] = row.Delegation
	}
	return found, nil
}

// read returns what a query finds, with the words of a reason for the delegator alone. While their key is halted,
// a delegation says that they are withheld, because people want to end delegations above all then.
func (d *Delegations) read(
	ctx context.Context, reader wire.Pseudonym, query string, arguments ...any,
) ([]delegations.Delegation, error) {
	rows, err := d.rows(ctx, query, arguments...)
	if err != nil {
		return nil, err
	}
	found, halted := make([]delegations.Delegation, len(rows)), map[wire.KeyRef]bool{}
	for index, row := range rows {
		if row.words != nil && row.Delegator == reader {
			if err := d.show(ctx, &row, halted); err != nil {
				return nil, err
			}
		}
		found[index] = row.Delegation
	}
	return found, nil
}

// show opens the words of a delegation, or says that they are withheld. During a halt K18 gives the key a new
// version, which opens what came later; so halted remembers the versions, and K18 is asked once about each.
func (d *Delegations) show(ctx context.Context, row *delegationRow, halted map[wire.KeyRef]bool) error {
	sealed, err := row.sealed()
	if err != nil {
		return err
	}
	if !halted[sealed.Key] {
		row.Reason.Text, err = open(ctx, d.words, *row)
		halted[sealed.Key] = names.KeyHalted(err)
	}
	if row.Withheld = halted[sealed.Key]; row.Withheld {
		return nil
	}
	return err
}

// rows returns what a query finds. Words are opened after this transaction, because K18 may have to unwrap a key
// for them.
func (d *Delegations) rows(ctx context.Context, query string, arguments ...any) (found []delegationRow, err error) {
	err = d.store.Read(ctx, func(tx pgx.Tx) error {
		found, err = all(ctx, tx, delegationOf, query, arguments...)
		return err
	})
	return found, err
}

// delegationRow is a delegation as it is stored. The words of the reason are still sealed.
type delegationRow struct {
	delegations.Delegation
	words []byte
	// moment is when the row was read, or changed. When it was ended, cut is up to when its tokens are
	// worth nothing.
	moment, cut time.Time
}

// delegationOf reads a delegation from its row.
func delegationOf(row pgx.CollectableRow) (delegationRow, error) {
	var found delegationRow
	err := found.read(row)
	return found, err
}

// endedOf reads a delegation that was just ended.
func endedOf(row pgx.CollectableRow) (delegationRow, error) {
	var found delegationRow
	err := found.read(row, &found.cut)
	return found, err
}

// read reads the columns of a delegation, the time of the database, and what else the row has.
func (r *delegationRow) read(row pgx.CollectableRow, more ...any) error {
	var expires, signedIn time.Time
	var from, due, revoked *time.Time
	err := row.Scan(append([]any{
		&r.ID, &r.Delegator, &r.Agent, &r.Area, &r.Scopes, &r.Reason.Code, &r.Task, &r.Mode, &r.Autonomy,
		&from, &expires, &due, &r.SignIn.Assertion, &signedIn, &r.SignIn.Class, &r.SignIn.Methods, &r.IDM, &revoked,
		&r.RevokedReason, &r.Evidence.Sequence, &r.Evidence.Hash, &r.words, &r.moment,
	}, more...)...)
	r.Expires, r.SignIn.Time = wire.At(expires), wire.At(signedIn)
	r.From, r.ReviewDue, r.RevokedAt = maybe(from), maybe(due), maybe(revoked)
	r.State = r.StateAt(r.moment)
	return err
}

// maybe returns a time that may be missing; then it is zero.
func maybe(moment *time.Time) wire.Timestamp {
	if moment == nil {
		return wire.Timestamp{}
	}
	return wire.At(*moment)
}

// given returns a time for the database, which has nothing instead of zero.
func given(moment wire.Timestamp) *time.Time {
	if moment.IsZero() {
		return nil
	}
	return &moment.Time
}

// placeOf is where the words of a reason belong. Moved to another delegation, they cannot be opened.
func placeOf(id wire.ID) string { return "delegation/" + string(id) + "/reason" }

// seal returns the words of a reason as they are stored; without any it is nil.
func seal(ctx context.Context, words *keys.Box, about delegations.Delegation) ([]byte, error) {
	if about.Reason.Text == "" {
		return nil, nil
	}
	sealed, err := words.Seal(ctx, []byte(about.Reason.Text), placeOf(about.ID))
	if err != nil {
		return nil, err
	}
	return json.Marshal(sealed)
}

// sealed returns the words of a stored reason as they are sealed.
func (r *delegationRow) sealed() (keys.Sealed, error) {
	var sealed keys.Sealed
	if err := json.Unmarshal(r.words, &sealed); err != nil {
		return sealed, fmt.Errorf("reason of the delegation %s: %w", r.ID, err)
	}
	return sealed, nil
}

// open returns the words of a stored reason.
func open(ctx context.Context, words *keys.Box, row delegationRow) (string, error) {
	if row.words == nil {
		return "", nil
	}
	sealed, err := row.sealed()
	if err != nil {
		return "", err
	}
	opened, err := words.Open(ctx, sealed, placeOf(row.ID))
	return string(opened), err
}
