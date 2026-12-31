// Tests of the end of conversations with a store, a K17 and a chain that the test holds in its hands.

package endings_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/endings"
)

const (
	anna wire.Pseudonym = "p-anna"
	ben  wire.Pseudonym = "p-ben"
)

var errMissing = errors.New("not there")

// world is everything around the finisher.
type world struct {
	ended    map[wire.ID]endings.Ending
	inactive int
	known    time.Time

	covered map[wire.Pseudonym]bool
	asked   int
	holds   error

	// entries are the changes in the chain, e.g. "destroyed 1".
	entries []string
	written []endings.Ending
	since   time.Time
	chain   error
}

// newWorld has ended conversations with the given people, named 1, 2 and so on.
func newWorld(people ...wire.Pseudonym) *world {
	made := &world{ended: map[wire.ID]endings.Ending{}, covered: map[wire.Pseudonym]bool{}}
	for index, person := range people {
		id := wire.ID(fmt.Sprint(index + 1))
		made.ended[id] = endings.Ending{Conversation: id, Person: person, Reason: endings.Person, Questions: 2}
	}
	return made
}

func (w *world) CloseInactive(_ context.Context, since time.Time, most int) (int, error) {
	w.since = since
	closed := min(w.inactive, most)
	w.inactive -= closed
	return closed, nil
}

func (w *world) Ended(_ context.Context, after wire.ID, most int) ([]endings.Ending, error) {
	var found []endings.Ending
	for _, id := range slices.Sorted(maps.Keys(w.ended)) {
		if id > after && len(found) < most {
			found = append(found, w.ended[id])
		}
	}
	return found, nil
}

func (w *world) Record(_ context.Context, id wire.ID) error {
	ending := w.ended[id]
	ending.Recorded = true
	w.ended[id] = ending
	return nil
}

func (w *world) Destroy(_ context.Context, id wire.ID) (bool, error) {
	_, found := w.ended[id]
	delete(w.ended, id)
	return found, nil
}

func (w *world) Repeat(ctx context.Context, ending endings.Ending, destroyed bool) (bool, error) {
	if destroyed {
		return w.Destroy(ctx, ending.Conversation)
	}
	w.ended[ending.Conversation] = ending
	return true, nil
}

func (w *world) Known(context.Context) (time.Time, error) { return w.known, nil }

func (w *world) KnowUntil(_ context.Context, until time.Time) error {
	w.known = until
	return nil
}

func (w *world) Keep(_ context.Context, person wire.Pseudonym) (bool, error) {
	w.asked++
	return w.covered[person], w.holds
}

func (w *world) Closed(_ context.Context, ending endings.Ending) error {
	return w.write("closed", ending)
}

func (w *world) Destroyed(_ context.Context, ending endings.Ending) error {
	return w.write("destroyed", ending)
}

func (w *world) write(change string, ending endings.Ending) error {
	if w.chain == nil {
		w.entries = append(w.entries, change+" "+string(ending.Conversation))
	}
	return w.chain
}

func (w *world) Endings(
	_ context.Context, since time.Time, take func(ending endings.Ending, destroyed bool) error,
) error {
	w.since = since
	for _, each := range w.written {
		if err := take(each, !each.Recorded); err != nil {
			return err
		}
	}
	return w.chain
}

// finisher returns the finisher of the world, with thirty days of retention.
func (w *world) finisher() *endings.Finisher { return endings.New(w, w, w, 30*24*time.Hour) }

func TestWithoutALegalHoldTheContentGoesAtOnce(t *testing.T) {
	world := newWorld(anna)
	gone, err := world.finisher().Finish(t.Context(), world.ended["1"])
	if !gone || err != nil || len(world.ended) > 0 {
		t.Errorf("gone %v, %v, left %v", gone, err, world.ended)
	}
	if !slices.Equal(world.entries, []string{"destroyed 1"}) {
		t.Errorf("the chain has %q", world.entries)
	}
}

func TestUnderALegalHoldTheContentStays(t *testing.T) {
	world := newWorld(anna, ben)
	world.covered[anna] = true
	finisher := world.finisher()
	for range 2 {
		if err := finisher.Round(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if finisher.Left() != 1 || finisher.Fault() != nil || !world.ended["1"].Recorded {
		t.Errorf("%d left, fault %v, conversations %v", finisher.Left(), finisher.Fault(), world.ended)
	}
	world.covered[anna] = false
	if err := finisher.Round(t.Context()); err != nil || finisher.Left() != 0 {
		t.Errorf("after the hold: %d left, %v", finisher.Left(), err)
	}
	if !slices.Equal(world.entries, []string{"closed 1", "destroyed 2", "destroyed 1"}) {
		t.Errorf("the chain has %q", world.entries)
	}
}

func TestWithoutAnAnswerFromK17NothingIsDestroyed(t *testing.T) {
	world := newWorld(anna, ben, anna)
	world.holds = errMissing
	finisher := world.finisher()
	if err := finisher.Round(t.Context()); !errors.Is(err, errMissing) {
		t.Errorf("the round says %v", err)
	}
	if world.asked != 1 {
		t.Errorf("K17 was asked %d times although it does not answer", world.asked)
	}
	if finisher.Left() != 3 || !errors.Is(finisher.Fault(), errMissing) {
		t.Errorf("%d left, fault %v", finisher.Left(), finisher.Fault())
	}
	if !slices.Equal(world.entries, []string{"closed 1", "closed 2", "closed 3"}) {
		t.Errorf("the chain has %q", world.entries)
	}
	world.holds = nil
	if err := finisher.Round(t.Context()); err != nil || len(world.ended) != 0 || finisher.Fault() != nil {
		t.Errorf("with an answer: %v, left %v, fault %v", err, world.ended, finisher.Fault())
	}
	if world.asked != 3 {
		t.Errorf("K17 was asked %d times about two people", world.asked-1)
	}
}

func TestWithoutEvidenceNothingIsDestroyed(t *testing.T) {
	world := newWorld(anna, ben)
	world.chain = errMissing
	finisher := world.finisher()
	if gone, err := finisher.Finish(t.Context(), world.ended["1"]); gone || !errors.Is(err, errMissing) {
		t.Errorf("gone %v, %v", gone, err)
	}
	if err := finisher.Round(t.Context()); !errors.Is(err, errMissing) || len(world.ended) != 2 {
		t.Errorf("the round says %v, left %v", err, world.ended)
	}
}

func TestRetentionEndsWhatNobodyUses(t *testing.T) {
	world := newWorld()
	world.inactive = 1200
	finisher := world.finisher()
	noon := time.Date(2026, 3, 31, 12, 0, 0, 0, time.UTC)
	finisher.Now = func() time.Time { return noon }
	if err := finisher.Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	if world.inactive != 0 || !world.since.Equal(noon.AddDate(0, 0, -30)) {
		t.Errorf("%d are still open, looked for those since %s", world.inactive, world.since)
	}
	ended := endings.Ending{Conversation: "1", Person: anna, Reason: endings.Retention}
	world.ended["1"], world.covered[anna] = ended, true
	if err := finisher.Round(t.Context()); err != nil || len(world.entries) != 0 {
		t.Errorf("%v; the chain has %q, but the next round after a restore finds it anyway", err, world.entries)
	}
}

func TestARestoredDatabaseLearnsWhatHasEnded(t *testing.T) {
	world := newWorld(anna, ben)
	backup, start := time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC), time.Date(2026, 3, 9, 8, 0, 0, 0, time.UTC)
	world.known = backup
	world.written = []endings.Ending{
		{Conversation: "1", Reason: endings.Person},
		{Conversation: "9", Reason: endings.Retention},
		{Conversation: "3", Reason: endings.Erasure, Recorded: true},
	}
	finisher := world.finisher()
	finisher.Now = func() time.Time { return start }
	if finisher.Repeated() == nil {
		t.Error("the chain counts as read before it was")
	}
	repeated, err := finisher.Repeat(t.Context())
	if err != nil || repeated != 2 || finisher.Repeated() != nil {
		t.Errorf("%d were there, %v, %v", repeated, err, finisher.Repeated())
	}
	if left := slices.Sorted(maps.Keys(world.ended)); !slices.Equal(left, []wire.ID{"2", "3"}) {
		t.Errorf("left are %q", left)
	}
	if !world.since.Equal(backup.AddDate(0, 0, -1)) || !world.known.Equal(start) {
		t.Errorf("the chain was read since %s, and the store knows it until %s", world.since, world.known)
	}
	world.chain = errMissing
	finisher = world.finisher()
	if _, err := finisher.Repeat(t.Context()); !errors.Is(err, errMissing) || !errors.Is(finisher.Repeated(), err) {
		t.Errorf("a chain that does not answer gives %v, %v", err, finisher.Repeated())
	}
	if !world.known.Equal(start) {
		t.Errorf("without an answer the store knows everything until %s", world.known)
	}
}
