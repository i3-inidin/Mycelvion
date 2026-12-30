// Package journal proves in the evidence chain what K21 does (K21 LLD 2 and 2.1).
package journal

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
)

// Journal proves changes.
type Journal struct {
	chain *evidence.Writer
}

// New returns the journal.
func New(chain *evidence.Writer) *Journal {
	return &Journal{chain: chain}
}

// Rules proves which versions of rules begin or retire, all of them or none.
func (j *Journal) Rules(ctx context.Context, changes []rules.InForce) error {
	entries := make([]evidence.Entry, len(changes))
	for index, each := range changes {
		content, err := wire.Canonical(each.Rule)
		if err != nil {
			return err
		}
		entries[index] = evidence.Entry{Type: "k21.rule", Fields: map[string]any{
			"rule": each.Rule.ID, "version": each.Version, "state": each.State, "origin": each.Origin,
			"content_hash": wire.SHA256(content),
		}}
	}
	_, err := j.chain.WriteAll(ctx, entries)
	return err
}
