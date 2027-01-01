package signed_test

import (
	"errors"
	"fmt"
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
	if last, err := checkpoints.Latest(t.Context(), chain.Which{}); !errors.Is(err, chain.ErrUnsigned) {
		t.Errorf("%+v, %v although nothing was signed", last, err)
	}
	note := register.Sign(tree)
	if last, err := checkpoints.Latest(t.Context(), chain.Which{}); err != nil || last != tree {
		t.Errorf("%+v, %v", last, err)
	}
	other := wire.SHA256([]byte("other"))
	register.Put(chain.Signed{Epoch: tree.Epoch, Size: 9, Root: other}, note)
	if last, err := checkpoints.Latest(t.Context(), chain.Which{}); err != nil || last != tree {
		t.Errorf("%+v, %v from what stands beside the note", last, err)
	}
	register.Put(chain.Signed{Epoch: 1, Size: tree.Size, Root: tree.Root}, note)
	if last, err := checkpoints.Latest(t.Context(), chain.Which{}); !errors.Is(err, chain.ErrContradiction) {
		t.Errorf("%+v, %v for the note of another epoch", last, err)
	}
}

func TestTheLastCheckpointAmongSome(t *testing.T) {
	checkpoints, register, _ := open(t)
	trees := make([]chain.Signed, 0, 5)
	for _, place := range [][2]uint64{{1, 4}, {1, 9}, {1, 12}, {2, 3}, {2, 5}} {
		made := chain.Signed{Epoch: place[0], Size: place[1], Root: wire.SHA256([]byte(fmt.Sprint(place)))}
		trees = append(trees, made)
		register.Sign(made)
		if made.Size == 9 {
			register.Stamp()
		}
	}
	for name, test := range map[string]struct {
		among    chain.Which
		expected chain.Signed
	}{
		"of all":                        {chain.Which{}, trees[4]},
		"of an epoch":                   {chain.Which{Epoch: 1}, trees[2]},
		"of an epoch, up to a size":     {chain.Which{Epoch: 1, Within: 11}, trees[1]},
		"of an epoch, just that size":   {chain.Which{Epoch: 1, Within: 4}, trees[0]},
		"of an epoch, with a stamp":     {chain.Which{Epoch: 1, Stamped: true}, trees[1]},
		"of all, with a stamp":          {chain.Which{Stamped: true}, trees[1]},
		"there is none as small":        {chain.Which{Epoch: 1, Within: 3}, chain.Signed{}},
		"there is none with a stamp":    {chain.Which{Epoch: 2, Stamped: true}, chain.Signed{}},
		"there is no such epoch at all": {chain.Which{Epoch: 3}, chain.Signed{}},
	} {
		last, err := checkpoints.Latest(t.Context(), test.among)
		if last != test.expected || (err != nil) != (test.expected == chain.Signed{}) ||
			err != nil && !errors.Is(err, chain.ErrUnsigned) {
			t.Errorf("%s: %+v, %v", name, last, err)
		}
	}
}

// The answer decides what is lost, so one about something else is worth nothing.
func TestAnAnswerThatNobodyAskedFor(t *testing.T) {
	checkpoints, register, _ := open(t)
	note := register.Sign(tree)
	register.Put(chain.Signed{Epoch: tree.Epoch, Size: 5, Root: tree.Root}, note) // the note is about seven entries
	last, err := checkpoints.Latest(t.Context(), chain.Which{Epoch: tree.Epoch, Within: 5})
	if err == nil || errors.Is(err, chain.ErrUnsigned) || errors.Is(err, chain.ErrContradiction) {
		t.Errorf("%+v, %v", last, err)
	}
}

func TestANoteWithoutSignaturesIsAContradiction(t *testing.T) {
	checkpoints, register, _ := open(t)
	register.Put(tree, []byte("mycelvion/test/epoch-2\n7\nAAAA\n"))
	if last, err := checkpoints.Latest(t.Context(), chain.Which{}); !errors.Is(err, chain.ErrContradiction) {
		t.Errorf("%+v, %v", last, err)
	}
}

// K18 can have forgotten a new key after a restore, so nobody says that the note is forged.
func TestANoteByAKeyThatK18DoesNotKnowIsDoubtful(t *testing.T) {
	checkpoints, register, _ := open(t)
	register.Put(tree, checkpointtest.New(t, "1").Note(t, checkpoint.Checkpoint{
		Origin: checkpoint.Origin("test", tree.Epoch), Size: tree.Size, Root: tree.Root,
	}))
	last, err := checkpoints.Latest(t.Context(), chain.Which{})
	if !errors.Is(err, chain.ErrUnrecorded) || errors.Is(err, chain.ErrContradiction) || last != (chain.Signed{}) {
		t.Errorf("%+v, %v", last, err)
	}
}

func TestACheckpointByALockedKeyCountsWhenK18HasMadeIt(t *testing.T) {
	checkpoints, register, kernel := open(t)
	register.Sign(tree)
	kernel.Vault.Lock("k13.checkpoint", "forbidden.state")
	kernel.Vault.Renew("k13.checkpoint")
	if last, err := checkpoints.Latest(t.Context(), chain.Which{}); err != nil || last != tree {
		t.Errorf("%+v, %v", last, err)
	}
	kernel.Vault.ForgetSignatures()
	last, err := checkpoints.Latest(t.Context(), chain.Which{})
	if !errors.Is(err, chain.ErrUnrecorded) || last != tree {
		t.Errorf("without a record: %+v, %v", last, err)
	}
	kernel.Vault.Fail("halted.provider")
	last, err = checkpoints.Latest(t.Context(), chain.Which{})
	if err == nil || errors.Is(err, chain.ErrUnrecorded) || errors.Is(err, chain.ErrContradiction) {
		t.Errorf("without an answer: %+v, %v", last, err)
	}
}

// A new key signs at once when the old one is locked. The acceptor must not take that for another log.
func TestACheckpointByANewKeyIsNoContradiction(t *testing.T) {
	checkpoints, register, kernel := open(t)
	register.Sign(tree)
	if _, err := checkpoints.Latest(t.Context(), chain.Which{}); err != nil {
		t.Fatal(err)
	}
	kernel.Vault.Lock("k13.checkpoint", "halted.halt")
	kernel.Vault.Renew("k13.checkpoint")
	next := chain.Signed{Epoch: tree.Epoch, Size: 9, Root: wire.SHA256([]byte("grown"))}
	register.Put(next, signedtest.New(t, kernel).Sign(next))
	if last, err := checkpoints.Latest(t.Context(), chain.Which{}); err != nil || last != next {
		t.Errorf("%+v, %v", last, err)
	}
}

func TestWithoutAnAnswerNothingIsKnown(t *testing.T) {
	checkpoints, register, kernel := open(t)
	register.Sign(tree)
	refused := func(from string) {
		t.Helper()
		last, err := checkpoints.Latest(t.Context(), chain.Which{})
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
