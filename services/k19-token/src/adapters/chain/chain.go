// Package chain reads what K19 has proven about its tokens (K19 LLD 6; evidence types h.token.*).
package chain

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/epochs"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
)

// Chain implements epochs.Chain.
type Chain struct{ entries *evidence.Reader }

// New returns the chain. The reader is the one for the entries of K19.
func New(entries *evidence.Reader) *Chain { return &Chain{entries} }

// Proven implements epochs.Chain. It reads all epochs of the evidence chain: a token that was issued before a loss
// is still in the hands of somebody.
func (c *Chain) Proven(ctx context.Context, since time.Time) (epochs.Proven, error) {
	var found epochs.Proven
	err := each(ctx, c.entries, "h.token.issued", since, func(issued epochs.Issued) {
		found.Issued = append(found.Issued, issued)
		found.Epoch = max(found.Epoch, issued.Epoch)
	})
	if err != nil {
		return epochs.Proven{}, err
	}
	err = each(ctx, c.entries, "h.token.consumed", since, func(asked use) {
		if asked.Result == ledger.Consumed {
			found.Consumed = append(found.Consumed, asked.ID)
		}
	})
	if err != nil {
		return epochs.Proven{}, err
	}
	err = each(ctx, c.entries, "h.token.revoked", since, func(taken end) {
		found.Epoch, found.Revision = max(found.Epoch, taken.Epoch), max(found.Revision, taken.Revision)
	})
	if err != nil {
		return epochs.Proven{}, err
	}
	// Read last, so an epoch that begins during the reading is not missed.
	found.Chain, err = c.entries.Epoch(ctx, "h.token.issued")
	if err != nil {
		return epochs.Proven{}, err
	}
	return found, nil
}

// use is an entry about the use of a token. Only one with the result consumed says that it was used.
type use struct {
	ID     wire.ID      `json:"jti"`
	Result ledger.State `json:"result"`
}

// end is an entry about a revocation. Both numbers are missing in one about a token that was replaced.
type end struct {
	Epoch    int64 `json:"epoch"`
	Revision int64 `json:"revision"`
}

// each gives take the fields of every entry of a type since a time.
func each[T any](
	ctx context.Context, entries *evidence.Reader, kind string, since time.Time, take func(fields T),
) error {
	return entries.Since(ctx, kind, since, func(entry evidence.Stored) error {
		var fields T
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			return fmt.Errorf("entry %d of the type %s: %w", entry.Sequence, kind, err)
		}
		take(fields)
		return nil
	})
}
