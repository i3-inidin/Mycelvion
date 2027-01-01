// Tests of a component that follows its own entries.

package evidence_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// follower is a component that writes entries and reads them back.
type follower struct {
	*evidence.Writer
	*evidence.Reader

	t     *testing.T
	ctx   context.Context
	chain *trusttest.Chain
	// known are the entries that are in the chain, found those that were read last.
	known, found []wire.EvidenceRef
	mark         evidence.Mark
}

// newFollower returns a component with an empty chain.
func newFollower(t *testing.T) *follower {
	t.Helper()
	kernel := trusttest.New(t)
	calls := kernel.Client("k03", evidence.Provider(kernel.Chain.Address), nil)
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall("system.policy-sets"))
	t.Cleanup(cancel)
	return &follower{
		Writer: evidence.NewWriter("k03", calls, servicetest.Catalogue(t, "k03")), Reader: evidence.NewReader(calls),
		t: t, ctx: ctx, chain: kernel.Chain,
	}
}

// add writes entries and returns their places.
func (f *follower) add(count int) []wire.EvidenceRef {
	f.t.Helper()
	before := len(f.known)
	for range count {
		place, err := f.Write(f.ctx, decision("", "allowed"))
		if err != nil {
			f.t.Fatal(err)
		}
		f.known = append(f.known, place)
	}
	return slices.Clone(f.known[before:])
}

// take notes an entry that was read.
func (f *follower) take(entry evidence.Stored) error {
	f.found = append(f.found, entry.Reference())
	return nil
}

// reads checks what follows the mark, and moves it.
func (f *follower) reads(when string, expected []wire.EvidenceRef) {
	f.t.Helper()
	var err error
	f.found = nil
	f.mark, err = f.After(f.ctx, "f.access", f.mark, f.take)
	if err != nil || !slices.Equal(f.found, expected) {
		f.t.Errorf("%s: found %v instead of %v, %v", when, f.found, expected, err)
	}
}

// Whoever has read all entries once only has to ask for what follows the last one.
func TestAComponentLearnsWhatHasBeenAdded(t *testing.T) {
	follower := newFollower(t)
	for _, count := range []int{0, 5, 0, 1} {
		follower.reads("what was added", follower.add(count))
	}
}

// After a loss K13 goes on in a new epoch, where the numbers begin again (K13 LLD 6.1). What is left of the ones
// before still counts, and what a component has read can be among what was lost.
func TestAComponentReadsAllEpochs(t *testing.T) {
	follower := newFollower(t)
	follower.reads("at first", follower.add(5))
	epoch := uint64(1)
	for _, left := range []int{4, 0, 1} {
		follower.chain.Lose(left)
		if now, err := follower.Epoch(follower.ctx, "f.access"); err != nil || now != epoch+1 {
			t.Errorf("after epoch %d: epoch %d, %v", epoch, now, err)
		}
		follower.known = follower.known[:len(follower.known)-5+left]
		epoch++
		_, err := follower.After(follower.ctx, "f.access", follower.mark, follower.take)
		if !errors.Is(err, evidence.ErrEpoch) {
			t.Errorf("nobody learns of the loss: %v", err)
		}
		follower.mark = evidence.Mark{}
		follower.reads("after the loss", follower.known)
		follower.reads("in the new epoch", follower.add(5))
		follower.reads("in the same epoch", nil)
	}
	follower.found = nil
	err := follower.Each(follower.ctx, "f.access", time.Unix(0, 0), follower.take)
	if current := follower.known[len(follower.known)-5:]; err != nil || !slices.Equal(follower.found, current) {
		t.Errorf("each entry of the current epoch: %v instead of %v, %v", follower.found, current, err)
	}
}

// After a restore a component repeats what it has proven, also before a loss of the chain.
func TestAComponentFindsItsEntriesSinceATime(t *testing.T) {
	follower := newFollower(t)
	follower.add(4)
	time.Sleep(2 * time.Millisecond)
	since := time.Now()
	expected := follower.add(4)
	follower.chain.Lose(8)
	expected = append(expected, follower.add(4)...)
	follower.chain.Lose(4)
	err := follower.Since(follower.ctx, "f.access", since, follower.take)
	if err != nil || !slices.Equal(follower.found, expected) {
		t.Errorf("found %v instead of %v, %v", follower.found, expected, err)
	}
}

// Whoever cannot take an entry gets it again, wherever it stands.
func TestAnEntryThatWasNotTakenComesAgain(t *testing.T) {
	follower := newFollower(t)
	follower.add(5)
	follower.chain.Lose(5)
	follower.add(5)
	broken, isBroken := errors.New("not now"), false
	err := broken
	for tries := 0; errors.Is(err, broken) && tries <= 10; tries++ {
		follower.mark, err = follower.After(follower.ctx, "f.access", follower.mark, func(entry evidence.Stored) error {
			if isBroken = !isBroken; isBroken {
				return broken
			}
			return follower.take(entry)
		})
	}
	if err != nil || !slices.Equal(follower.found, follower.known) {
		t.Errorf("found %v instead of %v, %v", follower.found, follower.known, err)
	}
}

// Another unit of the component can have written an entry that this one would act upon, for example before K13 has
// refused that.
func TestAnEntryOfSomebodyElseEndsTheReading(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	calls := kernel.Client("k09", evidence.Provider(kernel.Chain.Address), nil)
	deletion := evidence.Entry{Type: "w.deletion", Fields: map[string]any{
		"original": wire.NewID(), "reason": "erasure", "deletion_sequence": 1,
	}}
	if _, err := evidence.NewWriter("k09", calls, servicetest.Catalogue(t, "k09")).Write(ctx, deletion); err != nil {
		t.Fatal(err)
	}
	reader, count := evidence.NewReader(calls), 0
	take := func(entry evidence.Stored) error {
		if count++; entry.Source != "spiffe://test/k09" {
			t.Errorf("an entry by %q was taken", entry.Source)
		}
		return nil
	}
	own := kernel.Chain.Only(t, "w.deletion")
	if err := reader.Since(ctx, "w.deletion", time.Unix(0, 0), take); err != nil || count != 1 {
		t.Fatalf("%d entries before, %v", count, err)
	}
	forged := own
	forged.Source = "k09-connector-files"
	kernel.Chain.Forge(t, forged)
	for name, read := range map[string]func() error{
		"since": func() error { return reader.Since(ctx, "w.deletion", time.Unix(0, 0), take) },
		"each":  func() error { return reader.Each(ctx, "w.deletion", time.Unix(0, 0), take) },
		"after": func() error {
			_, err := reader.After(ctx, "w.deletion", evidence.Mark{}, take)
			return err
		},
		"of a run": func() error { return reader.OfRun(ctx, own.Run, "w.deletion", 0, take) },
	} {
		err := read()
		const place = `entry 1 of epoch 1, type w.deletion, by "spiffe://test/k09-connector-files", hash sha256:`
		if !errors.Is(err, evidence.ErrWriter) || !strings.Contains(err.Error(), place) || count != 1 {
			t.Errorf("%s: %d entries were taken, %v", name, count, err)
		}
	}
}
