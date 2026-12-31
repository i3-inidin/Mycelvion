// Tests of how long K17 keeps what it has about people (K17 LLD 2).

package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// refuses lets somebody open a request that Dora refuses, so that it is over.
func (s *stage) refuses(person wire.Pseudonym, kind string) wire.ID {
	s.t.Helper()
	made := s.opens(person, kind)
	reject := verdict(made.ID, map[string]any{"decision": "reject"})
	if code := s.call(dora, "decideRequest", reject, nil); code != "" {
		s.t.Fatalf("Dora refuses the request: %q", code)
	}
	return made.ID
}

// Three years after their end requests and holds go, with everything about them. What is about somebody whom a
// hold in force names stays until the hold is released.
func TestWhatIsOverGoesInTheEnd(t *testing.T) {
	s := start(t)
	first := s.refuses(mia, "access")
	s.decided(lars, s.propose(mia).ID, "reject", "rejected")
	s.refuses(mats, "access")
	s.decided(lars, s.propose(mats).ID, "reject", "rejected")
	kept := s.propose(mats)
	s.decided(lars, kept.ID, "confirm", "active")
	open := s.opens(lena, "objection")
	s.pass(2 * day)
	second := s.refuses(mia, "objection")
	s.pass(1095 * day)
	s.wait("the end of the first request", func() bool {
		return s.call(mia, "getRequest", at(first), nil) == "invalid.not_found"
	})
	if s.sees(mia, second).State != "rejected" || s.sees(lena, open.ID).State == "rejected" {
		t.Error("the later request is not what it was")
	}
	for statement, expected := range map[string]int{
		"SELECT count(*) FROM data_request":                     3,
		"SELECT count(DISTINCT request) FROM data_request_part": 3,
		"SELECT count(*) FROM data_request_decision":            2,
		"SELECT count(*) FROM legal_hold":                       2,
		"SELECT count(DISTINCT hold) FROM legal_hold_step":      2,
		"SELECT count(*) FROM legal_hold_person":                2,
	} {
		if found := s.count(statement); found != expected {
			t.Errorf("%s: %d instead of %d", statement, found, expected)
		}
	}
	s.decided(lars, kept.ID, "propose_release", "release_proposed")
	s.decided(lena, kept.ID, "confirm_release", "released")
	s.wait("the end of what the hold has kept", func() bool {
		return s.count("SELECT count(*) FROM data_request") == 2 && s.count("SELECT count(*) FROM legal_hold") == 1
	})
	s.silent()
}
