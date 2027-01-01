// What surrounds a signer in its tests: an evidence chain that a test lets grow, a register in memory, two
// keys, and somebody who hears the events.

package checkpoints_test

import (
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
	// halt and unconfirmed are the events that stop the installation.
	halt        = `k13.halted {"reason":"consistency"}`
	unconfirmed = `k13.halted {"reason":"checkpoint_key"}`
)

// errDown is the failure of whatever a test has taken away.
var errDown = errors.New("no answer")

// stage implements every port of a signer.
type stage struct {
	mu sync.Mutex
	// tree is that of the epoch, first the content of its first entry, and past has the trees of the epochs
	// that have ended.
	epoch uint64
	tree  *testonly.Tree
	first []byte
	past  map[uint64]*testonly.Tree
	// kept, stamped and closed are the register: every checkpoint, the times of the time stamps, and how epochs
	// have ended.
	kept    []checkpoints.Signed
	stamped map[checkpoints.Tree]wire.Timestamp
	changes []checkpoints.KeyChange
	closed  map[uint64]checkpoints.Closed
	// known is what somebody has kept outside of the installation.
	known []checkpoints.Known
	// keys signs, and published are the keys of all versions.
	keys      *checkpointtest.Signer
	published []jose.PublicKey
	// locked are the keys that a halt has locked, and made the pairs of signatures in the journal of K18.
	locked []jose.LockedKey
	made   []string
	// remembered is what the unit still takes for the keys that sign and count, or nil if it knows those of K18.
	remembered *checkpointtest.Signer
	// read is when the unit read the remembered keys, a moment after its look has begun.
	read time.Time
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
	return &stage{
		epoch: 1, tree: history("a", 0), first: []byte("a0"), past: map[uint64]*testonly.Tree{},
		stamped: map[checkpoints.Tree]wire.Timestamp{}, closed: map[uint64]checkpoints.Closed{},
		keys: keys, published: keys.Keys,
	}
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

func (s *stage) Consistency(_ context.Context, epoch, from, to uint64) ([]wire.Hash, error) {
	defer s.mu.Unlock()
	if err := s.use("proof"); err != nil {
		return nil, err
	}
	raw, err := s.treeIn(epoch).ConsistencyProof(from, to)
	return proofOf(raw), err
}

func (s *stage) First(_ context.Context, of checkpoints.Tree) (checkpoints.First, error) {
	defer s.mu.Unlock()
	if err := s.use("first"); err != nil {
		return checkpoints.First{}, err
	}
	raw, err := s.treeIn(of.Epoch).InclusionProof(0, of.Size)
	return checkpoints.First{Content: s.first, Proof: proofOf(raw)}, err
}

// treeIn returns the tree of an epoch. The caller holds the lock.
func (s *stage) treeIn(epoch uint64) *testonly.Tree {
	if epoch == s.epoch {
		return s.tree
	}
	return s.past[epoch]
}

// proofOf returns a proof in the form of the contracts.
func proofOf(raw [][]byte) []wire.Hash {
	proof := make([]wire.Hash, len(raw))
	for index, hash := range raw {
		proof[index] = hashOf(hash)
	}
	return proof
}

func (s *stage) SigningKeys(ctx context.Context) (classical, postQuantum jose.KeyInfo, err error) {
	defer s.mu.Unlock()
	if err := s.use("keys"); err != nil {
		return jose.KeyInfo{}, jose.KeyInfo{}, err
	}
	if s.remembered != nil {
		return s.remembered.SigningKeys(ctx)
	}
	return s.keys.SigningKeys(ctx)
}

func (s *stage) SignBoth(ctx context.Context, of jose.DualRequest) (classical, postQuantum []byte, err error) {
	defer s.mu.Unlock()
	if err := s.use("sign"); err != nil {
		return nil, nil, err
	}
	if s.remembered != nil {
		s.remembered = nil // the client of K18 reads the keys again when K18 refuses one
		return nil, nil, jose.ErrKeyReplaced
	}
	if classical, postQuantum, err = s.keys.SignBoth(ctx, of); err == nil {
		s.made = append(s.made, string(classical)+string(postQuantum))
	}
	return classical, postQuantum, err
}

func (s *stage) Published(_ context.Context, since time.Time) (jose.KeySet, error) {
	defer s.mu.Unlock()
	if err := s.use("published"); err != nil {
		return jose.KeySet{}, err
	}
	if s.remembered != nil && s.read.IsZero() {
		time.Sleep(time.Millisecond)
		s.read = time.Now()
	}
	if !since.Before(s.read) {
		s.remembered = nil
	}
	if s.remembered != nil {
		return jose.NewKeySet(s.remembered.Keys...)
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

// signed returns the sizes that were signed so far, one epoch after the other. Every note has to say what is kept
// beside it, and to contain the one before it, as far as somebody can still prove that.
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
		sizes = append(sizes, each.Size)
		tree := s.treeIn(each.Epoch)
		if each.Size > tree.Size() {
			continue // these entries are lost
		}
		if before.Origin == said.Origin {
			raw, err := tree.ConsistencyProof(before.Size, said.Size)
			if err != nil {
				t.Fatal(err)
			}
			if err := said.Contains(before, proofOf(raw)); err != nil {
				t.Errorf("%d in %d: %v", before.Size, said.Size, err)
			}
		}
		before = said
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
	return s.haltedBy(t, running, count, halt)
}

// haltedBy is halted for an event.
func (s *stage) haltedBy(t *testing.T, running *checkpoints.Signer, count int, expected string) (looks int) {
	t.Helper()
	if state, _ := running.Report(); state != checkpoints.Halted || running.Fault() == nil {
		t.Errorf("%s because of %v", state, running.Fault())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.kept) != count {
		t.Errorf("%d checkpoints, expected %d", len(s.kept), count)
	}
	if other := slices.IndexFunc(s.heard, func(event string) bool { return event != expected }); other >= 0 {
		t.Errorf("heard %s", s.heard[other])
	}
	looks, s.heard = len(s.heard), nil
	return looks
}

// created returns the event about the checkpoint of a size.
func (s *stage) created(size uint64) string { return s.createdIn(s.epoch, size) }

// createdIn returns the event about the checkpoint of an epoch.
func (s *stage) createdIn(epoch, size uint64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	of := treeOf(epoch, s.treeIn(epoch), size)
	return `k13.checkpoint.created {"epoch":` + strconv.FormatUint(epoch, 10) + `,"size":` +
		strconv.FormatUint(size, 10) + `,"root":"` + string(of.Root) + `"}`
}
