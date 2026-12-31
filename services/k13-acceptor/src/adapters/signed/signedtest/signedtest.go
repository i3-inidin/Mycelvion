// Package signedtest stands in for k13-checkpoint in tests. It serves the real contract and answers with
// the checkpoints that the test has put there.
package signedtest

import (
	"context"
	"net/http"
	"slices"
	"strconv"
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

// Register has the checkpoints of the installation "test".
type Register struct {
	// Address is where it answers.
	Address string

	t         *testing.T
	catalogue *problem.Catalogue
	vault     *keys.Service

	mu      sync.Mutex
	kept    []shown
	failure string
}

// shown is Checkpoint in the contract.
type shown struct {
	Note     string         `json:"note"`
	Epoch    uint64         `json:"epoch"`
	Size     uint64         `json:"size"`
	Root     wire.Hash      `json:"root"`
	Created  wire.Timestamp `json:"created"`
	Provider string         `json:"timestamp_provider,omitzero"`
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
	r.kept = append(r.kept, shown{string(note), tree.Epoch, tree.Size, tree.Root, wire.Now(), ""})
}

// Stamp says that the last checkpoint has a time stamp.
func (r *Register) Stamp() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.kept[len(r.kept)-1].Provider = "tsa.example.org"
}

// Fail lets every question fail with a reason such as unavailable.provider; an empty one ends that.
func (r *Register) Fail(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failure = reason
}

// latest answers for the operation latestCheckpoint with the last one that no parameter leaves out.
func (r *Register) latest(_ context.Context, request *server.Request) (*server.Answer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failure != "" {
		return nil, r.catalogue.New(r.failure)
	}
	number := func(name string) uint64 {
		value, _ := strconv.ParseUint(request.Query.Get(name), 10, 64) // zero leaves out nothing
		return value
	}
	for _, each := range slices.Backward(r.kept) {
		if epoch := number("epoch"); epoch > 0 && each.Epoch != epoch {
			continue
		}
		if within := number("within"); within > 0 && each.Size > within {
			continue
		}
		if request.Query.Get("stamped") != "true" || each.Provider != "" {
			return server.JSON(http.StatusOK, each), nil
		}
	}
	return nil, r.catalogue.New("invalid.not_found")
}
