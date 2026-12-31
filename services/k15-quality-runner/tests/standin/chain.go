// Stand-in for the two units of K13 that prove what is in the evidence chain: a real tree with the real
// signatures of a test K18.

package standin

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/merkle/testonly"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/adapters/proofs"
)

// signatory is the unit that signs checkpoints, signing the purpose of its keys in K18.
const signatory, signing = "k13-checkpoint", "k13.checkpoint"

// Chain stands in for K13.
type Chain struct {
	// Checkpoints and Entries are the addresses of the two units.
	Checkpoints, Entries string

	t         *testing.T
	catalogue *problem.Catalogue
	vault     *keys.Service

	mu       sync.Mutex
	tree     *testonly.Tree
	last     map[string]any
	failures map[string]string
	// next is what happens after the next look at the last checkpoint.
	next func()
}

// StartChain starts a K13 without entries that has signed nothing.
func StartChain(t *testing.T, kernel *trusttest.Kernel) *Chain {
	t.Helper()
	made := &Chain{
		t: t, catalogue: servicetest.Catalogue(t, "k13"), tree: testonly.New(rfc6962.DefaultHasher),
		failures: map[string]string{}, next: func() {},
	}
	made.vault = keys.NewService(kernel.Client(signatory, keys.Provider(kernel.Vault.Address), nil), made.catalogue)
	made.Checkpoints = kernel.Serve(signatory, server.Settings{Catalogue: made.catalogue, Provided: []server.Provided{
		{Contract: proofs.Contract, Handlers: server.Handlers{"latestCheckpoint": made.latest}},
	}})
	made.Entries = kernel.Serve("k13", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k13"),
		Provided: []server.Provided{
			{Contract: evidence.Contract, Handlers: server.Handlers{"inclusionProof": made.inclusion}},
		},
	})
	return made
}

// Add appends a number of entries and returns their places.
func (c *Chain) Add(count int) []wire.EvidenceRef {
	c.mu.Lock()
	defer c.mu.Unlock()
	made := make([]wire.EvidenceRef, count)
	for index := range made {
		sequence := c.tree.Size()
		c.tree.AppendData([]byte(strconv.FormatUint(sequence, 10)))
		made[index] = wire.EvidenceRef{Sequence: sequence, Hash: hashOf(c.tree.LeafHash(sequence))}
	}
	return made
}

// Sign makes the tree as it is now the last one that was signed.
func (c *Chain) Sign() {
	c.t.Helper()
	c.mu.Lock()
	size := c.tree.Size()
	c.mu.Unlock()
	c.SignUntil(size, time.Now())
}

// SignUntil makes the tree of an earlier size the last one that was signed, at a time by the clock of K13.
func (c *Chain) SignUntil(size uint64, at time.Time) {
	c.t.Helper()
	c.mu.Lock()
	root := hashOf(c.tree.HashAt(size))
	c.mu.Unlock()
	ctx := servicetest.Run(c.t)
	published, err := c.vault.KeySet(ctx, signing)
	if err != nil {
		c.t.Error(err)
		return
	}
	note, _, err := checkpoint.Sign(ctx, c.vault.DualSigner(signing), published, checkpoint.Checkpoint{
		Origin: checkpoint.Origin("test", 1), Size: size, Root: root,
	})
	if err != nil {
		c.t.Error(err)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.last = map[string]any{
		"note": string(note), "epoch": 1, "size": size, "root": root, "created": wire.At(at),
	}
}

// Next lets something happen after the next look at the last checkpoint and before the one after it.
func (c *Chain) Next(happens func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next = happens
}

// Fail lets an operation fail with a reason such as halted.halt.
func (c *Chain) Fail(operation, reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.failures[operation] = reason
}

// latest returns the last checkpoint.
func (c *Chain) latest(context.Context, *server.Request) (*server.Answer, error) {
	c.mu.Lock()
	last, reason, next := c.last, c.failures["latestCheckpoint"], c.next
	c.next = func() {}
	c.mu.Unlock()
	defer next()
	switch {
	case reason != "":
		return nil, c.catalogue.New(reason)
	case last == nil:
		return nil, c.catalogue.New("invalid.not_found")
	}
	return server.JSON(http.StatusOK, last), nil
}

// inclusion proves that an entry is in the tree of a size.
func (c *Chain) inclusion(_ context.Context, request *server.Request) (*server.Answer, error) {
	sequence, errSequence := strconv.ParseUint(request.Query.Get("sequence"), 10, 64)
	size, errSize := strconv.ParseUint(request.Query.Get("size"), 10, 64)
	c.mu.Lock()
	reason := c.failures["inclusionProof"]
	c.mu.Unlock()
	if reason != "" {
		return nil, c.catalogue.New(reason)
	}
	hashes, err := c.Prove(sequence, size)
	if err := errors.Join(errSequence, errSize, err); err != nil {
		return nil, c.catalogue.New("invalid.not_found", problem.WithCause(err))
	}
	return server.JSON(http.StatusOK, map[string]any{"sequence": sequence, "size": size, "hashes": hashes}), nil
}

// Prove returns the proof that an entry is in the tree of a size. With it the K13 of a trusttest.Kernel
// can prove the same.
func (c *Chain) Prove(sequence, size uint64) ([]wire.Hash, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if size > c.tree.Size() {
		return nil, fmt.Errorf("the tree has %d entries, not %d", c.tree.Size(), size)
	}
	raw, err := c.tree.InclusionProof(sequence, size)
	hashes := make([]wire.Hash, len(raw))
	for index, each := range raw {
		hashes[index] = hashOf(each)
	}
	return hashes, err
}

// hashOf returns a raw hash in the form of the contracts.
func hashOf(raw []byte) wire.Hash {
	return wire.Hash("sha256:" + hex.EncodeToString(raw))
}
