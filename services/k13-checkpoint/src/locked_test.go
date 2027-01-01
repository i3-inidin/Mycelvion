package main

import (
	"slices"
	"strings"
	"testing"
)

// change is the entry of the unit about a new key.
const change = "k13-checkpoint system.checkpoint_key"

// replace locks the key for checkpoints, as K18 does after a halt, and gives the next one. So many entries are new
// afterwards that the next checkpoint does not wait.
func (s *stage) replace() (size uint64) {
	s.t.Helper()
	const many = 10_000
	s.kernel.Vault.Lock("k13.checkpoint", "forbidden.state")
	s.kernel.Vault.Renew("k13.checkpoint")
	s.k13.grow(many)
	return 3 + many
}

func TestAfterAHaltOfTheKeyTheNextOneGoesOn(t *testing.T) {
	unit := prepare(t)
	unit.run()
	first := unit.waitFor(3)
	size := unit.replace()
	second := unit.waitFor(size) // the signatures are checked with the new keys alone
	proof, err := unit.k13.between(1, 3, size)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Contains(first, proof); err != nil {
		t.Error(err)
	}
	unit.becomes("ready", size)
	until(t, change, func() string {
		unit.k13.mu.Lock()
		defer unit.k13.mu.Unlock()
		return strings.Join(slices.DeleteFunc(slices.Clone(unit.k13.written), func(entry string) bool {
			return entry != change
		}), ", ")
	})
}

func TestWithoutARecordInK18TheUnitHalts(t *testing.T) {
	unit := prepare(t)
	unit.run()
	unit.waitFor(3)
	unit.kernel.Vault.ForgetSignatures()
	unit.replace()
	unit.becomes("halted", 3)
	notices := strings.Join(unit.Report().Notices, "\n")
	if !strings.Contains(notices, "k13.checkpoint/classical@1") {
		t.Errorf("the key has no name in %q", notices)
	}
}
