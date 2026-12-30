// Calls to models in the evidence chain (K10 LLD 3.6).

package journal

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
)

// Calls writes entries of the type f.model.
type Calls struct{ Chain *evidence.Writer }

// Prove implements calls.Chain.
func (c Calls) Prove(ctx context.Context, entries []calls.Entry) ([]wire.EvidenceRef, error) {
	written := make([]evidence.Entry, len(entries))
	for index, entry := range entries {
		written[index] = evidence.Entry{Type: "f.model", Fields: entry}
	}
	return c.Chain.WriteAll(ctx, written)
}
