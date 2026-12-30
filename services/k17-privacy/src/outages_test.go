// Tests of what happens when something does not answer, and of what the database gives away.

package main

import (
	"fmt"
	"testing"
)

// Nothing is held or released without its proof, and nobody is told that a person is free to be erased
// because something does not answer.
func TestNothingChangesInAnOutage(t *testing.T) {
	s := start(t)
	s.Vault.Fail("halted.provider")
	if code := s.call(lena, "proposeLegalHold", sends(nil, proposal(mia)), nil); code != "halted.keys" {
		t.Errorf("without K18: %q", code)
	}
	s.Vault.Fail("")
	made := s.propose(mia)
	for name, each := range map[string]struct {
		fail func(reason string)
		code string
	}{
		"K02": {s.directory.fail, "halted.provider"},
		"K03": {s.Rules.Fail, "halted.provider"},
		"K13": {s.Chain.Fail, "halted.evidence"},
	} {
		each.fail("halted.provider")
		code := s.call(lena, "proposeLegalHold", sends(nil, proposal(mia)), nil)
		each.fail("")
		if code != each.code {
			t.Errorf("without %s: %q instead of %q", name, code, each.code)
		}
	}
	s.Chain.Fail("halted.provider")
	if code := s.decides(lars, made.ID, "confirm", nil); code != "halted.evidence" {
		t.Errorf("a confirmation without its proof: %q", code)
	}
	s.Chain.Fail("")
	if found := s.count("SELECT count(*) FROM legal_hold WHERE state = 'proposed'"); found != 1 {
		t.Errorf("%d proposals", found)
	}
	s.decided(lars, made.ID, "confirm", "active")
	if found := s.changes(); len(found) != 2 {
		t.Errorf("evidence %q", found)
	}
}

func TestTheDatabaseSaysNothingAboutTheCase(t *testing.T) {
	s := start(t)
	made := s.propose(mia)
	s.decided(lars, made.ID, "confirm", "active")
	for _, table := range []string{"legal_hold", "legal_hold_step", "once"} {
		if s.count(fmt.Sprintf("SELECT count(*) FROM %s", table)) == 0 {
			t.Errorf("%s is empty", table)
		}
		found := s.count(fmt.Sprintf("SELECT count(*) FROM %s AS each WHERE each::text LIKE '%%Smith%%'", table))
		if found != 0 {
			t.Errorf("%d rows of %s can be read", found, table)
		}
	}
}
