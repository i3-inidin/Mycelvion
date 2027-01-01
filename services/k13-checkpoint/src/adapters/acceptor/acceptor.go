// Package acceptor asks k13-acceptor for the tree and for proofs about it, and gives it the entries of this
// unit (k13.evidence.v1).
package acceptor

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"net/url"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/stamps"
)

// Log implements checkpoints.Log.
type Log struct {
	calls *client.Client
}

// New returns the log behind a client of the acceptor.
func New(calls *client.Client) Log {
	return Log{calls}
}

// Tree implements checkpoints.Log.
func (l Log) Tree(ctx context.Context) (checkpoints.Tree, error) {
	var tree struct {
		Epoch uint64    `json:"epoch"`
		Size  uint64    `json:"size"`
		Root  wire.Hash `json:"root"`
	}
	if _, err := l.calls.Call(ctx, "treeHead", client.Input{}, &tree); err != nil {
		return checkpoints.Tree{}, err
	}
	return checkpoints.Tree(tree), nil
}

// Consistency implements checkpoints.Log.
func (l Log) Consistency(ctx context.Context, epoch, from, to uint64) ([]wire.Hash, error) {
	return l.proof(ctx, "consistencyProof", url.Values{
		"epoch": {number(epoch)}, "from": {number(from)}, "to": {number(to)},
	})
}

// First implements checkpoints.Log. What the acceptor answers is the entry and its place; the place is not part
// of the form over which the leaf is computed (StoredEntry in the contract).
func (l Log) First(ctx context.Context, of checkpoints.Tree) (checkpoints.First, error) {
	epoch, first := number(of.Epoch), "0"
	var entry map[string]jsontext.Value
	_, err := l.calls.Call(ctx, "getEntry", client.Input{
		Path: map[string]string{"sequence": first}, Query: url.Values{"epoch": {epoch}},
	}, &entry)
	if err != nil {
		return checkpoints.First{}, err
	}
	for _, place := range []string{"epoch", "sequence", "leaf"} {
		delete(entry, place)
	}
	content, err := wire.Canonical(entry)
	if err != nil {
		return checkpoints.First{}, fmt.Errorf("the first entry of epoch %s: %w", epoch, err)
	}
	proof, err := l.proof(ctx, "inclusionProof", url.Values{
		"epoch": {epoch}, "sequence": {first}, "size": {number(of.Size)},
	})
	return checkpoints.First{Content: content, Proof: proof}, err
}

// proof returns the hashes of a proof.
func (l Log) proof(ctx context.Context, operation string, about url.Values) ([]wire.Hash, error) {
	var proof struct {
		Hashes []wire.Hash `json:"hashes"`
	}
	if _, err := l.calls.Call(ctx, operation, client.Input{Query: about}, &proof); err != nil {
		return nil, err
	}
	return proof.Hashes, nil
}

// number writes a number of the contract.
func number(value uint64) string { return strconv.FormatUint(value, 10) }

// Record returns how the entries of this unit get into the chain. One that is sent again has the same key and the same
// run, so that it is the same entry.
func Record(writer *evidence.Writer) func(context.Context, wire.ID, stamps.Entry) error {
	return func(ctx context.Context, id wire.ID, entry stamps.Entry) error {
		call := callctx.NewCall("system.checkpoint")
		call.Run = id
		limited, cancel := callctx.With(ctx, call)
		defer cancel()
		_, err := writer.Write(limited, evidence.Entry{
			Type: entry.Type, Version: entry.Version, Key: string(id), Fields: entry.Fields,
		})
		return err
	}
}
