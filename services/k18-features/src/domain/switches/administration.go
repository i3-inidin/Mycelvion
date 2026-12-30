// What people see of the switches and do with them (K18 LLD part 2, 4). Whether they may is asked
// before.

package switches

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Administration carries out what people have decided.
type Administration struct {
	board   *Switchboard
	records Records
	texts   Texts
}

// NewAdministration returns the administration of a switchboard.
func NewAdministration(board *Switchboard, records Records, texts Texts) *Administration {
	return &Administration{board, records, texts}
}

// States returns the newest change of every feature that somebody has switched in an area.
func (a *Administration) States(ctx context.Context, features []string, area wire.Area) ([]Record, error) {
	found, err := a.records.Records(ctx, features, []wire.Area{area})
	if err != nil {
		return nil, err
	}
	return a.open(ctx, latest(found))
}

// History returns every change of a feature in an area, the newest first.
func (a *Administration) History(ctx context.Context, feature string, area wire.Area) ([]Record, error) {
	found, err := a.records.Records(ctx, []string{feature}, []wire.Area{area})
	if err != nil {
		return nil, err
	}
	return a.open(ctx, found)
}

// Order is what a person wants to have changed.
type Order struct {
	Feature string
	Areas   []wire.Area
	Person  wire.Pseudonym
	Reason  string
}

// Deactivate switches a feature off, at once. An area where somebody has switched it off before stays
// as it is. It returns the newest change in every area.
func (a *Administration) Deactivate(ctx context.Context, order Order) ([]Record, error) {
	reason, err := a.texts.Seal(ctx, order.Reason)
	if err != nil {
		return nil, err
	}
	var made []Record
	err = a.board.change(ctx, func(now *session) error {
		found, err := now.book.Records(ctx, []string{order.Feature}, order.Areas)
		if err != nil {
			return err
		}
		if rest := without(order.Areas, Off, latest(found)); len(rest) > 0 {
			entry := Entry{Feature: order.Feature, Areas: rest, Kind: Deactivated}
			if err := now.prove(ctx, entry, Decision{order.Person, reason}); err != nil {
				return err
			}
			if found, err = now.book.Records(ctx, []string{order.Feature}, order.Areas); err != nil {
				return err
			}
		}
		made = latest(found)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.open(ctx, made)
}

// without returns the areas in which nobody has brought a feature into a state yet.
func without(areas []wire.Area, state State, states []Record) []wire.Area {
	return slices.DeleteFunc(slices.Clone(areas), func(area wire.Area) bool {
		return slices.ContainsFunc(states, func(one Record) bool { return one.Area == area && one.State == state })
	})
}

// open fills in the reasons.
func (a *Administration) open(ctx context.Context, records []Record) ([]Record, error) {
	for index := range records {
		reason, err := a.texts.Open(ctx, records[index].Kept)
		if err != nil {
			return nil, err
		}
		records[index].Reason = reason
	}
	return records, nil
}
