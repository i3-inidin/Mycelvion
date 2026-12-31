// The stand-in for the unit of K13 that signs checkpoints. There is none before a test wants one, so no
// request ends by itself.

package main

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/chain"
)

// notary has the newest checkpoint.
type notary struct {
	address   string
	catalogue *problem.Catalogue

	mu      sync.Mutex
	latest  map[string]any
	failure string
	asked   int
}

// startNotary starts a notary without a checkpoint.
func startNotary(t *testing.T, kernel *trusttest.Kernel) *notary {
	t.Helper()
	made := &notary{catalogue: servicetest.Catalogue(t, "k13")}
	made.address = kernel.Serve("k13-checkpoint", server.Settings{
		Catalogue: made.catalogue,
		Provided: []server.Provided{{
			Contract: chain.Contract, Handlers: server.Handlers{"latestCheckpoint": made.latestCheckpoint},
		}},
	})
	return made
}

// latestCheckpoint answers the operation of the same name.
func (n *notary) latestCheckpoint(context.Context, *server.Request) (*server.Answer, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.asked++
	if n.failure != "" {
		return nil, n.catalogue.New(n.failure)
	}
	if n.latest == nil {
		return nil, n.catalogue.New("invalid.not_found")
	}
	return server.JSON(http.StatusOK, n.latest), nil
}

// change changes what the notary answers.
func (n *notary) change(with func(n *notary)) {
	n.mu.Lock()
	defer n.mu.Unlock()
	with(n)
}

// rounds waits until K17 has asked twice more, so that it has gone through one whole round since.
func (s *stage) rounds() {
	s.t.Helper()
	before := 0
	s.notary.change(func(n *notary) { before = n.asked })
	s.wait("two more rounds", func() (over bool) {
		s.notary.change(func(n *notary) { over = n.asked >= before+2 })
		return over
	})
}

// sign signs a checkpoint of the first epoch over everything that the evidence chain has now.
func (s *stage) sign() {
	s.t.Helper()
	tree := checkpointtest.Grow(s.t, s.Chain.Leaves()...)
	s.Chain.Prove(tree.Inclusion)
	s.publish(1, tree)
}

// publish signs a checkpoint over a tree with the keys of K18.
func (s *stage) publish(epoch uint64, tree *checkpointtest.Tree) {
	s.t.Helper()
	ctx, cancel := callctx.With(s.t.Context(), callctx.NewCall("operations"))
	defer cancel()
	calls := s.Client("k13-checkpoint", keys.Provider(s.Vault.Address), nil)
	service := keys.NewService(calls, servicetest.Catalogue(s.t, "k13"))
	published, err := service.KeySet(ctx, "k13.checkpoint")
	if err != nil {
		s.t.Fatal(err)
	}
	of := tree.Checkpoint(checkpoint.Origin("test", epoch))
	note, _, err := checkpoint.Sign(ctx, service.DualSigner("k13.checkpoint"), published, of)
	if err != nil {
		s.t.Fatal(err)
	}
	s.notary.change(func(n *notary) {
		n.latest = map[string]any{
			"note": string(note), "epoch": epoch, "size": of.Size, "root": of.Root, "created": wire.Now(),
		}
	})
}
