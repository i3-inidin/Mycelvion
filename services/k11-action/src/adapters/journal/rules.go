// Rules that come into force (K11 LLD 3.2).

package journal

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// edition is a version of a rule with the names of its members in the outbox.
type edition struct {
	Rule    string `json:"rule"`
	Version int    `json:"version"`
}

// Adopted proves that a version of a rule of the product is in force, and lets Notes keep the entry. Nobody
// has asked for that, so it is a run of its own.
func (j *Journal) Adopted(ctx context.Context, tx pgx.Tx, adopted rulebook.Document) error {
	return j.prove(ctx, tx, waiting{
		Type: ruleChanged, Purpose: rulebook.OwnAccount, Run: wire.NewID(),
		Enacts: &edition{adopted.ID, adopted.Version},
	}, map[string]any{
		"rule": adopted.ID, "version": adopted.Version, "tier": adopted.Tier, "change": adopted.State,
		"document_hash": adopted.Hash,
	})
}
