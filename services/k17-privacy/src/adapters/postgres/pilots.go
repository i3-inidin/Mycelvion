// The pilot mode of the areas (K17 LLD 5).

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/pilot"
)

const (
	// lockPilots lets changes come one after the other. Nobody who reads waits for them.
	lockPilots  = "LOCK TABLE pilot IN SHARE ROW EXCLUSIVE MODE"
	selectPilot = "SELECT groups, starts, ends FROM pilot WHERE area = $1"
	deletePilot = "DELETE FROM pilot WHERE area = $1"
	keepPilot   = `INSERT INTO pilot (area, groups, starts, ends) VALUES ($1, $2, $3, $4)
ON CONFLICT (area) DO UPDATE SET groups = excluded.groups, starts = excluded.starts, ends = excluded.ends`
	pilotsOver = "SELECT count(*) FROM pilot WHERE ends <= $1"
)

// Pilots keeps the pilot mode of every area.
type Pilots struct{ Records }

// Pilot returns the pilot mode of an area as it stands now.
func (p *Pilots) Pilot(ctx context.Context, area wire.Area) (found pilot.Pilot, err error) {
	err = p.Database.Read(ctx, func(tx pgx.Tx) error {
		setting, err := readPilot(ctx, tx, area)
		found = setting.At(p.Now())
		return err
	})
	return found, err
}

// Set puts a setting in the place of the one that the area has. The evidence chain has the change before it
// counts, and the same setting again is none.
func (p *Pilots) Set(ctx context.Context, area wire.Area, wanted pilot.Setting) (pilot.Pilot, error) {
	err := p.Database.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, lockPilots); err != nil {
			return err
		}
		before, err := readPilot(ctx, tx, area)
		if err != nil {
			return err
		}
		change := wanted.From(before)
		if change == pilot.Same {
			return nil
		}
		content, err := wire.Canonical(wanted)
		if err != nil {
			return err
		}
		if err := p.Journal.Configured(ctx, "pilot", string(change), wire.SHA256(content)); err != nil {
			return err
		}
		if !wanted.Enabled {
			_, err = tx.Exec(ctx, deletePilot, string(area))
			return err
		}
		_, err = tx.Exec(ctx, keepPilot, string(area), wanted.Groups, wanted.Start.Time, wanted.End.Time)
		return err
	})
	return wanted.At(p.Now()), err
}

// Look says how many pilots are over although nobody has ended them.
func (p *Pilots) Look(ctx context.Context) (notice string, err error) {
	count := 0
	err = p.Database.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, pilotsOver, p.Now()).Scan(&count)
	})
	if err != nil || count == 0 {
		return "", err
	}
	return fmt.Sprintf("over, and nobody has ended them: %d", count), nil
}

// readPilot reads the setting of an area, which is off if there is none.
func readPilot(ctx context.Context, tx pgx.Tx, area wire.Area) (pilot.Setting, error) {
	var groups []string
	var starts, ends time.Time
	err := tx.QueryRow(ctx, selectPilot, string(area)).Scan(&groups, &starts, &ends)
	if errors.Is(err, pgx.ErrNoRows) {
		return pilot.Setting{}, nil
	}
	return pilot.Setting{Enabled: true, Groups: groups, Start: wire.At(starts), End: wire.At(ends)}, err
}
