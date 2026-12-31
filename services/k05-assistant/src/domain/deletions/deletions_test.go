// Tests of following the deletions of K09, with a store, a log and a chain that the test holds in its hands.

package deletions_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
)

var errDown = errors.New("down")

// world is everything around the cleaner.
type world struct {
	kept    map[wire.ID]answers.Answer
	known   []deletions.Loss
	reached int64
	before  time.Time
	broken  []wire.ID
	tried   []wire.ID

	// log are the deletions of K09; the first one has the number 1.
	log     []wire.ID
	down    error
	entries []string
	chain   error
}

func (w *world) Reached(context.Context) (int64, error) { return w.reached, nil }

func (w *world) Learn(_ context.Context, gone []deletions.Loss, reached int64) error {
	w.known, w.reached = append(w.known, gone...), reached
	return nil
}

func (w *world) Citing(_ context.Context, after wire.ID, most int) ([]deletions.Citing, error) {
	var found []deletions.Citing
	for _, id := range slices.Sorted(maps.Keys(w.kept)) {
		originals, gone := w.kept[id].Originals(), []deletions.Loss{}
		for _, each := range w.known {
			if slices.Contains(originals, each.Source) {
				gone = append(gone, each)
			}
		}
		if id > after && len(gone) > 0 && len(found) < most {
			found = append(found, deletions.Citing{Conversation: "talk " + id, Answer: id, Gone: gone})
		}
	}
	return found, nil
}

func (w *world) Change(
	_ context.Context, which deletions.Citing, change func(answers.Answer) (answers.Answer, error),
) error {
	if w.tried = append(w.tried, which.Answer); slices.Contains(w.broken, which.Answer) {
		return fmt.Errorf("answer %s: %w", which.Answer, errStuck)
	}
	changed, err := change(w.kept[which.Answer])
	if err == nil {
		w.kept[which.Answer] = changed
	}
	return err
}

func (w *world) Forget(_ context.Context, before time.Time) error {
	w.before = before
	return nil
}

// After returns two deletions at a time.
func (w *world) After(_ context.Context, number int64) (deletions.Part, error) {
	end := int64(len(w.log))
	from, to := min(number, end), min(number+2, end)
	return deletions.Part{Gone: deleted(w.log[from:to]...), Last: to, End: end}, w.down
}

func (w *world) ClaimsRemoved(
	_ context.Context, conversation wire.ID, lost deletions.Loss, claims int,
) error {
	if w.chain == nil {
		w.entries = append(w.entries, fmt.Sprintf("%s: %s %s, %d", conversation, lost.Source, lost.Reason, claims))
	}
	return w.chain
}

// deleted returns the losses that deletions are.
func deleted(originals ...wire.ID) (gone []deletions.Loss) {
	for _, each := range originals {
		gone = append(gone, deletions.Loss{Source: each, Reason: deletions.SourceDeleted})
	}
	return gone
}

// keep adds an answer with one claim for each original.
func (w *world) keep(id wire.ID, originals ...wire.ID) {
	if w.kept == nil {
		w.kept = map[wire.ID]answers.Answer{}
	}
	made := answers.Answer{ID: id}
	for _, each := range originals {
		made.Claims = append(made.Claims, answers.Claim{Citations: []answers.Citation{{Original: each}}})
	}
	w.kept[id] = made
}

// left returns how many claims an answer still has.
func (w *world) left(id wire.ID) int { return len(w.kept[id].Claims) }

func (w *world) cleaner() *deletions.Cleaner { return deletions.New(w, w, w, passing) }

func TestWhatRestsOnDeletedOriginalsGoes(t *testing.T) {
	world := &world{log: []wire.ID{"a", "b", "c"}}
	world.keep("1", "a", "x", "c")
	world.keep("2", "x")
	cleaner, noon := world.cleaner(), time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)
	cleaner.Now = func() time.Time { return noon }
	if err := cleaner.Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	if world.left("1") != 1 || world.kept["1"].RemovedClaims != 2 || world.left("2") != 1 {
		t.Errorf("left is %+v", world.kept)
	}
	want := []string{"talk 1: a source_deleted, 1", "talk 1: c source_deleted, 1"}
	if !slices.Equal(world.entries, want) {
		t.Errorf("the chain has %q", world.entries)
	}
	if world.reached != 3 || !world.before.Equal(noon.Add(-10*time.Minute)) {
		t.Errorf("reached is %d, forgotten what is older than %s", world.reached, world.before)
	}
	// An answer that was in work meanwhile.
	world.keep("3", "b")
	if err := cleaner.Round(t.Context()); err != nil || world.left("3") != 0 {
		t.Errorf("a late answer has %d claims, %v", world.left("3"), err)
	}
}

func TestAShorterLogCountsFromItsBeginning(t *testing.T) {
	world := &world{log: []wire.ID{"a", "b", "c"}, reached: 7}
	world.keep("1", "a")
	cleaner, restored := world.cleaner(), 0
	cleaner.Restored = func() { restored++ }
	if err := errors.Join(cleaner.Round(t.Context()), cleaner.Round(t.Context())); err != nil {
		t.Fatal(err)
	}
	if restored != 1 {
		t.Errorf("a restore was noticed %d times", restored)
	}
	if world.reached != 3 || world.left("1") != 0 {
		t.Errorf("reached is %d, left are %d claims", world.reached, world.left("1"))
	}
	world.log = nil
	if err := world.cleaner().Round(t.Context()); err != nil || world.reached != 0 {
		t.Errorf("with an empty log reached is %d, %v", world.reached, err)
	}
}

func TestWithoutK09WhatIsKnownGoesAllTheSame(t *testing.T) {
	world := &world{known: deleted("a"), reached: 1, down: errDown}
	world.keep("1", "a")
	cleaner := world.cleaner()
	if err := cleaner.Round(t.Context()); !errors.Is(err, errDown) || cleaner.Fault() == nil {
		t.Errorf("the round ends with %v", err)
	}
	if world.left("1") != 0 || world.reached != 1 {
		t.Errorf("reached is %d, left are %d claims", world.reached, world.left("1"))
	}
	world.down = nil
	world.log = []wire.ID{"a"}
	if err := cleaner.Round(t.Context()); err != nil || cleaner.Fault() != nil {
		t.Errorf("then it ends with %v", err)
	}
}

func TestNothingGoesWithoutItsProof(t *testing.T) {
	world := &world{log: []wire.ID{"a"}, chain: errDown}
	world.keep("1", "a")
	if err := world.cleaner().Round(t.Context()); !errors.Is(err, errDown) {
		t.Errorf("the round ends with %v", err)
	}
	if world.left("1") != 1 || !world.before.IsZero() {
		t.Error("something went, or is forgotten")
	}
}

func TestABrokenAnswerDoesNotHoldUpOthers(t *testing.T) {
	world := &world{log: []wire.ID{"a"}, broken: []wire.ID{"1"}}
	for number := range 7 {
		world.keep(wire.ID(fmt.Sprint(number+1)), "a")
	}
	if err := world.cleaner().Round(t.Context()); !errors.Is(err, errStuck) || world.left("7") != 0 {
		t.Errorf("the last answer has %d claims, %v", world.left("7"), err)
	}
	if !world.before.IsZero() {
		t.Error("what still has to go is forgotten")
	}
	world.keep("7", "a")
	world.broken = []wire.ID{"1", "2", "3", "4"}
	for _, id := range world.broken {
		world.keep(id, "a")
	}
	if err := world.cleaner().Round(t.Context()); !errors.Is(err, errStuck) || world.left("7") != 0 {
		t.Errorf("after many failures the last answer has %d claims, %v", world.left("7"), err)
	}
}
