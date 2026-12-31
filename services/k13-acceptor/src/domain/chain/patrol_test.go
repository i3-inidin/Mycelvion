// What is found in a log that nobody reads, and how a halt for it ends (K13 LLD 3.3).

package chain_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
)

// guard runs a chain with its patrol over a state until stop ends both.
func guard(t *testing.T, over *state) (running *chain.Chain, stop func()) {
	t.Helper()
	running, end := start(t, over)
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- running.Patrol(ctx) }()
	return running, func() {
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
		end()
	}
}

// many returns more entries than two sections have.
func many() []intake.Draft {
	keys := make([]string, 600)
	for number := range keys {
		keys[number] = fmt.Sprint(number)
	}
	return drafts(keys...)
}

func TestThePatrolFindsWhatNobodyReads(t *testing.T) {
	for name, change := range map[string]func(*state){
		"an entry":           func(s *state) { s.changed[300] = true },
		"a row of the index": func(s *state) { s.leaves[300] = entry.Empty },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over := newState(1)
				running, stop := guard(t, over)
				write(t, running, many()...)
				time.Sleep(90 * time.Minute)
				if err := running.Ready(); err != nil {
					t.Fatalf("nothing was changed: %v", err)
				}
				leaves := slices.Clone(over.leaves)
				over.set(func() { change(over) })
				time.Sleep(time.Hour)
				if reason := halted(t, running); reason != chain.Consistency {
					t.Errorf("reason %s", reason)
				}
				stop()
				running, stop = guard(t, over)
				if reason := halted(t, running); reason != chain.Consistency {
					t.Errorf("reason %s after a restart", reason)
				}
				over.set(func() { over.leaves = leaves; clear(over.changed) })
				time.Sleep(2 * time.Second)
				write(t, running, draft("new", "a"))
				stop()
				if over.suspect != nil {
					t.Errorf("%+v is still remembered", *over.suspect)
				}
			})
		})
	}
}

func TestThePatrolStaysWhereItCannotRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := newState(1)
		running, stop := guard(t, over)
		defer stop()
		write(t, running, many()...)
		over.set(func() { over.unreadable[300], over.changed[550] = true, true })
		time.Sleep(2 * time.Hour)
		if running.Fault() == nil {
			t.Error("nobody hears of entries that cannot be read")
		}
		write(t, running, draft("new", "a")) // it proves nothing, so entries are still taken
		over.set(func() { clear(over.unreadable) })
		time.Sleep(5 * time.Second)
		if reason := halted(t, running); reason != chain.Consistency {
			t.Errorf("reason %s for a change behind the place that could not be read", reason)
		}
		over.set(func() { clear(over.changed) })
		time.Sleep(5 * time.Second)
		if err := running.Fault(); err != nil {
			t.Error(err)
		}
	})
}

// Readers go on during a halt and find the same again and again. The chain has to forget that with the
// halt, or it would stop a second time although nothing is wrong any more.
func TestAHaltThatIsOverDoesNotComeBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := newState(1)
		running, stop := start(t, over)
		defer stop()
		write(t, running, draft("1", "a"), draft("2", "b"))
		over.set(func() { over.changed[0] = true })
		for range 10 {
			if _, err := running.Entry(t.Context(), 1, 0); reasonOf(t, err) != chain.Consistency {
				t.Error(err)
			}
			time.Sleep(100 * time.Millisecond)
		}
		over.set(func() { clear(over.changed) })
		time.Sleep(2 * time.Second)
		for range 50 {
			if err := running.Ready(); err != nil {
				t.Fatal(err)
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
}

// The log can fill the index again. So a wrong row is repaired by deleting it with all rows behind it.
func TestDeletedRowsComeBackFromTheLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := newState(1)
		running, stop := start(t, over)
		defer stop()
		write(t, running, drafts("1", "2", "3")...)
		over.set(func() { over.leaves[1] = entry.Empty })
		if _, _, err := running.Search(t.Context(), 1, chain.Query{Limit: 10}); reasonOf(t, err) != chain.Consistency {
			t.Error(err)
		}
		time.Sleep(time.Minute)
		if reason := halted(t, running); reason != chain.Consistency {
			t.Errorf("reason %s", reason)
		}
		over.set(func() { over.leaves = over.leaves[:1] })
		time.Sleep(2 * time.Second)
		write(t, running, draft("4", "d"))
		if err := over.broken(); err != nil {
			t.Error(err)
		}
	})
}
