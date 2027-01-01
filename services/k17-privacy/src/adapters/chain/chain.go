// Package chain gets the entries of K17 back from the evidence chain, with the proof that each stands in
// the tree of a signed checkpoint (contracts k13.evidence.v1 and k13.checkpoints.v1, K13 LLD 2.1, 4 and 5).
// Others will check these proofs without K17, so it checks them itself before it hands them on.
package chain

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/proof"
)

// signs is the purpose of the keys that sign checkpoints.
const signs = "k13.checkpoint"

//go:embed generated/k13.checkpoints.v1.json
var text []byte

// Contract is k13.checkpoints.v1.
var Contract = contract.MustLoad(text)

// errElsewhere is returned for an entry that the current tree does not have at its place.
var errElsewhere = errors.New("the tree does not have the entry at its place")

// Provider describes the unit of K13 that signs checkpoints.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k13-checkpoint", Address: address, Contract: Contract, Failure: "halted.evidence",
	}
}

// Keys publishes verification keys; keys.Service does.
type Keys interface {
	Published(purpose string) jose.Keys
}

// Chain reads the evidence chain. It implements proof.Chain.
type Chain struct {
	// Entries is a client for evidence.Provider, and Checkpoints one for Provider.
	Entries, Checkpoints *client.Client
	Keys                 Keys
	Catalogue            *problem.Catalogue
	// Installation is part of the name of the tree.
	Installation string
}

// head is the checkpoint to which all proofs lead.
type head struct {
	checkpoint.Checkpoint

	epoch uint64
	text  jsontext.Value
	keys  jose.KeySet
}

// Prove returns entries of K17 with their proofs. After a restore of K13 the current tree begins anew: what
// it does not have stands in an earlier epoch. In the first epoch there is no such excuse.
func (c *Chain) Prove(ctx context.Context, places []wire.EvidenceRef) (proof.Evidence, error) {
	last, err := c.last(ctx)
	if err != nil {
		return proof.Evidence{}, err
	}
	found := proof.Evidence{Checkpoint: last.text, Keys: last.keys}
	for _, place := range places {
		entry, err := c.entry(ctx, last, place)
		if errors.Is(err, errElsewhere) && last.epoch > 1 {
			found.Earlier = append(found.Earlier, place)
			continue
		}
		if err != nil {
			return proof.Evidence{}, err
		}
		found.Entries = append(found.Entries, entry)
	}
	slices.SortFunc(found.Entries, func(a, b proof.Entry) int { return cmp.Compare(a.Sequence, b.Sequence) })
	return found, nil
}

// Began returns when the evidence chain of the installation began. The zero time says that a loss has left nothing of
// its beginning, so nobody knows.
func (c *Chain) Began(ctx context.Context) (time.Time, error) {
	var said struct {
		Time wire.Timestamp `json:"time"`
	}
	_, err := c.Entries.Call(ctx, "getBeginning", client.Input{}, &said)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return time.Time{}, nil
	}
	return said.Time.Time, err
}

// last returns the newest checkpoint. Only what its note says counts, and both signatures under it.
func (c *Chain) last(ctx context.Context) (head, error) {
	var said struct {
		Note  string    `json:"note"`
		Epoch uint64    `json:"epoch"`
		Size  uint64    `json:"size"`
		Root  wire.Hash `json:"root"`
	}
	answer, err := c.Checkpoints.Call(ctx, "latestCheckpoint", client.Input{}, &said)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return head{}, proof.ErrEarly
	}
	if err != nil {
		return head{}, err
	}
	origin := checkpoint.Origin(c.Installation, said.Epoch)
	signed, by, err := checkpoint.OpenWith(ctx, c.Keys.Published(signs), []byte(said.Note), origin)
	if errors.Is(err, jose.ErrNoKeys) {
		return head{}, err
	}
	if err != nil {
		return head{}, c.unusable(err)
	}
	set, err := jose.NewKeySet(by...)
	if err != nil {
		return head{}, c.unusable(err)
	}
	if signed.Size != said.Size || signed.Root != said.Root {
		return head{}, c.unusable(errors.New("the checkpoint is not that of its note"))
	}
	return head{Checkpoint: signed, epoch: said.Epoch, text: answer.Body, keys: set}, nil
}

// entry returns the entry at a place with its proof, or errElsewhere.
func (c *Chain) entry(ctx context.Context, last head, place wire.EvidenceRef) (proof.Entry, error) {
	sequence, epoch := strconv.FormatUint(place.Sequence, 10), strconv.FormatUint(last.epoch, 10)
	stored, err := c.Entries.Call(ctx, "getEntry", client.Input{
		Path: map[string]string{"sequence": sequence}, Query: url.Values{"epoch": {epoch}},
	}, nil)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return proof.Entry{}, c.missing(place)
	}
	if err != nil {
		return proof.Entry{}, err
	}
	named, content, err := leaves(stored.Body)
	if err != nil {
		return proof.Entry{}, c.unusable(err)
	}
	if named != place.Hash {
		return proof.Entry{}, c.missing(place)
	}
	if place.Sequence >= last.Size {
		return proof.Entry{}, proof.ErrEarly
	}
	var made struct {
		Hashes []wire.Hash `json:"hashes"`
	}
	_, err = c.Entries.Call(ctx, "inclusionProof", client.Input{Query: url.Values{
		"epoch": {epoch}, "sequence": {sequence}, "size": {strconv.FormatUint(last.Size, 10)},
	}}, &made)
	if err != nil {
		return proof.Entry{}, err
	}
	if err := last.Includes(place.Sequence, place.Hash, made.Hashes); err != nil {
		return proof.Entry{}, c.unusable(fmt.Errorf("entry %d: %w", place.Sequence, err))
	}
	return proof.Entry{
		EvidenceRef: place, Text: stored.Body, Inclusion: made.Hashes, Withheld: content != place.Hash,
	}, nil
}

// leaves returns the leaf that K13 names for an entry, and the one to which its content leads: SHA-256 over
// a zero byte and the canonical form of everything but its place and the leaf itself (K13 LLD 2.1).
func leaves(entry []byte) (named, content wire.Hash, err error) {
	var said map[string]jsontext.Value
	if err := json.Unmarshal(entry, &said); err != nil {
		return "", "", fmt.Errorf("read an entry: %w", err)
	}
	if err := json.Unmarshal(said["leaf"], &named); err != nil {
		return "", "", fmt.Errorf("read the leaf of an entry: %w", err)
	}
	for _, place := range []string{"epoch", "sequence", "leaf"} {
		delete(said, place)
	}
	canonical, err := wire.Canonical(said)
	return named, wire.SHA256(append([]byte{0}, canonical...)), err
}

// missing reports an entry that K13 has confirmed and does not have.
func (c *Chain) missing(place wire.EvidenceRef) error {
	return c.unusable(fmt.Errorf("entry %d: %w", place.Sequence, errElsewhere))
}

// unusable reports an answer of K13 that has the right form and still cannot be used.
func (c *Chain) unusable(err error) error {
	return c.Catalogue.New("internal.bad_response", problem.WithCause(err))
}
