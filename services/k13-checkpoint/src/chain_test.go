// The evidence chain in the tests of the unit: an acceptor with real trees, but without a log.

package main

import (
	"context"
	"encoding/hex"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"testing"

	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/merkle/testonly"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// chain stands in for k13-acceptor.
type chain struct {
	mu    sync.Mutex
	epoch uint64
	tree  *testonly.Tree
	// first is the entry with which an epoch after the first one begins, and past the tree that is left of the
	// epoch before it.
	first map[string]any
	past  *testonly.Tree
	// written says who wrote entries of which types.
	written []string
}

// newChain returns a chain without entries.
func newChain() *chain {
	return &chain{epoch: 1, tree: testonly.New(rfc6962.DefaultHasher)}
}

// handlers are the operations that the unit calls.
func (c *chain) handlers() server.Handlers {
	return server.Handlers{
		"treeHead": c.treeHead, "getEntry": c.getEntry, "inclusionProof": c.inclusionProof,
		"consistencyProof": c.consistencyProof, "writeEntry": c.writeEntry,
	}
}

// grow adds entries to the tree.
func (c *chain) grow(count int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for range count {
		c.tree.AppendData([]byte(strconv.FormatUint(c.tree.Size(), 10)))
	}
}

// swap puts another tree in the place of the one there is, and returns that.
func (c *chain) swap(tree *testonly.Tree) *testonly.Tree {
	c.mu.Lock()
	defer c.mu.Unlock()
	before := c.tree
	c.tree = tree
	return before
}

// now returns the current epoch.
func (c *chain) now() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.epoch
}

// restore ends the epoch as a restore does that has lost entries: only some are left, and the next epoch begins
// with an entry that has these fields.
func (c *chain) restore(t *testing.T, left int, fields map[string]any) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.past, c.tree = testonly.New(rfc6962.DefaultHasher), testonly.New(rfc6962.DefaultHasher)
	for index := range left {
		c.past.AppendData([]byte(strconv.Itoa(index)))
	}
	c.epoch++
	said := map[string]any{
		"epoch": c.epoch, "lost_from": left, "restored_size": left, "restored_root": hashOf(c.past.Hash()),
		"reason": "backup_restore",
	}
	maps.Copy(said, fields)
	c.first = map[string]any{
		"type": "system.restore", "version": 3, "time": wire.Now(), "source": "spiffe://test/k13",
		"run": wire.NewID(), "purpose": "system.checkpoint", "fields": said, "previous": wire.SHA256(nil),
	}
	content, err := wire.Canonical(c.first)
	if err != nil {
		t.Fatal(err)
	}
	c.tree.AppendData(content)
}

// treeIn returns the tree of an epoch. The caller holds the lock.
func (c *chain) treeIn(epoch uint64) *testonly.Tree {
	if epoch == c.epoch {
		return c.tree
	}
	return c.past
}

// hashOf returns a hash in the form of the contracts.
func hashOf(raw []byte) wire.Hash {
	return wire.Hash("sha256:" + hex.EncodeToString(raw))
}

// proofOf returns a proof in the form of the contracts.
func proofOf(raw [][]byte) []wire.Hash {
	proof := make([]wire.Hash, len(raw))
	for index, hash := range raw {
		proof[index] = hashOf(hash)
	}
	return proof
}

// between returns the proof that the tree of an epoch at one size contains that at a smaller one.
func (c *chain) between(epoch, from, to uint64) ([]wire.Hash, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	raw, err := c.treeIn(epoch).ConsistencyProof(from, to)
	return proofOf(raw), err
}

// numbers reads numbers of a query.
func numbers(query url.Values, names ...string) (found []uint64, err error) {
	for _, name := range names {
		value, err := strconv.ParseUint(query.Get(name), 10, 64)
		if err != nil {
			return nil, err
		}
		found = append(found, value)
	}
	return found, nil
}

func (c *chain) treeHead(context.Context, *server.Request) (*server.Answer, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return server.JSON(http.StatusOK, map[string]any{
		"epoch": c.epoch, "size": c.tree.Size(), "root": hashOf(c.tree.Hash()),
	}), nil
}

// getEntry answers for the first entry only.
func (c *chain) getEntry(_ context.Context, request *server.Request) (*server.Answer, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	stored := maps.Clone(c.first)
	maps.Copy(stored, map[string]any{"epoch": c.epoch, "sequence": 0, "leaf": hashOf(c.tree.LeafHash(0))})
	if request.Path["sequence"] != "0" || request.Query.Get("epoch") != strconv.FormatUint(c.epoch, 10) {
		stored["type"] = "another entry"
	}
	return server.JSON(http.StatusOK, stored), nil
}

func (c *chain) inclusionProof(_ context.Context, request *server.Request) (*server.Answer, error) {
	of, err := numbers(request.Query, "epoch", "sequence", "size")
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	raw, err := c.treeIn(of[0]).InclusionProof(of[1], of[2])
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, map[string]any{"hashes": proofOf(raw)}), nil
}

func (c *chain) consistencyProof(_ context.Context, request *server.Request) (*server.Answer, error) {
	of, err := numbers(request.Query, "epoch", "from", "to")
	if err != nil {
		return nil, err
	}
	proof, err := c.between(of[0], of[1], of[2])
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, map[string]any{"from": of[1], "to": of[2], "hashes": proof}), nil
}

func (c *chain) writeEntry(_ context.Context, request *server.Request) (*server.Answer, error) {
	var entry struct {
		Type string `json:"type"`
	}
	if err := request.Decode(&entry); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.written = append(c.written, request.Call.Caller+" "+entry.Type)
	return server.JSON(http.StatusCreated, map[string]any{
		"sequence": len(c.written), "leaf": wire.SHA256(request.Body), "time": wire.Now(),
	}), nil
}
