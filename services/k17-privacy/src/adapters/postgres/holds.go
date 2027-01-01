// The register of legal holds.

package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/holds"
)

const (
	insertHold = `INSERT INTO legal_hold (id, area, state, case_reference, holders, review_due, created)
VALUES ($1, $2, $3, $4, $5, $6, $7)`
	insertPersons = "INSERT INTO legal_hold_person (hold, person) SELECT $1::uuid, unnest($2::text[])"
	insertStep    = `INSERT INTO legal_hold_step (hold, number, change, person, at, justification)
VALUES ($1, $2, $3, $4, $5, $6)`
	updateHold = "UPDATE legal_hold SET state = $2, since = $3, review_due = $4 WHERE id = $1"

	// lockHold lets decisions about a hold come one after the other. The hold is read afterwards, so that
	// the decision sees the steps of whoever was first.
	lockHold = "SELECT id FROM legal_hold WHERE id = $1 AND area = $2 FOR UPDATE"

	selectHolds = `SELECT id::text, area, state, case_reference, holders, since, review_due,
  ARRAY(SELECT person FROM legal_hold_person WHERE hold = legal_hold.id ORDER BY person) AS persons,
  (SELECT jsonb_agg(jsonb_build_object('change', change, 'by', person, 'at', at, 'justification', justification)
    ORDER BY number) FROM legal_hold_step WHERE hold = legal_hold.id) AS steps
FROM legal_hold `
	holdOfArea  = selectHolds + "WHERE id = $1 AND area = $2"
	holdsOfArea = selectHolds + "WHERE area = $1 ORDER BY created DESC, id DESC"

	inForce = "state IN ('active', 'release_proposed')"
	keeping = `SELECT id::text, holders, since FROM legal_hold JOIN legal_hold_person ON hold = id
WHERE person = $1 AND ` + inForce + " ORDER BY since, id"

	// announce marks the holds with a review date that has passed, each date once.
	announce = "UPDATE legal_hold SET review_told = review_due WHERE " + inForce +
		" AND review_due <= $1 AND review_told IS DISTINCT FROM review_due RETURNING id::text, area, review_due"
	overdue = "SELECT count(*) FROM legal_hold WHERE " + inForce + " AND review_due <= $1"
)

// Holds is the register of legal holds.
type Holds struct{ Records }

// holdRow is a hold as it is stored. The texts are sealed.
type holdRow struct {
	ID        wire.ID
	Area      wire.Area
	State     holds.State
	Case      keys.Sealed
	Holders   []string
	Since     *time.Time
	ReviewDue time.Time
	Persons   []wire.Pseudonym
	Steps     []stepRow
}

// stepRow is a change of a hold as it is stored.
type stepRow struct {
	Change        holds.Change   `json:"change"`
	By            wire.Pseudonym `json:"by"`
	At            time.Time      `json:"at"`
	Justification *keys.Sealed   `json:"justification"`
}

// Propose keeps the proposal of a person. A repeated request gets the hold as it stands now.
func (h *Holds) Propose(
	ctx context.Context, request *server.Request, wanted holds.Hold, by wire.Pseudonym,
) (holds.Hold, error) {
	var made holds.Hold
	id, err := h.change(ctx, request, func(tx pgx.Tx) (id wire.ID, err error) {
		if made, err = wanted.Propose(by, h.Now()); err != nil {
			return "", err
		}
		reference, err := h.seal(ctx, made.Case, casePlace(made.ID))
		if err != nil {
			return "", err
		}
		_, err = tx.Exec(ctx, insertHold, string(made.ID), string(made.Area), string(made.State), reference,
			made.Holders, made.ReviewDue, made.Last().At)
		if err != nil {
			return "", err
		}
		if _, err := tx.Exec(ctx, insertPersons, string(made.ID), texts(made.Persons)); err != nil {
			return "", err
		}
		return made.ID, h.keepStep(ctx, tx, made)
	})
	if err != nil || made.ID != "" {
		return made, err
	}
	return h.Find(ctx, wanted.Area, id)
}

// Decide carries out a decision about a hold. A repeated request gets the hold as it stands now.
func (h *Holds) Decide(ctx context.Context, request *server.Request, order holds.Order) (holds.Hold, error) {
	var decided holds.Hold
	id, err := h.change(ctx, request, func(tx pgx.Tx) (wire.ID, error) {
		locked, err := tx.Exec(ctx, lockHold, string(order.Hold), string(order.Area))
		if err != nil {
			return "", err
		}
		if locked.RowsAffected() == 0 {
			return "", holds.ErrUnknown
		}
		stored, err := readHolds(ctx, tx, holdOfArea, string(order.Hold), string(order.Area))
		if err != nil {
			return "", err
		}
		found, err := h.read(ctx, stored[0])
		if err != nil {
			return "", err
		}
		if decided, err = found.Decide(order, h.Now()); err != nil {
			return "", err
		}
		_, err = tx.Exec(ctx, updateHold, string(decided.ID), string(decided.State), filled(decided.Since),
			decided.ReviewDue)
		if err != nil {
			return "", err
		}
		return decided.ID, h.keepStep(ctx, tx, decided)
	})
	if err != nil || decided.ID != "" {
		return decided, err
	}
	return h.Find(ctx, order.Area, id)
}

// keepStep adds the last change of a hold to its history and proves it. If it was a review, others hear of
// its outcome.
func (h *Holds) keepStep(ctx context.Context, tx pgx.Tx, hold holds.Hold) error {
	number, last := len(hold.Steps), hold.Last()
	sealed, err := h.seal(ctx, last.Justification, stepPlace(hold.ID, number))
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, insertStep, string(hold.ID), number, string(last.Change), string(last.By), last.At, sealed)
	if err != nil {
		return err
	}
	entry, err := h.Journal.Held(ctx, hold)
	if err != nil || !hold.Reviewed() {
		return err
	}
	return h.Journal.Reviewed(ctx, tx, hold, entry)
}

// Find returns a hold of an area, or holds.ErrUnknown.
func (h *Holds) Find(ctx context.Context, area wire.Area, id wire.ID) (holds.Hold, error) {
	found, err := h.list(ctx, holdOfArea, string(id), string(area))
	if err != nil {
		return holds.Hold{}, err
	}
	if len(found) == 0 {
		return holds.Hold{}, holds.ErrUnknown
	}
	return found[0], nil
}

// List returns all holds of an area, the newest first.
func (h *Holds) List(ctx context.Context, area wire.Area) ([]holds.Hold, error) {
	return h.list(ctx, holdsOfArea, string(area))
}

// Keeping returns the holds in force that name a person: only their ID, their holders and since when. It
// returns an error when the database can lack a hold: that none was found would then mean nothing.
func (h *Holds) Keeping(ctx context.Context, person wire.Pseudonym) (found []holds.Hold, err error) {
	err = h.Database.Read(ctx, func(tx pgx.Tx) error {
		if err := h.Comparison.checkHolds(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, keeping, string(person))
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (each holds.Hold, err error) {
			return each, row.Scan(&each.ID, &each.Holders, &each.Since)
		})
		return err
	})
	return found, err
}

// Review announces every hold whose review date has passed, once for each date. The notice says how many
// holds wait for somebody who looks at them.
func (h *Holds) Review(ctx context.Context) (notice string, err error) {
	waiting := 0
	err = h.Database.Write(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, announce, h.Now())
		if err != nil {
			return err
		}
		due, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (each holds.Hold, err error) {
			return each, row.Scan(&each.ID, &each.Area, &each.ReviewDue)
		})
		if err != nil {
			return err
		}
		for _, each := range due {
			if err := h.Journal.ReviewDue(ctx, tx, each); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, overdue, h.Now()).Scan(&waiting)
	})
	if err != nil || waiting == 0 {
		return "", err
	}
	return fmt.Sprintf("legal holds to review: %d", waiting), nil
}

// list returns holds with their texts.
func (h *Holds) list(ctx context.Context, statement string, arguments ...any) ([]holds.Hold, error) {
	var stored []holdRow
	err := h.Database.Read(ctx, func(tx pgx.Tx) (err error) {
		stored, err = readHolds(ctx, tx, statement, arguments...)
		return err
	})
	if err != nil {
		return nil, err
	}
	found := make([]holds.Hold, len(stored))
	for index, each := range stored {
		if found[index], err = h.read(ctx, each); err != nil {
			return nil, err
		}
	}
	return found, nil
}

// readHolds returns the rows of a statement that begins with selectHolds.
func readHolds(ctx context.Context, tx pgx.Tx, statement string, arguments ...any) ([]holdRow, error) {
	rows, err := tx.Query(ctx, statement, arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[holdRow])
}

// read returns a hold with its texts.
func (h *Holds) read(ctx context.Context, stored holdRow) (found holds.Hold, err error) {
	found = holds.Hold{
		ID: stored.ID, Area: stored.Area, State: stored.State, Persons: stored.Persons, Holders: stored.Holders,
		Since: value(stored.Since), ReviewDue: stored.ReviewDue, Steps: make([]holds.Step, len(stored.Steps)),
	}
	if found.Case, err = h.open(ctx, &stored.Case, casePlace(found.ID)); err != nil {
		return holds.Hold{}, err
	}
	for index, each := range stored.Steps {
		text, err := h.open(ctx, each.Justification, stepPlace(found.ID, index+1))
		if err != nil {
			return holds.Hold{}, err
		}
		found.Steps[index] = holds.Step{Change: each.Change, By: each.By, At: each.At, Justification: text}
	}
	return found, nil
}

// casePlace and stepPlace are where a sealed text belongs. It cannot be read anywhere else.
func casePlace(hold wire.ID) string { return fmt.Sprintf("legal-hold/%s/case", hold) }

func stepPlace(hold wire.ID, number int) string {
	return fmt.Sprintf("legal-hold/%s/step/%d", hold, number)
}
