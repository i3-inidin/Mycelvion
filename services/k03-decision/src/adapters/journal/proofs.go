// The steps of policy sets, read back from the evidence chain, and what K03 itself says there about them.

package journal

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/provenance"
)

// comparing is the purpose of what K03 does here when nobody has asked for it.
const comparing = "system.policy-sets"

// Follower finds the entries of a type that follow a mark, in all epochs; evidence.Reader does.
type Follower interface {
	After(
		ctx context.Context, kind string, mark evidence.Mark, take func(entry evidence.Stored) error,
	) (evidence.Mark, error)
}

// Proofs implements provenance.Chain for one history, which does not call Next twice at the same time.
type Proofs struct {
	chain   Writer
	entries Follower
	// mark is behind the last entry that was taken.
	mark evidence.Mark
}

// NewProofs returns the proofs of all steps so far.
func NewProofs(chain Writer, entries Follower) *Proofs {
	return &Proofs{chain: chain, entries: entries}
}

// Next implements provenance.Chain. An entry that cannot be read is an error, and it comes again: without
// it K03 could take rules for the ones in force that are not.
func (p *Proofs) Next(ctx context.Context, take func(proof provenance.Proof) error) error {
	if _, inCall := callctx.From(ctx); !inCall {
		var cancel context.CancelFunc
		ctx, cancel = callctx.With(ctx, callctx.NewCall(comparing))
		defer cancel()
	}
	var err error
	p.mark, err = p.entries.After(ctx, stepType, p.mark, func(entry evidence.Stored) error {
		step, err := stepOf(entry)
		if err == nil {
			err = take(step)
		}
		if err != nil {
			return fmt.Errorf("entry %d of epoch %d in the evidence chain: %w", entry.Sequence, entry.Epoch, err)
		}
		return nil
	})
	if errors.Is(err, evidence.ErrEpoch) {
		p.mark = evidence.Mark{}
		return provenance.ErrLost
	}
	return err
}

// Epoch implements provenance.Chain.
func (p *Proofs) Epoch() uint64 {
	return p.mark.Epoch()
}

// End implements provenance.Chain. The entry stands in the run of the switch, and its key is that of the
// switch: what a second instance says is the same entry, and if it says something else, K13 refuses it.
func (p *Proofs) End(ctx context.Context, begun provenance.Proof, version lifecycle.Version) error {
	call := callctx.NewCall(comparing)
	call.Run = begun.Run
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	_, err := p.chain.Write(ctx, evidence.Entry{Type: stepType, Key: "in-force:" + string(begun.Leaf), Fields: proof{
		Set: version.Set, Tier: version.Tier, Version: version.Number, Change: provenance.InForce,
		Switch: begun.Leaf, PolicyHash: version.Hash,
	}})
	return err
}

// stepOf returns the step that an entry is about.
func stepOf(entry evidence.Stored) (provenance.Proof, error) {
	var fields proof
	if err := json.Unmarshal(entry.Fields, &fields); err != nil {
		return provenance.Proof{}, err
	}
	if fields.Set == "" || fields.Version < 1 || fields.PolicyHash == "" {
		return provenance.Proof{}, errors.New("not the entry of a policy set")
	}
	return provenance.Proof{
		Leaf: entry.Leaf, Epoch: entry.Epoch, Run: entry.Run, Area: entry.Area, Person: entry.Principal,
		Set: fields.Set, Version: fields.Version, Change: fields.Change, Hash: fields.PolicyHash, Switch: fields.Switch,
	}, nil
}
