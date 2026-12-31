// The whole unit after a restore that has lost entries.

package main

import (
	"encoding/json/v2"
	"net/http"
	"slices"
	"testing"
)

// shown reads a checkpoint and checks its signatures. Its size is zero if there is none.
func (s *stage) shown(which string) (found signed) {
	s.t.Helper()
	status, text := s.read(which)
	if err := json.Unmarshal(text, &found); err != nil {
		s.t.Fatalf("%s: status %d, %s", which, status, text)
	}
	if status == http.StatusOK {
		s.open(found)
	}
	return found
}

func TestANewEpochIsSignedWithWhatIsLeftOfTheOldOne(t *testing.T) {
	const many = 10_000 // so many new entries do not wait
	unit := prepare(t)
	unit.asks(t)
	unit.run()
	first := unit.waitFor(3)
	until(t, "127.0.0.1", func() string { return unit.latest().Provider })
	unit.k13.grow(many)
	lost := unit.waitFor(3 + many)
	unit.end()

	unit.k13.restore(t, 10, map[string]any{
		"lost_to": 2 + many, "last_witnessed_checkpoint": 3, "last_witnessed_root": first.Root,
	})
	unit.run()
	unit.waitFor(1)
	unit.becomes("ready", 1)
	until(t, "127.0.0.1", func() string { return unit.latest().Provider })

	left := unit.shown("latest?epoch=1&within=10")
	proof, err := unit.k13.between(1, 3, 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := unit.open(left).Contains(first, proof); err != nil || left.Token != nil || left.Witnessed != 0 {
		t.Errorf("what is left of the epoch before: %+v, %v", left, err)
	}
	for which, size := range map[string]uint64{
		"latest?epoch=1": 3 + many, "latest?epoch=1&stamped=true": 3, "10?epoch=1": 10, "latest?within=3": 1, "10": 0,
	} {
		if found := unit.shown(which); found.Size != size {
			t.Errorf("%s: %+v", which, found)
		}
	}
	if found := unit.shown("latest?epoch=1"); found.Root != lost.Root {
		t.Errorf("the checkpoint over lost entries: %+v", found)
	}
	until(t, "k13-checkpoint k13.timestamp, k13-checkpoint k13.timestamp", func() string {
		unit.k13.mu.Lock()
		defer unit.k13.mu.Unlock()
		return joined(unit.k13.written)
	})
}

func TestAnEpochThatHidesALossHaltsTheUnit(t *testing.T) {
	unit := prepare(t)
	unit.k13.grow(9)
	unit.run()
	unit.waitFor(12)
	unit.k13.restore(t, 10, map[string]any{"lost_to": 10})
	unit.becomes("halted", 12)
	if found := unit.shown("latest?within=10"); found.Size != 0 {
		t.Errorf("signed: %+v", found)
	}
}

// joined returns texts in one line, in the order of the alphabet.
func joined(texts []string) string {
	line := ""
	for index, text := range slices.Sorted(slices.Values(texts)) {
		if index > 0 {
			line += ", "
		}
		line += text
	}
	return line
}
