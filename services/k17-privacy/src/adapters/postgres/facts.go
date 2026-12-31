// The fact sheet of the installation (K17 LLD 4.2).

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/facts"
)

const (
	// lockSheet lets the instances of the unit compare one after the other. Nobody who reads waits for it.
	lockSheet   = "LOCK TABLE fact_sheet IN SHARE ROW EXCLUSIVE MODE"
	selectSheet = "SELECT content, hash, changed, checked FROM fact_sheet"
	sameSheet   = "UPDATE fact_sheet SET checked = greatest(checked, $1)"
	keepSheet   = `INSERT INTO fact_sheet (content, hash, changed, checked) VALUES ($1, $2, $3, $3)
ON CONFLICT (single) DO UPDATE SET content = excluded.content, hash = excluded.hash,
  changed = excluded.changed, checked = excluded.checked`
)

// Setup reads what the installation is set up to do; setup.Setup does.
type Setup interface {
	Read(ctx context.Context) (facts.Sheet, error)
}

// Facts keeps the fact sheet.
type Facts struct {
	Records
	Setup Setup
}

// Compare makes the sheet anew and keeps it if it reads differently, after the evidence chain has it. If a
// source does not answer, the sheet that is there stays with the time of its last comparison.
func (f *Facts) Compare(ctx context.Context) (notice string, err error) {
	// The sheet changes on the account of K17, even if somebody waits for the first one.
	ctx, cancel := callctx.With(ctx, callctx.NewCall("system.catalogues"))
	defer cancel()
	found, err := f.Setup.Read(ctx)
	if err != nil {
		return "", err
	}
	content, err := facts.Make(found).Content()
	if err != nil {
		return "", err
	}
	hash, now := wire.SHA256(content), f.Now()
	return "", f.Database.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, lockSheet); err != nil {
			return err
		}
		known, err := readSheet(ctx, tx)
		if err != nil {
			return err
		}
		if known != nil && known.Hash == hash {
			_, err := tx.Exec(ctx, sameSheet, now)
			return err
		}
		if err := f.Journal.Configured(ctx, "fact_sheet", "changed", hash); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, keepSheet, content, string(hash), now); err != nil {
			return err
		}
		return f.Journal.SheetChanged(ctx, tx, hash)
	})
}

// Sheet returns the fact sheet. If there is none yet, it is made now.
func (f *Facts) Sheet(ctx context.Context) (facts.Published, error) {
	found, err := f.kept(ctx)
	if err != nil {
		return facts.Published{}, err
	}
	if found == nil {
		if _, err := f.Compare(ctx); err != nil {
			return facts.Published{}, err
		}
		if found, err = f.kept(ctx); err != nil {
			return facts.Published{}, err
		}
	}
	if found == nil {
		return facts.Published{}, errors.New("there is no fact sheet although one was just made")
	}
	return *found, nil
}

// kept returns the sheet that is there, or nil.
func (f *Facts) kept(ctx context.Context) (found *facts.Published, err error) {
	err = f.Database.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = readSheet(ctx, tx)
		return err
	})
	return found, err
}

// readSheet reads the sheet; nil if there is none.
func readSheet(ctx context.Context, tx pgx.Tx) (*facts.Published, error) {
	var found facts.Published
	var content []byte
	var changed, checked time.Time
	err := tx.QueryRow(ctx, selectSheet).Scan(&content, &found.Hash, &changed, &checked)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(content, &found.Sheet); err != nil {
		return nil, fmt.Errorf("read the fact sheet: %w", err)
	}
	found.Changed, found.Checked = wire.At(changed), wire.At(checked)
	return &found, nil
}
