// Package signedtest stands in for k13-checkpoint in tests. It serves the real contract and answers with
// the checkpoint that the test has put there.
package signedtest

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/signed"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

// workload is the name of the unit, signing the purpose of its keys in K18.
const workload, signing = "k13-checkpoint", "k13.checkpoint"

// Register has the last checkpoint of the installation "test".
type Register struct {
	// Address is where it answers.
	Address string

	t         *testing.T
	catalogue *problem.Catalogue
	vault     *keys.Service

	mu      sync.Mutex
	last    *shown
	failure string
}

// shown is Checkpoint in the contract.
type shown struct {
	Note    string         `json:"note"`
	Epoch   uint64         `json:"epoch"`
	Size    uint64         `json:"size"`
	Root    wire.Hash      `json:"root"`
	Created wire.Timestamp `json:"created"`
}

// New starts a register in which nothing was signed yet.
func New(t *testing.T, kernel *trusttest.Kernel) *Register {
	t.Helper()
	made := &Register{t: t, catalogue: servicetest.Catalogue(t, "k13")}
	made.vault = keys.NewService(kernel.Client(workload, keys.Provider(kernel.Vault.Address), nil), made.catalogue)
	made.Address = kernel.Serve(workload, server.Settings{Catalogue: made.catalogue, Provided: []server.Provided{
		{Contract: signed.Contract, Handlers: server.Handlers{"latestCheckpoint": made.latest}},
	}})
	return made
}

// Sign makes a tree the last one that was signed, with the keys that the stand-in for K18 publishes, and
// returns its note.
func (r *Register) Sign(tree chain.Signed) []byte {
	r.t.Helper()
	ctx := servicetest.Run(r.t)
	published, err := r.vault.KeySet(ctx, signing)
	if err != nil {
		r.t.Fatal(err)
	}
	note, _, err := checkpoint.Sign(ctx, r.vault.DualSigner(signing), published, checkpoint.Checkpoint{
		Origin: checkpoint.Origin("test", tree.Epoch), Size: tree.Size, Root: tree.Root,
	})
	if err != nil {
		r.t.Fatal(err)
	}
	r.Put(tree, note)
	return note
}

// Put makes any note the last one. What the answer says beside the note is about the tree.
func (r *Register) Put(tree chain.Signed, note []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last = &shown{string(note), tree.Epoch, tree.Size, tree.Root, wire.Now()}
}

// Fail lets every question fail with a reason such as unavailable.provider; an empty one ends that.
func (r *Register) Fail(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failure = reason
}

// latest answers for the operation latestCheckpoint.
func (r *Register) latest(context.Context, *server.Request) (*server.Answer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.failure != "":
		return nil, r.catalogue.New(r.failure)
	case r.last == nil:
		return nil, r.catalogue.New("invalid.not_found")
	}
	return server.JSON(http.StatusOK, r.last), nil
}
