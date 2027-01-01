// Tests of the memory of proofs: how long it holds one, how many it holds, and what it says when it is full.

package callctx

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"testing"
	"time"
)

var noon = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

// A proof counts for 60 seconds, and its caller's clock may be ahead by 30. If the clock here is put back by 30
// seconds, it counts once more.
func TestAProofIsRememberedForAsLongAsItCanCount(t *testing.T) {
	for name, ahead := range map[string]time.Duration{"clocks agree": 0, "the caller's clock is ahead": skew} {
		var memory replays
		issued := noon.Add(ahead)
		if err := memory.add("proof", issued.Unix(), noon, 2); err != nil {
			t.Fatal(err)
		}
		end := issued.Add(proofMaxAge + skew)
		for _, now := range []time.Time{noon, issued.Add(proofMaxAge), end, end.Add(-skew)} {
			if err := memory.add("proof", issued.Unix(), now, 2); !errors.Is(err, ErrToken) {
				t.Errorf("%s: a repeated proof at %s gives %v", name, now, err)
			}
		}
		later := end.Add(time.Second)
		if err := memory.add("another", later.Unix(), later, 2); err != nil {
			t.Errorf("%s: another proof: %v", name, err)
		}
		if memory.count != 1 || len(memory.groups) != 1 {
			t.Errorf("%s: after its time %d proofs in %d groups are left", name, memory.count, len(memory.groups))
		}
	}
}

// The memory has to hold what K13 is built for, also when every caller's clock is ahead, and must not grow beyond.
func TestTheMemoryIsLargeEnoughForTheBusiestUnit(t *testing.T) {
	var memory replays
	before := heap()
	now, number := noon, 0
	for ; now.Before(noon.Add(200 * time.Second)); now = now.Add(time.Second) {
		for range callsPerSecond {
			number++
			if err := memory.add(strconv.Itoa(number), now.Add(skew).Unix(), now, maxProofs); err != nil {
				t.Fatalf("proof %d after %s: %v", number, now.Sub(noon), err)
			}
		}
	}
	if each := (heap() - before) / int64(memory.count); memory.count != maxProofs || each > 100 {
		t.Errorf("%d proofs take %d bytes each, expected %d with at most 100", memory.count, each, maxProofs)
	}
	last := now.Add(-time.Second)
	err := memory.add("one more", last.Unix(), last, maxProofs)
	if !errors.Is(err, ErrOverloaded) || errors.Is(err, ErrToken) {
		t.Errorf("a full memory gives %v, want ErrOverloaded alone", err)
	}
	if err := memory.add(strconv.Itoa(number), last.Add(skew).Unix(), last, maxProofs); !errors.Is(err, ErrToken) {
		t.Errorf("a repeated proof gives %v while the memory is full, want ErrToken", err)
	}
	if err := memory.add("one more", now.Unix(), now, maxProofs); err != nil {
		t.Errorf("a second later there is no place: %v", err)
	}
}

func TestAProofWithoutAPlaceIsNotAccepted(t *testing.T) {
	s := newSetup(t)
	s.verifier.Proofs.Limit = 1
	token := s.token(t, s.claimsNow(), tokenType, s.k02)
	first := s.request(t, token)
	if _, err := s.verifier.Verify(first); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		found, err := s.verifier.Verify(s.request(t, token))
		if found != nil || !errors.Is(err, ErrOverloaded) || errors.Is(err, ErrToken) {
			t.Errorf("a full memory gives %v, %v, want ErrOverloaded alone", found, err)
		}
	}
	if _, err := s.verifier.Verify(first); !errors.Is(err, ErrToken) || errors.Is(err, ErrOverloaded) {
		t.Errorf("a repeated proof gives %v, want ErrToken alone", err)
	}
	request := httptest.NewRequest(http.MethodPost, "https://k02.test/v1/token", nil)
	if err := Prove(t.Context(), request, s.caller); err != nil {
		t.Fatal(err)
	}
	if _, err := s.verifier.Proofs.Key(request, time.Now()); !errors.Is(err, ErrOverloaded) {
		t.Errorf("a request for a token gives %v, want ErrOverloaded", err)
	}
}

// heap returns how many bytes are in use.
func heap() int64 {
	runtime.GC()
	var found runtime.MemStats
	runtime.ReadMemStats(&found)
	return int64(found.HeapAlloc) //nolint:gosec // the bytes of a test
}
