// What surrounds a signer in its tests: an evidence chain that a test lets grow, a register in memory, two
// keys, and somebody who hears the events.

package checkpoints_test

import (
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/merkle/testonly"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
)

const (
	installation = "example"
	// halt is the event that stops the installation.
	halt = `k13.halted {"reason":"consistency"}`
)

// errDown is the failure of whatever a test has taken away.
var errDown = errors.New("no answer")

// stage implements every port of a signer.
type stage struct {
	mu    sync.Mutex
	epoch uint64
	tree  *testonly.Tree
	kept  []checkpoints.Signed
	// known is what somebody has kept outside of the installation.
	known []checkpoints.Known
	// keys signs, and published are the keys of all versions.
	keys      *checkpointtest.Signer
	published []jose.PublicKey
	// down is the name of the operation that fails.
	down  string
	heard []string
}

// history returns a tree whose entries depend on a word.
func history(word string, size int) *testonly.Tree {
	made := testonly.New(rfc6962.DefaultHasher)
	for index := range size {
		made.AppendData([]byte(word + strconv.Itoa(index)))
	}
	return made
}

// treeOf returns what the acceptor says about a tree.
func treeOf(epoch uint64, of *testonly.Tree, size uint64) checkpoints.Tree {
	return checkpoints.Tree{Epoch: epoch, Size: size, Root: hashOf(of.HashAt(size))}
}

// hashOf returns a hash in the form of the contracts.
func hashOf(raw []byte) wire.Hash {
	return wire.Hash("sha256:" + hex.EncodeToString(raw))
}

// newStage returns a chain without entries and a register without checkpoints.
func newStage(t *testing.T) *stage {
	t.Helper()
	keys := checkpointtest.New(t, "1")
	return &stage{epoch: 1, tree: history("a", 0), keys: keys, published: keys.Keys}
}

// set changes something between two looks of the signer.
func (s *stage) set(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

// grow adds entries to the chain.
func (s *stage) grow(count int) {
	s.set(func() {
		for range count {
			s.tree.AppendData([]byte("a" + strconv.FormatUint(s.tree.Size(), 10)))
		}
	})
}

// use locks the stage, which the caller unlocks, and returns an error if a test has taken the operation
// away.
func (s *stage) use(operation string) error {
	s.mu.Lock()
	if s.down == operation {
		return errDown
	}
	return nil
}

func (s *stage) Tree(context.Context) (checkpoints.Tree, error) {
	defer s.mu.Unlock()
	if err := s.use("tree"); err != nil {
		return checkpoints.Tree{}, err
	}
	return treeOf(s.epoch, s.tree, s.tree.Size()), nil
}

func (s *stage) Consistency(_ context.Context, from, to uint64) ([]wire.Hash, error) {
	defer s.mu.Unlock()
	if err := s.use("proof"); err != nil {
		return nil, err
	}
	raw, err := s.tree.ConsistencyProof(from, to)
	proof := make([]wire.Hash, len(raw))
	for index, hash := range raw {
		proof[index] = hashOf(hash)
	}
	return proof, err
}

func (s *stage) Latest(context.Context) (checkpoints.Signed, error) {
	defer s.mu.Unlock()
	if err := s.use("latest"); err != nil {
		return checkpoints.Signed{}, err
	}
	if len(s.kept) == 0 {
		return checkpoints.Signed{}, checkpoints.ErrNotFound
	}
	return s.kept[len(s.kept)-1], nil
}

func (s *stage) Find(context.Context, uint64, uint64) (checkpoints.Signed, error) {
	return checkpoints.Signed{}, errors.New("a signer never looks for an old checkpoint")
}

func (s *stage) Add(_ context.Context, after checkpoints.Tree, next checkpoints.Signed) error {
	defer s.mu.Unlock()
	if err := s.use("add"); err != nil {
		return err
	}
	var last checkpoints.Signed
	if len(s.kept) > 0 {
		last = s.kept[len(s.kept)-1]
	}
	if last.Tree != after {
		return checkpoints.ErrOvertaken
	}
	s.kept = append(s.kept, next)
	return nil
}

func (s *stage) Keep(_ context.Context, known checkpoints.Known) error {
	defer s.mu.Unlock()
	if err := s.use("keep"); err != nil {
		return err
	}
	place, found := slices.BinarySearchFunc(s.kept, known.Size, func(each checkpoints.Signed, size uint64) int {
		return cmp.Compare(each.Size, size)
	})
	switch {
	case !found:
		s.kept = slices.Insert(s.kept, place, known.Signed)
	case s.kept[place].Root != known.Root:
		return checkpoints.ErrContradiction
	}
	return nil
}

func (s *stage) SigningKeys(ctx context.Context) (classical, postQuantum jose.KeyInfo, err error) {
	defer s.mu.Unlock()
	if err := s.use("keys"); err != nil {
		return jose.KeyInfo{}, jose.KeyInfo{}, err
	}
	return s.keys.SigningKeys(ctx)
}

func (s *stage) SignBoth(ctx context.Context, of jose.DualRequest) (classical, postQuantum []byte, err error) {
	defer s.mu.Unlock()
	if err := s.use("sign"); err != nil {
		return nil, nil, err
	}
	return s.keys.SignBoth(ctx, of)
}

func (s *stage) Published(context.Context) (jose.KeySet, error) {
	defer s.mu.Unlock()
	if err := s.use("published"); err != nil {
		return jose.KeySet{}, err
	}
	return jose.NewKeySet(s.published...)
}

func (s *stage) publish(_ context.Context, kind string, data any) error {
	defer s.mu.Unlock()
	if err := s.use("publish"); err != nil {
		return err
	}
	text, err := json.Marshal(data)
	s.heard = append(s.heard, kind+" "+string(text))
	return err
}

// start lets a signer run, which looks at the tree at once and then every 5 seconds, and returns how to
// end it.
func (s *stage) start(t *testing.T) (running *checkpoints.Signer, end func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	ports := checkpoints.Ports{Log: s, Register: s, Keys: s, Publish: s.publish}
	running = checkpoints.New(installation, ports, s.known, slog.New(slog.DiscardHandler))
	ended := make(chan error, 1)
	go func() { ended <- running.Run(ctx) }()
	return running, func() {
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	}
}

// run runs a test with a signer. What the test does happens 2 seconds after a look.
func run(t *testing.T, of *stage, test func(t *testing.T, running *checkpoints.Signer)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		running, end := of.start(t)
		time.Sleep(2 * time.Second)
		test(t, running)
		end()
	})
}

// signed returns the sizes that were signed so far. Every note has to say what is kept beside it, and to
// contain the one before it.
func (s *stage) signed(t *testing.T) []uint64 {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var sizes []uint64
	var before checkpoint.Checkpoint
	for _, each := range s.kept {
		said, err := checkpoint.Open(each.Note, checkpoint.Origin(installation, each.Epoch), each.Keys...)
		if err != nil {
			t.Fatal(err)
		}
		if said.Size != each.Size || said.Root != each.Root {
			t.Errorf("the note says %+v, the register %+v", said, each.Tree)
		}
		if before.Size > 0 {
			raw, err := s.tree.ConsistencyProof(before.Size, said.Size)
			if err != nil {
				t.Fatal(err)
			}
			proof := make([]wire.Hash, len(raw))
			for index, hash := range raw {
				proof[index] = hashOf(hash)
			}
			if err := said.Contains(before, proof); err != nil {
				t.Errorf("%d in %d: %v", before.Size, said.Size, err)
			}
		}
		before, sizes = said, append(sizes, each.Size)
	}
	return sizes
}

// expect checks which sizes were signed, how the signing goes, and what was heard since the last time.
func (s *stage) expect(
	t *testing.T, running *checkpoints.Signer, state checkpoints.State, sizes []uint64, events ...string,
) {
	t.Helper()
	if signed := s.signed(t); !slices.Equal(signed, sizes) {
		t.Errorf("signed %v, expected %v", signed, sizes)
	}
	found, _ := running.Report()
	if fault := running.Fault(); found != state || (fault == nil) != (state == checkpoints.Ready) {
		t.Errorf("%s because of %v, expected %s", found, fault, state)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Equal(s.heard, events) {
		t.Errorf("heard %q, expected %q", s.heard, events)
	}
	s.heard = nil
}

// halted checks that nothing was signed and that every look said so, and returns how many did.
func (s *stage) halted(t *testing.T, running *checkpoints.Signer, count int) (looks int) {
	t.Helper()
	if state, _ := running.Report(); state != checkpoints.Halted || running.Fault() == nil {
		t.Errorf("%s because of %v", state, running.Fault())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.kept) != count {
		t.Errorf("%d checkpoints, expected %d", len(s.kept), count)
	}
	if other := slices.IndexFunc(s.heard, func(event string) bool { return event != halt }); other >= 0 {
		t.Errorf("heard %s", s.heard[other])
	}
	looks, s.heard = len(s.heard), nil
	return looks
}

// created returns the event about the checkpoint of a size.
func (s *stage) created(size uint64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	of := treeOf(s.epoch, s.tree, size)
	return `k13.checkpoint.created {"epoch":` + strconv.FormatUint(of.Epoch, 10) + `,"size":` +
		strconv.FormatUint(size, 10) + `,"root":"` + string(of.Root) + `"}`
}
