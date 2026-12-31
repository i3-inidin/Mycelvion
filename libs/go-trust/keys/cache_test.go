// Tests of a key set when K18 drops every call, and when it has a newer key.

package keys_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
)

// errSilent is what is left of a call that got no answer in time.
var errSilent = errors.New("no answer")

// source is a K18 in simulated time.
type source struct {
	// set is what it publishes, takes how long an answer needs, failure what it is, and reads how often somebody
	// asked.
	set     jose.KeySet
	takes   time.Duration
	failure error
	reads   int
}

// read answers a call.
func (s *source) read(context.Context) (jose.KeySet, error) {
	s.reads++
	time.Sleep(s.takes)
	return s.set, s.failure
}

// An attempt without any answer takes longer than the pause after it. Whoever asks next does not wait for
// another one.
func TestThePauseBeginsWhenTheAttemptHasEnded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		silent := &source{takes: 5 * time.Second, failure: errSilent}
		cache, begun := keys.NewCache(silent.read), time.Now()
		for range 50 {
			if _, err := cache.KeySet(t.Context()); !errors.Is(err, errSilent) {
				t.Fatalf("the key set is there: %v", err)
			}
		}
		if waited := time.Since(begun); waited != silent.takes || silent.reads != 1 {
			t.Errorf("50 calls took %s and asked %d times", waited, silent.reads)
		}
		time.Sleep(2 * time.Second)
		if _, err := cache.KeySet(t.Context()); err == nil || silent.reads != 2 {
			t.Errorf("after the pause K18 was asked %d times, %v", silent.reads, err)
		}
	})
}

func TestAKeySetIsAsNewAsSomebodyNeedsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		vault := &source{}
		cache := keys.NewCache(vault.read)
		for _, step := range []struct {
			name    string
			after   time.Duration
			failure error
			// ago is how old the key set may be.
			ago   time.Duration
			reads int
			valid bool
		}{
			{"first use", 0, nil, 0, 1, true},
			{"new enough", time.Second, nil, time.Second, 1, true},
			{"too old", time.Second, nil, 0, 2, true},
			{"not reachable", time.Second, errSilent, 0, 3, false},
			{"asked again too early", time.Second, nil, 0, 3, false},
			{"new enough while K18 is silent", 0, nil, 10 * time.Second, 3, true},
			{"reachable again", time.Second, nil, 0, 4, true},
			{"too old for anybody", 6 * time.Minute, errSilent, time.Hour, 5, false},
		} {
			time.Sleep(step.after)
			vault.failure = step.failure
			_, err := cache.KeySetSince(t.Context(), time.Now().Add(-step.ago))
			if vault.reads != step.reads || (err == nil) != step.valid {
				t.Errorf("%s: %d reads, %v", step.name, vault.reads, err)
			}
		}
	})
}
