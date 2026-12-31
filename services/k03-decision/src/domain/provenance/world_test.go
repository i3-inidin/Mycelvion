// An evidence chain and a store in memory, for all tests of this package.

package provenance

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

const (
	dora wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	gina wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
)

// world is a chain, and a store in which a switch has its effect.
type world struct {
	t       *testing.T
	history *History
	chain   []Proof
	// given is how many entries the history has taken, and hasLost that the next question learns of a loss.
	given   int
	hasLost bool
	// epoch is the one that takes entries, and heard what was told about versions from before.
	epoch uint64
	heard []string
	// stored are the versions in force, and asked is how often somebody wanted them.
	stored []lifecycle.Version
	asked  int
	// during happens once, right after the store has been asked.
	during func()
	// The failures of each source, and of what the history writes itself.
	noChain, noStore, noEnd error
	// noKeys is why nobody can check a signature. A locked key counts no more.
	noKeys   error
	isLocked bool
	// slow is how long the keys take to arrive, and checks how often somebody wanted them.
	slow   time.Duration
	checks int
}

// newWorld returns an empty chain and an empty store.
func newWorld(t *testing.T) *world {
	t.Helper()
	made := &world{t: t, epoch: 1}
	made.restart()
	return made
}

// restart lets another instance begin.
func (w *world) restart() {
	w.given, w.hasLost, w.heard = 0, false, nil
	w.history = New(w, w, func(version lifecycle.Version, since uint64) {
		w.heard = append(w.heard, fmt.Sprintf("%s %d since epoch %d", version.Set, version.Number, since))
	})
}

// Epoch implements Chain.
func (w *world) Epoch() uint64 { return w.epoch }

// Next implements Chain.
func (w *world) Next(_ context.Context, take func(proof Proof) error) error {
	if w.hasLost {
		w.given, w.hasLost = 0, false
		return ErrLost
	}
	for ; w.noChain == nil && w.given < len(w.chain); w.given++ {
		if err := take(w.chain[w.given]); err != nil {
			return err
		}
	}
	return w.noChain
}

// End implements Chain.
func (w *world) End(_ context.Context, begun Proof, version lifecycle.Version) error {
	if w.noEnd == nil {
		w.write(Proof{
			Set: version.Set, Version: version.Number, Change: InForce, Hash: version.Hash, Switch: begun.Leaf,
		})
	}
	return w.noEnd
}

// Check implements Seals. The signature of these tests is the statement itself.
func (w *world) Check(context.Context) Verify {
	w.checks++
	time.Sleep(w.slow)
	return func(statement []byte, signature jsontext.Value) error {
		if w.noKeys == nil && (w.isLocked || !bytes.Equal(statement, signature)) {
			return fmt.Errorf("%w: another one", ErrSignature)
		}
		return w.noKeys
	}
}

// inForce returns what the store has at this moment.
func (w *world) inForce(context.Context) ([]lifecycle.Version, error) {
	w.asked++
	found, during := slices.Clone(w.stored), w.during
	w.during = nil
	if during != nil {
		during()
	}
	return found, w.noStore
}

// inArea returns what the store has in an area at this moment.
func (w *world) inArea(ctx context.Context, area wire.Area) ([]lifecycle.Version, error) {
	found, err := w.inForce(ctx)
	return slices.DeleteFunc(found, func(version lifecycle.Version) bool { return version.Area != area }), err
}

// write adds an entry to the chain. Its place gives it its hash.
func (w *world) write(proof Proof) {
	proof.Leaf, proof.Epoch = wire.SHA256([]byte(strconv.Itoa(len(w.chain)))), w.epoch
	w.chain = append(w.chain, proof)
}

// lose takes entries away from the end of the chain, which goes on in a new epoch.
func (w *world) lose(count int) {
	w.chain, w.hasLost = w.chain[:len(w.chain)-count], true
	w.epoch++
}

// last returns the last entry of the chain.
func (w *world) last() Proof {
	return w.chain[len(w.chain)-1]
}

// step writes what somebody does with a version.
func (w *world) step(person wire.Pseudonym, version lifecycle.Version, change lifecycle.Change) {
	w.write(Proof{
		Area: version.Area, Person: person, Set: version.Set, Version: version.Number, Change: change,
		Hash: version.Hash,
	})
}

// approved returns a version that Dora has proposed and Gina approved.
func (w *world) approved(set string, area wire.Area, number int) lifecycle.Version {
	w.t.Helper()
	version := rules(w.t, set, area, number)
	w.step(dora, version, lifecycle.ToPropose)
	w.step(gina, version, lifecycle.ToApprove)
	return version
}

// put changes only the store.
func (w *world) put(version lifecycle.Version) {
	w.stored = lifecycle.Replace(w.stored, version)
}

// enforce puts a version into force, with its entry.
func (w *world) enforce(version lifecycle.Version, change lifecycle.Change) {
	w.step(dora, version, change)
	w.put(version)
}

// disputes returns what is wrong in which area.
func (w *world) disputes() map[wire.Area]error {
	w.t.Helper()
	found, err := w.history.Compare(w.t.Context(), w.inForce)
	if err != nil {
		w.t.Fatal(err)
	}
	return found
}

// agrees checks that nothing is wrong anywhere.
func (w *world) agrees(when string) {
	w.t.Helper()
	if found := w.disputes(); len(found) != 0 {
		w.t.Errorf("%s: %v", when, found)
	}
}

// rules returns a version with rules of its own and the signature of K03.
func rules(t *testing.T, set string, area wire.Area, number int) lifecycle.Version {
	t.Helper()
	version := lifecycle.Version{Tier: policy.Area, Number: number, Content: lifecycle.Content{
		Set: set, Area: area, Policies: "// " + strconv.Itoa(number), Disabled: []string{},
	}}
	hash, err := version.Digest()
	if err != nil {
		t.Fatal(err)
	}
	version.Hash = hash
	if version.Signature, err = version.Statement(); err != nil {
		t.Fatal(err)
	}
	return version
}
