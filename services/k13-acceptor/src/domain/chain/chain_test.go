package chain_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
)

// draft returns an entry with a key; the text makes its content.
func draft(key, text string) intake.Draft {
	return intake.Draft{Key: key, Entry: entry.Entry{
		Type: "f.question", Version: 1, Source: "spiffe://test/k05",
		Run: "0193c1a2-0000-7000-8000-000000000000", Purpose: "answer",
		Fields: jsontext.Value(fmt.Sprintf(`{"data_class":%q}`, text)),
	}}
}

// drafts returns an entry for each key.
func drafts(keys ...string) []intake.Draft {
	made := make([]intake.Draft, len(keys))
	for index, key := range keys {
		made[index] = draft(key, "content-of-"+key)
	}
	return made
}

// start runs a chain over a state until the test or stop ends it.
func start(t *testing.T, over *state) (running *chain.Chain, stop func()) {
	t.Helper()
	running = chain.New(over.epoch, over.ports(), slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- running.Run(ctx) }()
	stop = func() {
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	}
	synctest.Wait()
	return running, stop
}

// write adds entries that must be confirmed.
func write(t *testing.T, to *chain.Chain, drafts ...intake.Draft) []chain.Place {
	t.Helper()
	places, err := to.Write(t.Context(), drafts)
	if err != nil {
		t.Fatal(err)
	}
	return places
}

// halted returns the reason why a chain takes nothing.
func halted(t *testing.T, stopped *chain.Chain) chain.Reason {
	t.Helper()
	var halt *chain.Halt
	if _, err := stopped.Write(t.Context(), []intake.Draft{draft("late", "a")}); !errors.As(err, &halt) {
		t.Fatalf("error %v, expected a halt", err)
	}
	return halt.Reason
}

func TestARoundIsInTheIndexBeforeItIsInTheLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := newState(1)
		running, stop := start(t, over)
		defer stop()
		places := write(t, running, draft("1", "a"), draft("2", "b"))
		if !slices.Equal(over.calls, []string{"reserve", "append"}) {
			t.Errorf("calls %v", over.calls)
		}
		if places[0].Sequence != 0 || places[1].Sequence != 1 || running.Head().Size != 2 {
			t.Errorf("places %v, head %v", places, running.Head())
		}
		if err := over.broken(); err != nil {
			t.Error(err)
		}
	})
}

func TestARepeatedKeyKeepsItsPlace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		running, stop := start(t, newState(1))
		defer stop()
		first := write(t, running, draft("1", "a"), draft("2", "b"))
		again := write(t, running, draft("2", "b"), draft("3", "c"), draft("3", "c"))
		if again[0] != first[1] {
			t.Errorf("the same entry has two places: %v and %v", first[1], again[0])
		}
		if again[1] != again[2] || again[1].Sequence != 2 {
			t.Errorf("a key given twice in one call has places %v", again[1:])
		}
	})
}

func TestAConflictLeavesNothingOfItsBatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		running, stop := start(t, newState(1))
		defer stop()
		write(t, running, draft("1", "a"))
		for _, batch := range [][]intake.Draft{
			{draft("2", "b"), draft("1", "other")},
			{draft("2", "b"), draft("3", "c"), draft("3", "other")},
		} {
			if _, err := running.Write(t.Context(), batch); !errors.Is(err, chain.ErrConflict) {
				t.Errorf("error %v", err)
			}
		}
		if size := running.Head().Size; size != 1 {
			t.Errorf("%d entries", size)
		}
		if place := write(t, running, draft("2", "z")); place[0].Sequence != 1 {
			t.Errorf("a key of a refused batch is used up: %v", place)
		}
	})
}

func TestAFailureHaltsUntilBothStoresAgreeAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := newState(1)
		running, stop := start(t, over)
		defer stop()
		write(t, running, draft("1", "a"))
		over.set(func() { over.chance = 1 })
		time.Sleep(6 * time.Second) // the probe finds it, although nobody writes
		if reason := halted(t, running); reason != chain.Log {
			t.Errorf("reason %s", reason)
		}
		over.set(func() { over.chance = 0 })
		time.Sleep(2 * time.Second)
		if place := write(t, running, draft("2", "b")); place[0].Sequence != 1 {
			t.Errorf("place %v", place)
		}
	})
}

func TestStorageThatWasChangedFromOutsideHalts(t *testing.T) {
	for name, change := range map[string]func(*state){
		"entries lost":     func(s *state) { s.log = s.log[:1] },
		"entry replaced":   func(s *state) { s.log[2] = slices.Clone(s.log[1]) },
		"index of another": func(s *state) { s.leaves[2] = entry.Empty },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over := newState(1)
				running, stop := start(t, over)
				for _, key := range []string{"1", "2", "3"} {
					write(t, running, draft(key, "a"))
				}
				stop()
				change(over)
				running, stop = start(t, over)
				defer stop()
				if reason := halted(t, running); reason != chain.Consistency {
					t.Errorf("reason %s", reason)
				}
				time.Sleep(time.Minute)
				if reason := halted(t, running); reason != chain.Consistency {
					t.Errorf("the halt ended by itself with reason %s", reason)
				}
			})
		})
	}
}

// The comparison after a failure looks at the last entries only. It must not end the halt while an
// entry further back is still wrong.
func TestAnEntryThatWasChangedHaltsUntilItIsRightAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := newState(1)
		running, stop := start(t, over)
		defer stop()
		write(t, running, draft("1", "a"))
		write(t, running, draft("2", "b"))
		over.set(func() { over.changed[0] = true })
		var halt *chain.Halt
		if _, err := running.Write(t.Context(), []intake.Draft{draft("1", "a")}); !errors.As(err, &halt) {
			t.Fatalf("a repeat of the changed entry got %v", err)
		}
		time.Sleep(time.Minute)
		if reason := halted(t, running); reason != chain.Consistency {
			t.Errorf("reason %s", reason)
		}
		over.set(func() { delete(over.changed, 0) })
		time.Sleep(2 * time.Second)
		if place := write(t, running, draft("1", "a")); place[0].Sequence != 0 {
			t.Errorf("place %v", place)
		}
	})
}

func TestALostIndexIsRebuiltFromTheLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := newState(1)
		running, stop := start(t, over)
		for number := range 7 {
			write(t, running, draft(fmt.Sprint(number), "a"))
		}
		stop()
		over.leaves, over.keys, over.contents = nil, map[chain.Key]uint64{}, map[uint64][]byte{}
		running, stop = start(t, over)
		defer stop()
		if place := write(t, running, draft("new", "a")); place[0].Sequence != 7 {
			t.Errorf("place %v", place)
		}
		if err := over.broken(); err != nil {
			t.Error(err)
		}
	})
}

func TestNobodyWritesForACallerWhoHasGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		running, stop := start(t, newState(1))
		defer stop()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := running.Write(ctx, []intake.Draft{draft("1", "a")}); !errors.Is(err, context.Canceled) {
			t.Errorf("error %v", err)
		}
		synctest.Wait()
		if size := running.Head().Size; size != 0 {
			t.Errorf("%d entries", size)
		}
	})
}

// Whatever fails and whenever: what was confirmed is in the log at its place, a key has one entry, and
// every entry names the one before it (K13 LLD 9, properties).
func TestConfirmedEntriesSurviveEveryFailure(t *testing.T) {
	for seed := range uint64(40) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over := newState(seed)
				over.chance = 0.15
				confirmed := map[string]chain.Place{}
				for range 3 {
					running, stop := guard(t, over)
					hammer(t, running, seed, confirmed)
					stop() // a restart at any time
					over.sign()
				}
				over.chance = 0
				_, stop := start(t, over)
				defer stop()
				if err := over.broken(); err != nil {
					t.Fatal(err)
				}
				if len(confirmed) == 0 {
					t.Error("no entry was confirmed, so the test shows nothing")
				}
				for key, place := range confirmed {
					if entry.Leaf(over.log[place.Sequence]) != place.Leaf {
						t.Errorf("entry %s is not at its place %d", key, place.Sequence)
					}
				}
			})
		})
	}
}

// hammer lets several callers write batches with few keys, so that repeats are common, and notes
// what they were told.
func hammer(t *testing.T, to *chain.Chain, seed uint64, confirmed map[string]chain.Place) {
	t.Helper()
	var callers sync.WaitGroup
	var mu sync.Mutex
	for number := range uint64(4) {
		random := rand.New(rand.NewPCG(seed, number+1)) //nolint:gosec // a test that can be repeated, no secret
		callers.Go(func() {
			for range 25 {
				batch := make([]intake.Draft, 1+random.IntN(4))
				for index := range batch {
					key := fmt.Sprint(random.IntN(60))
					batch[index] = draft(key, "content-of-"+key)
				}
				places, err := to.Write(t.Context(), batch)
				if err != nil {
					if errors.Is(err, chain.ErrContradiction) {
						t.Errorf("nobody has changed anything: %v", err)
					}
					time.Sleep(time.Duration(random.IntN(3000)) * time.Millisecond)
					continue
				}
				mu.Lock()
				for index, place := range places {
					key := batch[index].Key
					if earlier, told := confirmed[key]; told && earlier != place {
						t.Errorf("key %s has the places %v and %v", key, earlier, place)
					}
					confirmed[key] = place
				}
				mu.Unlock()
			}
		})
	}
	callers.Wait()
}
