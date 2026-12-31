// Referrals, and what came to nothing before.

package postgres

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

const (
	insertReferral = `INSERT INTO referral (id, area, bound, state, created, expires, record, content)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
	selectReferral = "SELECT id::text, state, created, expires, record FROM referral "
	// referralsAbout finds the referrals about an action that wait or can still be used.
	referralsAbout = selectReferral + `
WHERE bound = $1 AND state IN ('pending', 'confirmed') AND NOT used AND expires > $2
ORDER BY created DESC, id DESC LIMIT 20`
	// joinReferral lets nobody decide a referral until the declaration is stored that joins it.
	joinReferral = "SELECT FROM referral WHERE id = $1 AND state = 'pending' AND expires > $2 FOR UPDATE"
	useReferral  = `UPDATE referral SET used = true
WHERE id = $1 AND state = 'confirmed' AND NOT used AND expires > $2`
)

// question is what a row has beside the columns by which referrals are found.
type question struct {
	Declaration wire.ID  `json:"declaration"`
	Run         wire.ID  `json:"run"`
	Bound       bound    `json:"bound"`
	Rules       []string `json:"rules"`
	Reasons     []string `json:"reasons"`
	// Validity is in seconds.
	Validity int64 `json:"validity"`
}

// bound is a referral.Bound with the names of its members in the database.
type bound struct {
	Params    wire.Hash      `json:"params"`
	Action    string         `json:"action"`
	Tool      string         `json:"tool"`
	Target    string         `json:"target"`
	Area      wire.Area      `json:"area"`
	Purpose   string         `json:"purpose"`
	Principal wire.Pseudonym `json:"principal"`
	Agent     wire.Pseudonym `json:"agent,omitzero"`
}

// hash returns the hash by which referrals about the same action are found.
func (b bound) hash() (string, error) {
	text, err := wire.Canonical(b)
	if err != nil {
		return "", fmt.Errorf("what a referral is bound to: %w", err)
	}
	return string(wire.SHA256(text)), nil
}

// content is what the person sees of the action.
type content struct {
	Parameters jsontext.Value `json:"parameters"`
	Facts      jsontext.Value `json:"facts"`
}

// contentPlace is where the content of a referral is sealed for.
func contentPlace(id wire.ID) string { return "referral/" + string(id) + "/content" }

// sealContent encrypts what the person sees.
func (r *Records) sealContent(ctx context.Context, opened referral.Referral) (keys.Sealed, error) {
	text, err := json.Marshal(content{opened.Parameters, opened.Facts})
	if err != nil {
		return keys.Sealed{}, fmt.Errorf("content of a referral: %w", err)
	}
	return r.box.Seal(ctx, text, contentPlace(opened.ID))
}

// ask stores a new referral.
func ask(ctx context.Context, tx pgx.Tx, opened referral.Referral, sealed keys.Sealed) error {
	about := bound(opened.Bound)
	hash, err := about.hash()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, insertReferral, string(opened.ID), string(about.Area), hash, string(opened.State),
		opened.Created, opened.Expires, question{
			Declaration: opened.Declaration, Run: opened.Run, Bound: about, Rules: opened.Rules,
			Reasons: opened.Reasons, Validity: int64(opened.Validity / time.Second),
		}, sealed)
	return err
}

// join adds a declaration to a referral that waits. When the person has just decided, the decision about
// the declaration comes too late: it would have been another one.
func join(ctx context.Context, tx pgx.Tx, id wire.ID, now time.Time) error {
	return changed(tx.Exec(ctx, joinReferral, string(id), now))
}

// use uses a confirmation up. It is good for one action token.
func use(ctx context.Context, tx pgx.Tx, id wire.ID, now time.Time) error {
	return changed(tx.Exec(ctx, useReferral, string(id), now))
}

// affected is the answer of the database to a statement.
type affected interface{ RowsAffected() int64 }

// changed returns ErrOvertaken when a statement has found nothing.
func changed(done affected, err error) error {
	if err == nil && done.RowsAffected() == 0 {
		return declaration.ErrOvertaken
	}
	return err
}

// Referrals implements declaration.Records. They come without parameters and facts.
func (r *Records) Referrals(ctx context.Context, about referral.Bound) ([]referral.Referral, error) {
	hash, err := bound(about).hash()
	if err != nil {
		return nil, err
	}
	var found []referral.Referral
	err = r.database.Read(ctx, func(tx pgx.Tx) error {
		found, err = findReferrals(ctx, tx, referralsAbout, hash, r.Now())
		return err
	})
	return found, err
}

// findReferrals returns the referrals that a statement finds.
func findReferrals(ctx context.Context, tx pgx.Tx, statement string, arguments ...any) ([]referral.Referral, error) {
	rows, err := tx.Query(ctx, statement, arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, readReferral)
}

// readReferral reads a row of selectReferral.
func readReferral(row pgx.CollectableRow) (referral.Referral, error) {
	var found referral.Referral
	var rest question
	err := row.Scan(&found.ID, &found.State, &found.Created, &found.Expires, &rest)
	found.Declaration, found.Run, found.Bound = rest.Declaration, rest.Run, referral.Bound(rest.Bound)
	found.Rules, found.Reasons = rest.Rules, rest.Reasons
	found.Validity = time.Duration(rest.Validity) * time.Second
	return found, err
}

// Earlier implements declaration.Records. Of a long history it returns the newest part.
func (r *Records) Earlier(ctx context.Context, before declaration.Declaration) ([]rulebook.Past, error) {
	var found []rulebook.Past
	err := r.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, earlier, string(before.Run), string(before.ID), mostPast)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (past rulebook.Past, err error) {
			err = row.Scan(&past.Action, &past.Target, &past.Params, &past.Ended, &past.Step)
			return past, err
		})
		return err
	})
	slices.Reverse(found)
	return found, err
}
