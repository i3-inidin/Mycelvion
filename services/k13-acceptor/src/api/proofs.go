// The tree and the proofs about it (K13 LLD 4 and 5). They hold only hashes.

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// proof is a list of hashes with the question it answers (Proof in the contract).
type proof struct {
	Sequence *uint64     `json:"sequence,omitzero"`
	From     *uint64     `json:"from,omitzero"`
	To       *uint64     `json:"to,omitzero"`
	Size     *uint64     `json:"size,omitzero"`
	Hashes   []wire.Hash `json:"hashes"`
}

// treeHead returns size and root of the tree, for the next checkpoint.
func (a *API) treeHead(ctx context.Context, _ *server.Request) (*server.Answer, error) {
	size, root, err := a.chain.Tree(ctx)
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, struct {
		Epoch uint64    `json:"epoch"`
		Size  uint64    `json:"size"`
		Root  wire.Hash `json:"root"`
	}{a.chain.Epoch(), size, root}), nil
}

// inclusionProof proves that an entry is in the tree of a size.
func (a *API) inclusionProof(ctx context.Context, request *server.Request) (*server.Answer, error) {
	asked := &parameters{request: request}
	epoch, sequence, size := a.epochOf(asked), asked.number("sequence", 0), asked.number("size", 0)
	if asked.fault != nil {
		return nil, asked.fault
	}
	hashes, err := a.chain.Inclusion(ctx, epoch, sequence, size)
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, proof{Sequence: &sequence, Size: &size, Hashes: hashes}), nil
}

// consistencyProof proves that the tree of one size contains that of a smaller one.
func (a *API) consistencyProof(ctx context.Context, request *server.Request) (*server.Answer, error) {
	asked := &parameters{request: request}
	epoch, from, to := a.epochOf(asked), asked.number("from", 0), asked.number("to", 0)
	if asked.fault != nil {
		return nil, asked.fault
	}
	hashes, err := a.chain.Consistency(ctx, epoch, from, to)
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, proof{From: &from, To: &to, Hashes: hashes}), nil
}
