package signed_test

import (
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/signed"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/signed/signedtest"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

// tree is a tree that was signed.
var tree = chain.Signed{Epoch: 2, Size: 7, Root: wire.SHA256([]byte("tree"))}

// open returns the checkpoints as the acceptor sees them, with the stand-ins behind them.
func open(t *testing.T) (signed.Checkpoints, *signedtest.Register, *trusttest.Kernel) {
	t.Helper()
	kernel := trusttest.New(t)
	register := signedtest.New(t, kernel)
	calls := kernel.Client("k13", signed.Provider(register.Address), nil)
	vault := kernel.Client("k13", keys.Provider(kernel.Vault.Address), nil)
	return signed.New("test", calls, keys.NewService(vault, servicetest.Catalogue(t, "k13"))), register, kernel
}

func TestTheLastCheckpointIsWhatItsSignaturesCover(t *testing.T) {
	checkpoints, register, _ := open(t)
	if last, err := checkpoints.Latest(t.Context()); !errors.Is(err, chain.ErrUnsigned) {
		t.Errorf("%+v, %v although nothing was signed", last, err)
	}
	note := register.Sign(tree)
	if last, err := checkpoints.Latest(t.Context()); err != nil || last != tree {
		t.Errorf("%+v, %v", last, err)
	}
	other := wire.SHA256([]byte("other"))
	register.Put(chain.Signed{Epoch: tree.Epoch, Size: 9, Root: other}, note)
	if last, err := checkpoints.Latest(t.Context()); err != nil || last != tree {
		t.Errorf("%+v, %v from what stands beside the note", last, err)
	}
	register.Put(chain.Signed{Epoch: 1, Size: tree.Size, Root: tree.Root}, note)
	if last, err := checkpoints.Latest(t.Context()); !errors.Is(err, chain.ErrContradiction) {
		t.Errorf("%+v, %v for the note of another epoch", last, err)
	}
}

func TestANoteThatThisInstallationDidNotSignIsAContradiction(t *testing.T) {
	checkpoints, register, _ := open(t)
	stranger := checkpointtest.New(t, "1")
	for name, note := range map[string][]byte{
		"by somebody else": stranger.Note(t, checkpoint.Checkpoint{
			Origin: checkpoint.Origin("test", tree.Epoch), Size: tree.Size, Root: tree.Root,
		}),
		"without signatures": []byte("mycelvion/test/epoch-2\n7\nAAAA\n"),
	} {
		register.Put(tree, note)
		if last, err := checkpoints.Latest(t.Context()); !errors.Is(err, chain.ErrContradiction) {
			t.Errorf("%s: %+v, %v", name, last, err)
		}
	}
}

func TestWithoutAnAnswerNothingIsKnown(t *testing.T) {
	checkpoints, register, kernel := open(t)
	register.Sign(tree)
	refused := func(from string) {
		t.Helper()
		last, err := checkpoints.Latest(t.Context())
		if errors.Is(err, chain.ErrUnsigned) || errors.Is(err, chain.ErrContradiction) {
			t.Fatalf("%+v, %v, although nobody knows", last, err)
		}
		if received, answered := client.Received(err); !answered || received.Code != from {
			t.Errorf("%+v, %v", last, err)
		}
	}
	register.Fail("unavailable.provider")
	refused("k13.unavailable.provider")
	register.Fail("")
	kernel.Vault.Fail("halted.provider")
	refused("k18.halted.provider")
}
