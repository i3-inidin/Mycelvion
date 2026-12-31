// Package proofs looks for gaps in the evidence chain: an entry that an answer names counts only when it is
// in the tree of a checkpoint that K13 has signed (K15 LLD 4.3, K13 LLD 4.1; contracts k13.checkpoints.v1
// and k13.evidence.v1).
package proofs

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// purpose is that of the calls, signing that of the keys of checkpoints in K18.
	purpose, signing = "system.component-state", "k13.checkpoint"
	// failure is what the runner reports when K13 does not answer. Nothing waits for an entry here, so it
	// is no halt.
	failure = "unavailable.provider"
	// timeout bounds one call.
	timeout = 5 * time.Second
	// apart is how far the clocks of two units may be apart.
	apart = 30 * time.Second
)

// Patience says how long somebody waits for the next checkpoint.
type Patience struct {
	// Pause is the time between two looks, and Most the time after which there is none.
	Pause, Most time.Duration
}

// Usual is the patience for a K13 that signs a checkpoint every minute (K13 LLD 4.1).
var Usual = Patience{Pause: 10 * time.Second, Most: 3 * time.Minute}

//go:embed generated/k13.checkpoints.v1.json
var contractText []byte

// Contract is the interface of the unit that signs checkpoints.
var Contract = contract.MustLoad(contractText)

// Checkpoints describes the unit that signs checkpoints for a client.
func Checkpoints(address string) client.Provider {
	return client.Provider{
		Workload: "k13-checkpoint", Address: address, Contract: Contract, Failure: failure, Timeout: timeout,
	}
}

// Entries describes the unit that has the entries for a client.
func Entries(address string) client.Provider {
	return client.Provider{
		Workload: "k13", Address: address, Contract: evidence.Contract, Failure: failure, Timeout: timeout,
	}
}

// Sources are what the proofs come from. None of the clients needs tokens: K15 asks for itself.
type Sources struct {
	// Checkpoints is a client for the provider Checkpoints, Entries one for Entries.
	Checkpoints, Entries *client.Client
	// Keys are the public ones of K18.
	Keys *keys.Service
}

// Chain is the evidence chain for somebody who believes only signatures.
type Chain struct {
	installation string
	from         Sources
	patience     Patience
	catalogue    *problem.Catalogue
}

// New returns the evidence chain of an installation.
func New(installation string, from Sources, patience Patience, catalogue *problem.Catalogue) *Chain {
	return &Chain{installation, from, patience, catalogue}
}

// signed is a checkpoint whose signatures are right.
type signed struct {
	checkpoint.Checkpoint
	epoch uint64
	// created is not covered by the signatures. It only says whether waiting still makes sense.
	created time.Time
}

// Missing returns the entries that cannot be proven. It waits for a checkpoint that must have all of them,
// if they exist.
func (c *Chain) Missing(ctx context.Context, entries []wire.EvidenceRef) ([]wire.EvidenceRef, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	ctx, end := callctx.With(ctx, callctx.NewCall(purpose))
	defer end()
	last := entries[0].Sequence
	for _, entry := range entries {
		last = max(last, entry.Sequence)
	}
	tree, err := c.covering(ctx, last)
	if err != nil {
		return nil, err
	}
	var missing []wire.EvidenceRef
	for _, entry := range entries {
		there, err := c.has(ctx, tree, entry)
		if err != nil {
			return nil, err
		}
		if !there {
			missing = append(missing, entry)
		}
	}
	return missing, nil
}

// covering returns the last checkpoint as soon as its tree reaches the place of an entry, or as soon as it
// was signed after now: K13 confirms an entry only when it is in the tree, so a later tree has it.
func (c *Chain) covering(ctx context.Context, place uint64) (signed, error) {
	begun := time.Now()
	for {
		last, found, err := c.latest(ctx)
		if err != nil {
			return signed{}, err
		}
		if found && (last.Size > place || last.created.After(begun.Add(apart))) {
			return last, nil
		}
		if time.Since(begun) > c.patience.Most {
			return signed{}, c.catalogue.New("unavailable.deadline", problem.WithCause(
				fmt.Errorf("no checkpoint with entry %d after %s", place, c.patience.Most)))
		}
		select {
		case <-ctx.Done():
			return signed{}, c.catalogue.New("unavailable.deadline", problem.WithCause(context.Cause(ctx)))
		case <-time.After(c.patience.Pause):
		}
	}
}

// latest returns the checkpoint that was signed last, if there is one.
func (c *Chain) latest(ctx context.Context) (signed, bool, error) {
	var last struct {
		Note    string         `json:"note"`
		Epoch   uint64         `json:"epoch"`
		Created wire.Timestamp `json:"created"`
	}
	_, err := c.from.Checkpoints.Call(ctx, "latestCheckpoint", client.Input{}, &last)
	if isUnknown(err) {
		return signed{}, false, nil
	}
	if err != nil {
		return signed{}, false, err
	}
	origin := checkpoint.Origin(c.installation, last.Epoch)
	said, _, err := checkpoint.OpenWith(ctx, c.from.Keys.Published(signing), []byte(last.Note), origin)
	if errors.Is(err, jose.ErrNoKeys) {
		return signed{}, false, err
	}
	if err != nil {
		return signed{}, false, c.catalogue.New("internal.bad_response",
			problem.WithCause(fmt.Errorf("the last checkpoint of K13: %w", err)))
	}
	return signed{said, last.Epoch, last.Created.Time}, true, nil
}

// has reports whether an entry stands at its place in a tree.
func (c *Chain) has(ctx context.Context, tree signed, entry wire.EvidenceRef) (bool, error) {
	if entry.Sequence >= tree.Size {
		return false, nil
	}
	var proof struct {
		Hashes []wire.Hash `json:"hashes"`
	}
	_, err := c.from.Entries.Call(ctx, "inclusionProof", client.Input{Query: url.Values{
		"epoch":    {strconv.FormatUint(tree.epoch, 10)},
		"sequence": {strconv.FormatUint(entry.Sequence, 10)},
		"size":     {strconv.FormatUint(tree.Size, 10)},
	}}, &proof)
	if isUnknown(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	err = tree.Includes(entry.Sequence, entry.Hash, proof.Hashes)
	if errors.Is(err, checkpoint.ErrProof) {
		return false, nil
	}
	return err == nil, err
}

// isUnknown reports whether K13 has answered that it does not have what was asked for.
func isUnknown(err error) bool {
	received, answered := client.Received(err)
	return answered && received.HasReason("invalid.not_found")
}
