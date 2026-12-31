// What was confirmed stays, whatever fails (K13 LLD 9, properties).

package chain_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
)

// Whatever fails and whenever: what was confirmed is in the log at its place, a key has one entry, and every entry
// names the one before it. A failure is never taken for a loss, although a new epoch is permitted.
func TestConfirmedEntriesSurviveEveryFailure(t *testing.T) {
	for seed := range uint64(40) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over := newState(seed)
				over.chance, over.may = 0.15, permission(2)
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
				if over.next != nil {
					t.Error("a new epoch has begun, although no entry was lost")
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
