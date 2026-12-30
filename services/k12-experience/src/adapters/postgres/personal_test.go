package postgres_test

import (
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/entries"
)

const anna wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"

// adds puts an entry into a store.
func (s *stage) adds(person wire.Pseudonym, request string) (bool, error) {
	return s.AddEntry(s.t.Context(), person, entries.Kept{ID: wire.NewID(), Request: request, Sealed: []byte("x")})
}

func TestTheFirstKeyOfAStoreCounts(t *testing.T) {
	made, ctx := open(t), t.Context()
	if _, known, err := made.Personal(ctx, anna); err != nil || known {
		t.Errorf("a store before the first entry: %v", err)
	}
	for _, key := range []string{"first", "second"} {
		if err := made.AddPersonal(ctx, anna, "k12.user/test@1", []byte(key)); err != nil {
			t.Fatal(err)
		}
	}
	store, known, err := made.Personal(ctx, anna)
	if err != nil || !known || string(store.Wrapped) != "first" || len(store.Entries) != 0 {
		t.Errorf("the store is %+v, %v, %v", store, known, err)
	}
}

// The limit also holds when many entries come at the same time.
func TestTheLimitOfAStoreHolds(t *testing.T) {
	made := open(t)
	if err := made.AddPersonal(t.Context(), anna, "k12.user/test@1", []byte("key")); err != nil {
		t.Fatal(err)
	}
	for number := range entries.Most - 1 {
		if added, err := made.adds(anna, strconv.Itoa(number)); err != nil || !added {
			t.Fatalf("entry %d: %v, %v", number, added, err)
		}
	}
	if added, err := made.adds(anna, "0"); err != nil || added {
		t.Errorf("a repeat: %v, %v", added, err)
	}
	var group sync.WaitGroup
	var more atomic.Int32
	for number := range 5 {
		group.Go(func() {
			added, err := made.adds(anna, "at the same time "+strconv.Itoa(number))
			if added {
				more.Add(1)
			} else if !errors.Is(err, entries.ErrFull) {
				t.Errorf("refused with %v", err)
			}
		})
	}
	group.Wait()
	if more.Load() != 1 {
		t.Errorf("%d entries in the last place", more.Load())
	}
	if number := made.text("SELECT count(*)::text FROM personal.entry"); number != strconv.Itoa(entries.Most) {
		t.Errorf("%s entries", number)
	}
}
