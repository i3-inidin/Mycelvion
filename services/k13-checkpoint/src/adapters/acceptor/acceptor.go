// Package acceptor asks k13-acceptor for the tree and for proofs about it (k13.evidence.v1).
package acceptor

import (
	"context"
	"net/url"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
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
func (l Log) Consistency(ctx context.Context, from, to uint64) ([]wire.Hash, error) {
	var proof struct {
		Hashes []wire.Hash `json:"hashes"`
	}
	between := url.Values{"from": {strconv.FormatUint(from, 10)}, "to": {strconv.FormatUint(to, 10)}}
	if _, err := l.calls.Call(ctx, "consistencyProof", client.Input{Query: between}, &proof); err != nil {
		return nil, err
	}
	return proof.Hashes, nil
}
