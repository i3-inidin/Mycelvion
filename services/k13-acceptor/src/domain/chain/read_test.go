package chain_test

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

// reasonOf returns the reason of a halt, or fails the test.
func reasonOf(t *testing.T, err error) chain.Reason {
	t.Helper()
	var halt *chain.Halt
	if !errors.As(err, &halt) {
		t.Fatalf("error %v, expected a halt", err)
	}
	return halt.Reason
}

func TestReadersSeeOnlyWhatIsConfirmed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := newState(1)
		unknown := chain.New(1, over.ports(), slog.New(slog.DiscardHandler))
		if _, err := unknown.Entry(t.Context(), 1, 0); reasonOf(t, err) != chain.Log {
			t.Errorf("before index and log were compared: %v", err)
		}
		running, stop := start(t, over)
		defer stop()
		places := write(t, running, draft("1", "a"), draft("2", "b"))
		found, err := running.Entry(t.Context(), 1, 1)
		if err != nil || found.Leaf != places[1].Leaf || found.Entry.Previous != places[0].Leaf {
			t.Errorf("entry %+v, %v", found, err)
		}
		size, root, err := running.Tree(t.Context())
		if err != nil || size != 2 || root == "" {
			t.Errorf("%d entries with root %s, %v", size, root, err)
		}
		for name, ask := range map[string]func() error{
			"entry":       func() error { _, err := running.Entry(t.Context(), 1, 2); return err },
			"later tree":  func() error { _, err := running.Inclusion(t.Context(), 1, 0, 3); return err },
			"not in tree": func() error { _, err := running.Inclusion(t.Context(), 1, 1, 1); return err },
			"shrinking":   func() error { _, err := running.Consistency(t.Context(), 1, 2, 1); return err },
			"from zero":   func() error { _, err := running.Consistency(t.Context(), 1, 0, 1); return err },
			"growing":     func() error { _, err := running.Consistency(t.Context(), 1, 1, 3); return err },
		} {
			if err := ask(); !errors.Is(err, chain.ErrNotFound) {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
}

func TestReadersGoOnDuringAHalt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := newState(1)
		running, stop := start(t, over)
		defer stop()
		write(t, running, draft("1", "a"))
		over.set(func() { over.indexDown = true })
		time.Sleep(6 * time.Second)
		if reason := halted(t, running); reason != chain.Log {
			t.Errorf("reason %s", reason)
		}
		if _, err := running.Entry(t.Context(), 1, 0); err != nil {
			t.Error(err)
		}
		if _, err := running.Inclusion(t.Context(), 1, 0, 1); err != nil {
			t.Error(err)
		}
		if _, _, err := running.Search(t.Context(), 1, chain.Query{Limit: 1}); reasonOf(t, err) != chain.Log {
			t.Errorf("a search without the index: %v", err)
		}
	})
}

func TestASearchComesInPages(t *testing.T) {
	for name, test := range map[string]struct {
		text    string
		entries int
		limit   uint64
		pages   int
	}{
		"by number":  {"a", 7, 3, 3},
		"exact":      {"a", 6, 3, 2},
		"by size":    {strings.Repeat("a", 60_000), 300, 1000, 3},
		"nothing":    {"a", 0, 3, 1},
		"one at all": {"a", 1, 1000, 1},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				running, stop := start(t, newState(1))
				defer stop()
				for number := range test.entries {
					write(t, running, draft(fmt.Sprint(number), test.text))
				}
				query, pages, seen := chain.Query{Limit: test.limit}, 0, uint64(0)
				for more := true; more; pages++ {
					var found []chain.Placed
					var err error
					if found, more, err = running.Search(t.Context(), 1, query); err != nil {
						t.Fatal(err)
					}
					for _, each := range found {
						if each.Sequence != seen {
							t.Fatalf("entry %d instead of %d", each.Sequence, seen)
						}
						seen++
					}
					query.First = seen
				}
				if pages != test.pages || running.Head().Size != seen {
					t.Errorf("%d pages with %d entries", pages, seen)
				}
			})
		})
	}
}

// Whoever finds a contradiction, the chain takes nothing more until the same place is right again.
func TestWhatAReaderFindsHaltsTheChain(t *testing.T) {
	entryChanged := func(s *state) { s.changed[0] = true }
	for name, test := range map[string]struct {
		change func(*state)
		read   func(*testing.T, *chain.Chain) error
	}{
		"entry": {entryChanged, func(t *testing.T, c *chain.Chain) error {
			_, err := c.Entry(t.Context(), 1, 0)
			return err
		}},
		"root": {entryChanged, func(t *testing.T, c *chain.Chain) error {
			_, _, err := c.Tree(t.Context())
			return err
		}},
		"inclusion": {entryChanged, func(t *testing.T, c *chain.Chain) error {
			_, err := c.Inclusion(t.Context(), 1, 0, 1)
			return err
		}},
		"consistency": {entryChanged, func(t *testing.T, c *chain.Chain) error {
			_, err := c.Consistency(t.Context(), 1, 1, 2)
			return err
		}},
		"index": {func(s *state) { s.leaves[1] = entry.Empty }, func(t *testing.T, c *chain.Chain) error {
			_, _, err := c.Search(t.Context(), 1, chain.Query{Limit: 10})
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over := newState(1)
				running, stop := start(t, over)
				defer stop()
				write(t, running, draft("1", "a"), draft("2", "b"), draft("3", "c"))
				leaves := slices.Clone(over.leaves)
				over.set(func() { test.change(over) })
				if reason := reasonOf(t, test.read(t, running)); reason != chain.Consistency {
					t.Errorf("the reader got the reason %s", reason)
				}
				time.Sleep(time.Minute)
				if reason := halted(t, running); reason != chain.Consistency {
					t.Errorf("a writer got the reason %s", reason)
				}
				over.set(func() { over.leaves = leaves; clear(over.changed) })
				time.Sleep(2 * time.Second)
				if err := test.read(t, running); err != nil {
					t.Error(err)
				}
				write(t, running, draft("4", "d"))
			})
		})
	}
}

// A database that was replaced by an older state while the unit runs must not hide entries.
func TestAnIndexThatLostEntriesIsFilledAgain(t *testing.T) {
	for name, notice := range map[string]func(*testing.T, *chain.Chain) error{
		"by a reader": func(t *testing.T, c *chain.Chain) error {
			_, _, err := c.Search(t.Context(), 1, chain.Query{Limit: 10})
			return err
		},
		"by the writer": func(t *testing.T, c *chain.Chain) error {
			_, err := c.Write(t.Context(), drafts("new"))
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over := newState(1)
				running, stop := start(t, over)
				defer stop()
				write(t, running, drafts("1", "2", "3")...)
				over.set(func() { over.leaves = over.leaves[:1] })
				if reason := reasonOf(t, notice(t, running)); reason != chain.Log {
					t.Errorf("reason %s", reason)
				}
				time.Sleep(2 * time.Second)
				found, _, err := running.Search(t.Context(), 1, chain.Query{Limit: 10})
				if err != nil || len(found) != 3 {
					t.Errorf("%d entries, %v", len(found), err)
				}
				write(t, running, draft("4", "d"))
				if err := over.broken(); err != nil {
					t.Error(err)
				}
			})
		})
	}
}
