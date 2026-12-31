// Calls to models in the evidence chain (K10 LLD 3.6).

package journal

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/steps"
)

// Calls writes entries of the types f.model and t.step.
type Calls struct{ Chain *evidence.Writer }

// Prove implements calls.Chain.
func (c Calls) Prove(
	ctx context.Context, entries []calls.Entry, step *steps.Entry,
) ([]wire.EvidenceRef, error) {
	written := make([]evidence.Entry, 0, len(entries)+1)
	for _, entry := range entries {
		written = append(written, evidence.Entry{Type: "f.model", Fields: entry})
	}
	if step != nil {
		written = append(written, evidence.Entry{Type: "t.step", Fields: step})
	}
	return c.Chain.WriteAll(ctx, written)
}
