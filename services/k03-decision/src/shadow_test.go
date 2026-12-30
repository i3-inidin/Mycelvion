// Tests of a policy set in shadow mode in the running unit.

package main

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// shadowReport is what the tests look at in a report.
type shadowReport struct {
	Version  int                `json:"version"`
	Since    string             `json:"since"`
	Compared int                `json:"compared"`
	Skipped  *int               `json:"skipped"`
	Allowed  []shadowDifference `json:"newly_allowed"`
	Denied   []shadowDifference `json:"newly_denied"`
}

// shadowDifference is one of its lines.
type shadowDifference struct {
	Action string `json:"action"`
	Rule   string `json:"rule"`
	Count  int    `json:"count"`
}

// report lets Anna read the report about the set sales.
func (s *stage) report() (shadowReport, problem.Problem) {
	s.t.Helper()
	var found shadowReport
	refused := s.manage(anna, "shadowReport", client.Input{Path: map[string]string{"set": "sales"}}, &found)
	return found, refused
}

// counts asks what the version in shadow mode would answer until its report has numbers.
func (s *stage) counts() shadowReport {
	s.t.Helper()
	// The instance looks for versions every five seconds and writes its numbers down as often.
	for end := time.Now().Add(2 * patience); ; time.Sleep(200 * time.Millisecond) {
		if s.reads() {
			s.t.Fatal("a version in shadow mode changes an answer")
		}
		found, refused := s.report()
		if found.Compared > 0 {
			return found
		}
		if refused.Code != "" || !time.Now().Before(end) {
			s.t.Fatalf("report %+v, %s", found, refused.Code)
		}
	}
}

func TestAShadowOnlyReports(t *testing.T) {
	stage := salespeople(t, trusttest.New(t), nil)
	stage.approve(proposal())
	if _, refused := stage.report(); refused.Code != "k03.invalid.not_found" {
		t.Errorf("a report without shadow mode: %q", refused.Code)
	}
	if observed, refused := stage.activate(1, "shadow"); observed.State != "shadow" {
		t.Fatalf("version 1 is %q, %s", observed.State, refused.Code)
	}
	stage.proves(2, bob, "shadow")
	found := stage.counts()
	if found.Version != 1 || found.Since == "" || found.Skipped == nil {
		t.Errorf("report %+v", found)
	}
	if len(found.Denied) != 0 || len(found.Allowed) != 1 || found.Allowed[0].Rule != "sales.read" {
		t.Errorf("the version allows %+v and denies %+v", found.Allowed, found.Denied)
	}
	if _, refused := stage.activate(1, "active"); refused.Code != "" {
		t.Errorf("version 1 does not come into force: %q", refused.Code)
	}
	// The instance finds the change with its next look at the store, a moment after the answer.
	for end := time.Now().Add(patience); !stage.reads(); time.Sleep(50 * time.Millisecond) {
		if !time.Now().Before(end) {
			t.Fatal("the instance still decides by the old rules")
		}
	}
	if after, refused := stage.report(); after.Version != 1 || after.Compared < found.Compared {
		t.Errorf("the report has gone: %+v, %s", after, refused.Code)
	}
}
