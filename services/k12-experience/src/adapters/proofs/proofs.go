// Package proofs writes into the evidence chain what K12 deletes, before it does so (K12 LLD 3.5 and 3.6).
package proofs

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/deletions"
)

// Deletions writes the entries of package deletions. When a step fails after its proof, a later attempt begins with
// the same proof. K13 takes that for a repeat only when the run is the same, too (K13 LLD 3.1), and every attempt
// has one of its own. So the entry gets the run that belongs to its step.
type Deletions struct {
	Chain *evidence.Writer
}

// Write writes the entry of a step and returns its place, also when it has been written before.
func (d Deletions) Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error) {
	if call, inRun := callctx.From(ctx); inRun {
		call.Run = deletions.Run(entry)
		own, cancel := callctx.With(ctx, call)
		defer cancel()
		ctx = own
	}
	return d.Chain.Write(ctx, entry)
}
