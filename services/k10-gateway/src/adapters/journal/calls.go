// Calls to models in the evidence chain (K10 LLD 3.6).

package journal

import (
	"context"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/steps"
)

// modelType is the evidence type of calls to models.
const modelType = "f.model"

// Calls writes entries of the types f.model and t.step.
type Calls struct{ Chain *evidence.Writer }

// Begin implements calls.Chain.
func (c Calls) Begin(ctx context.Context, entry calls.Entry) (wire.EvidenceRef, error) {
	return c.Chain.Write(ctx, evidence.Entry{Type: modelType, Fields: entry})
}

// End implements calls.Chain. The key of an end is the entry that it belongs to, so K13 takes only one end
// for each.
func (c Calls) End(
	ctx context.Context, ends []calls.Entry, step *steps.Entry,
) ([]wire.EvidenceRef, error) {
	written := make([]evidence.Entry, 0, len(ends)+1)
	for _, entry := range ends {
		written = append(written, evidence.Entry{Type: modelType, Key: entry.RefersTo, Fields: entry})
	}
	if step != nil {
		written = append(written, evidence.Entry{Type: "t.step", Fields: step})
	}
	proofs, err := c.Chain.WriteAll(ctx, written)
	if err != nil && forToken(err) {
		return nil, fmt.Errorf("%w: %w", calls.ErrToken, err)
	}
	return proofs, err
}

// forToken reports whether a write can have failed because of the token behind the call: K02 gives none for it
// any more, or K13 does not take the one that K10 has, or K13 cannot check it. K13 says the last one with a
// code that can also mean something else. Then a second attempt changes nothing, because it has the same key.
func forToken(err error) bool {
	if failure, known := problem.As(err); known && failure.Provider == "k02" {
		return true
	}
	received, answered := client.Received(err)
	return answered && (received.Code == "k13.forbidden.identity" || received.Code == "k13.halted.provider")
}
