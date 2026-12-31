// Package postgres keeps attempts, declarations, referrals, executions and rule documents in the unit's own
// database (K11 LLD 3 and 4). It locks the attempts of a plan step before the rules of the domain decide about
// them, so several instances of the unit never give an attempt away twice.
//
// Rows are locked in the order attempt, referral, declaration, execution, so nobody waits in a circle.
package postgres

import (
	"context"
	"embed"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) {
	return fs.Sub(migrations, "migrations")
}

// Box encrypts what may not stand in the database as it is; keys.Box does.
type Box interface {
	Seal(ctx context.Context, value []byte, place string) (keys.Sealed, error)
	Open(ctx context.Context, sealed keys.Sealed, place string) ([]byte, error)
}

// Journal tells others what happens here. What it writes belongs to the transaction of the change, so the
// two cannot come apart.
type Journal interface {
	// Changed says that a referral waits for a person, or what has become of it.
	Changed(ctx context.Context, tx pgx.Tx, about referral.Referral) error
	// Refused says that a rule has denied a declaration.
	Refused(ctx context.Context, tx pgx.Tx, denied declaration.Declaration) error
	// Undecided proves that a referral has ended without a decision.
	Undecided(ctx context.Context, tx pgx.Tx, about referral.Referral) error
	// Ended proves how the attempt of a declaration has ended, and lets Notes keep the entry.
	Ended(ctx context.Context, tx pgx.Tx, last declaration.Declaration, ended declaration.End) error
	// Settled says and proves what became of an execution and with it of its attempt, lets Notes keep both
	// entries, and tells K16 whether the action counts.
	Settled(ctx context.Context, tx pgx.Tx, settled execution.Execution) error
	// Resolved does the same for an outcome that nobody knew at first, but K16 has counted the action by then.
	Resolved(ctx context.Context, tx pgx.Tx, resolved execution.Execution) error
	// Adopted proves that a version of a rule is in force, and lets Notes keep the entry.
	Adopted(ctx context.Context, tx pgx.Tx, adopted rulebook.Document) error
	// Prove brings everything into the evidence chain that waits for it.
	Prove(ctx context.Context) error
}

// Records keeps declarations, attempts and referrals. It implements declaration.Records.
type Records struct {
	// Now is the clock: time.Now outside of tests.
	Now func() time.Time

	database *store.Store
	box      Box
	journal  Journal
}

// NewRecords returns the records in a database that has the schema of Migrations.
func NewRecords(database *store.Store, box Box, journal Journal) *Records {
	return &Records{Now: time.Now, database: database, box: box, journal: journal}
}

// Begin implements declaration.Records.
func (r *Records) Begin(ctx context.Context, wish declaration.Declaration) (declaration.Declaration, error) {
	var found kept
	err := r.database.Write(ctx, func(tx pgx.Tx) error {
		beside, sealed, err := look(ctx, tx, wish)
		if err != nil {
			return err
		}
		admitted, err := wish.Admit(beside, r.Now())
		if err != nil {
			return err
		}
		found = kept{admitted, sealed}
		switch {
		case admitted.State != declaration.Open:
			return nil
		case beside.Known != nil:
			_, err = tx.Exec(ctx, nextRound, string(admitted.ID), admitted.Round, admitted.Until)
			return err
		}
		return insert(ctx, tx, admitted)
	})
	if store.Repeats(err, "declaration_once") {
		// The same key for another step at the same moment.
		return declaration.Declaration{}, declaration.ErrOtherRequest
	}
	if err != nil {
		return declaration.Declaration{}, err
	}
	return r.reveal(ctx, found)
}

// reveal opens the action token of a declaration for who has declared it, as long as it can be used.
func (r *Records) reveal(ctx context.Context, found kept) (declaration.Declaration, error) {
	made := found.Declaration
	if made.State != declaration.Allowed || found.token == nil || !r.Now().Before(made.Token.Expires) {
		return made, nil
	}
	text, err := r.box.Open(ctx, *found.token, tokenPlace(made.ID))
	if err != nil {
		return declaration.Declaration{}, err
	}
	made.Token.Text = string(text)
	return made, nil
}

// Stop implements declaration.Records.
func (r *Records) Stop(ctx context.Context, left declaration.Declaration) error {
	return r.database.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, endRound, string(left.ID), left.Round, r.Now())
		return err
	})
}

// End implements declaration.Records.
func (r *Records) End(ctx context.Context, decided declaration.Declaration, opened *referral.Referral) error {
	var token, content *keys.Sealed
	if decided.Token.Text != "" {
		sealed, err := r.box.Seal(ctx, []byte(decided.Token.Text), tokenPlace(decided.ID))
		if err != nil {
			return err
		}
		token = &sealed
	}
	if opened != nil {
		sealed, err := r.sealContent(ctx, *opened)
		if err != nil {
			return err
		}
		content = &sealed
	}
	return r.database.Write(ctx, func(tx pgx.Tx) error {
		if err := lockUsable(ctx, tx, decided.Attempt); err != nil {
			return err
		}
		if err := r.apply(ctx, tx, decided, opened, content); err != nil {
			return err
		}
		return finish(ctx, tx, decided, token, r.Now())
	})
}

// apply does what a decision means for the attempt and for the referral.
func (r *Records) apply(
	ctx context.Context, tx pgx.Tx, decided declaration.Declaration, opened *referral.Referral, content *keys.Sealed,
) error {
	switch asked := decided.Decision.Referral; {
	case decided.State == declaration.Denied:
		return r.refuse(ctx, tx, decided)
	case opened != nil:
		if err := ask(ctx, tx, *opened, *content); err != nil {
			return err
		}
		return r.journal.Changed(ctx, tx, *opened)
	case decided.State == declaration.Referred:
		return join(ctx, tx, asked, r.Now())
	case asked != "":
		return use(ctx, tx, asked, r.Now())
	}
	return nil
}

// refuse ends the attempt of a declaration that was denied. A rule that says no may have found an agent
// that somebody else steers, so K21 hears of it.
func (r *Records) refuse(ctx context.Context, tx pgx.Tx, denied declaration.Declaration) error {
	ended := declaration.End{
		Result: declaration.Refused, Reason: declaration.NotExecuted, Evidence: denied.Decision.StepEvidence,
		Params: denied.Params,
	}
	if err := endAttempt(ctx, tx, denied.Attempt, ended); err != nil {
		return err
	}
	if denied.Decision.Step != declaration.StepRules {
		return nil
	}
	return r.journal.Refused(ctx, tx, denied)
}

// Declaration implements declaration.Records.
func (r *Records) Declaration(ctx context.Context, id wire.ID) (declaration.Declaration, error) {
	var found kept
	err := r.database.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = one(ctx, tx, declarationByID, string(id))
		return err
	})
	return found.Declaration, err
}

// tokenPlace is where the action token of a declaration is sealed for.
func tokenPlace(id wire.ID) string { return "declaration/" + string(id) + "/token" }
