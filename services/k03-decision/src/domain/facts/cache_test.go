// Tests of the facts cache in simulated time.

package facts

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	anna wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	bob  wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
)

// identity is a stand-in for K02 that takes a second to answer.
type identity struct {
	mu    sync.Mutex
	state map[wire.Pseudonym]string
	fail  error
	asked map[wire.Pseudonym]int
}

func newIdentity() *identity {
	return &identity{state: map[wire.Pseudonym]string{anna: "active"}, asked: map[wire.Pseudonym]int{}}
}

// load is a Source.
func (i *identity) load(ctx context.Context, id wire.Pseudonym) (*Principal, error) {
	i.mu.Lock()
	i.asked[id]++
	state, known, fail := i.state[id], i.state[id] != "", i.fail
	i.mu.Unlock()
	select {
	case <-time.After(time.Second):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if fail != nil || !known {
		return nil, fail
	}
	return &Principal{ID: id, State: state}, nil
}

// state asks the cache about anna and returns the state, or empty when K02 does not know them.
func state(t *testing.T, cache *Cache) string {
	t.Helper()
	answer, err := cache.About(t.Context(), anna)
	if err != nil {
		t.Fatal(err)
	}
	if found := answer.Principals[anna]; found != nil {
		return found.State
	}
	return ""
}

func TestFactsAreUsedForTenSecondsFromTheQuestion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := newIdentity()
		cache := NewCache(k02.load)
		started := time.Now()
		if found := state(t, cache); found != "active" {
			t.Fatalf("state %q", found)
		}
		k02.state[anna] = "suspended"
		time.Sleep(8 * time.Second)
		answer, err := cache.About(t.Context(), anna)
		if err != nil || answer.Principals[anna].State != "active" || !answer.Asked.Equal(started) {
			t.Errorf("after nine seconds: %+v, %v", answer, err)
		}
		if age := cache.Age(); age != 9*time.Second {
			t.Errorf("age %s", age)
		}
		// K02 took a second to answer, and that second counts.
		time.Sleep(time.Second)
		if found := state(t, cache); found != "suspended" {
			t.Errorf("after ten seconds the state is still %q", found)
		}
		if k02.asked[anna] != 2 {
			t.Errorf("K02 was asked %d times", k02.asked[anna])
		}
	})
}

func TestSameQuestionIsAskedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := newIdentity()
		cache := NewCache(k02.load)
		impatient, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		gaveUp := make(chan error, 1)
		go func() {
			_, err := cache.About(impatient, anna)
			gaveUp <- err
		}()
		synctest.Wait()
		if found := state(t, cache); found != "active" {
			t.Errorf("state %q", found)
		}
		if err := <-gaveUp; !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("the first caller got %v", err)
		}
		if k02.asked[anna] != 1 {
			t.Errorf("K02 was asked %d times", k02.asked[anna])
		}
	})
}

func TestForgottenFactsAreAskedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := newIdentity()
		cache := NewCache(k02.load)
		early := make(chan error, 1)
		go func() {
			_, err := cache.About(t.Context(), anna)
			early <- err
		}()
		synctest.Wait()
		// The event comes while K02 is still answering with the old state.
		k02.state[anna] = "suspended"
		cache.Forget(anna)
		if found := state(t, cache); found != "suspended" {
			t.Errorf("the state after the event is %q", found)
		}
		if err := <-early; err != nil {
			t.Error(err)
		}
		k02.state[anna] = "erased"
		if found := state(t, cache); found != "suspended" {
			t.Errorf("the late answer replaced the newer one: %q", found)
		}
		cache.ForgetAll()
		if found := state(t, cache); found != "erased" {
			t.Errorf("the state is still %q", found)
		}
	})
}

func TestFailureIsForAllAndNotKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := newIdentity()
		k02.fail = errors.New("not reachable")
		cache := NewCache(k02.load)
		if _, err := cache.About(t.Context(), anna, bob); !errors.Is(err, k02.fail) {
			t.Errorf("error %v", err)
		}
		// The first failure ends the question about both. The other one may still be under way, and
		// whoever asks the same meanwhile shares its end.
		synctest.Wait()
		k02.fail = nil
		answer, err := cache.About(t.Context(), anna, bob)
		if err != nil {
			t.Fatal(err)
		}
		if _, known := answer.Principals[bob]; known || answer.Principals[anna] == nil {
			t.Errorf("answer %+v", answer.Principals)
		}
		// That K02 does not know somebody is a fact too.
		if _, err := cache.About(t.Context(), bob); err != nil || k02.asked[bob] != 2 {
			t.Errorf("%v; K02 was asked %d times", err, k02.asked[bob])
		}
	})
}

func TestOldFactsLeaveTheMemory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := NewCache(newIdentity().load)
		state(t, cache)
		time.Sleep(MaxAge)
		if _, err := cache.About(t.Context(), bob); err != nil {
			t.Fatal(err)
		}
		entries := cache.memory.entries
		if _, kept := entries[anna]; kept || len(entries) != 1 {
			t.Errorf("%d entries", len(entries))
		}
		for index := range maxEntries {
			entries[wire.Pseudonym(rune(index))] = &entry[*Principal]{asked: time.Now()}
		}
		state(t, cache)
		if len(entries) >= maxEntries {
			t.Errorf("%d entries", len(entries))
		}
	})
}
