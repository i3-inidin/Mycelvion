// Tests of the question of components whether something may run (K04 LLD 3.1), and of admissions whose
// last day is over.

package main

import (
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// parts are some of a question.
type parts = map[string]string

// check asks about the model large-3 in the area works, as a component on its own account; changes
// overwrite parts of the question.
func (s *stage) check(caller string, changes parts) registry.Check {
	s.t.Helper()
	question := url.Values{"kind": {"model"}, "subject": {"large-3"}, "area": {"works"}}
	for name, value := range changes {
		question.Set(name, value)
	}
	var found registry.Check
	s.must(request{component: caller, operation: "checkAdmission", query: question}, &found)
	return found
}

// sql changes the database behind the back of the unit, for what takes days otherwise.
func (s *stage) sql(statements ...string) {
	s.t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		s.t.Fatal(err)
	}
	direct, err := storetest.OpenWith(s.t, s.Installation, s.given, steps)
	if err != nil {
		s.t.Fatal(err)
	}
	err = direct.Write(s.t.Context(), func(tx pgx.Tx) error {
		for _, statement := range statements {
			if _, err := tx.Exec(s.t.Context(), statement); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

func TestComponentsLearnWhatIsAdmitted(t *testing.T) {
	stage := start(t, nil)
	expect := func(when string, changes parts, state registry.AdmissionState, number string) registry.Check {
		t.Helper()
		found, version := stage.check("k03", changes), ""
		if found.Number != nil {
			version = found.Number.String()
		}
		if found.State != state || found.Admitted != (state == registry.Admitted) || version != number ||
			(found.Origin == registry.Human) != (number != "") || (found.Limits != nil) != found.Admitted ||
			found.MaxAge != 60 {
			t.Errorf("%s: %+v", when, found)
		}
		return found
	}
	expect("before anybody has registered it", nil, registry.None, "")
	large := stage.modelWith(nil, "1.0.0", "1.1.0")
	expect("before anybody has asked for it", nil, registry.None, "")
	var first registry.Admission
	stage.must(asking(deputy, large, "1.0.0", members{
		"limits": members{"data_classes": []string{"public"}},
	}), &first)
	expect("before anybody has decided", nil, registry.Proposed, "1.0.0")
	stage.must(deciding(reviewer, first.ID, nil), nil)
	found := expect("admitted", nil, registry.Admitted, "1.0.0")
	if found.Entry != large.ID || found.Admission != first.ID || found.Hash != first.Hash ||
		found.Risk != registry.Limited || !slices.Equal(found.Limits.DataClasses, []string{"public"}) {
		t.Errorf("answer %+v about %+v", found, first)
	}
	expect("in another area", parts{"area": "trade"}, registry.None, "")
	expect("as something else", parts{"kind": "tool"}, registry.None, "")
	expect("by its number", parts{"version": "1.0.0"}, registry.Admitted, "1.0.0")
	expect("another version", parts{"version": "1.1.0"}, registry.None, "")
	second := stage.admitted(large, "1.1.0")
	expect("the version before", parts{"version": "1.0.0"}, registry.Superseded, "1.0.0")
	expect("the version after", nil, registry.Admitted, "1.1.0")
	stage.must(changing(owner, second.ID, registry.Suspended, nil), nil)
	expect("suspended", nil, registry.Suspended, "1.1.0")
	stage.must(changing(owner, second.ID, registry.Revoked, nil), nil)
	expect("revoked", nil, registry.Revoked, "1.1.0")
}

func TestAModelOfTheInstallationCanAlsoBeOneOfTheArea(t *testing.T) {
	stage := start(t, nil)
	common := stage.admitted(stage.modelWith(members{"area": "installation"}, "1.0.0"), "1.0.0")
	if found := stage.check("k10", nil); found.Admission != common.ID || !found.Admitted {
		t.Errorf("only the common one: %+v", found)
	}
	own := stage.admitted(stage.modelWith(nil, "1.0.0"), "1.0.0")
	if found := stage.check("k10", nil); found.Admission != own.ID || !found.Admitted {
		t.Errorf("both: %+v", found)
	}
	stage.must(changing(owner, common.ID, registry.Suspended, nil), nil)
	if found := stage.check("k10", nil); found.Admission != common.ID || found.Admitted {
		t.Errorf("the common one is suspended: %+v", found)
	}
}

// K04 LLD 7: K03 has to know within ten seconds that something may not run any more. Every instance of
// the registry says so at once, and the event for the caches of the others leaves right away.
func TestTheOthersLearnInTimeThatAnAdmissionHasEnded(t *testing.T) {
	stage, listener := startWithEvents(t)
	second := stage.another()
	made := stage.admitted(stage.modelWith(nil, "1.0.0"), "1.0.0")
	if found := second.check("k03", nil); !found.Admitted {
		t.Errorf("the other instance does not know the admission: %+v", found)
	}
	stage.wait("the events before", func() bool { return len(listener.data(t, "k04.admission.changed")) == 2 })
	stage.must(changing(owner, made.ID, registry.Revoked, nil), nil)
	ended := time.Now()
	if one, other := stage.check("k03", nil), second.check("k03", nil); one.State != registry.Revoked ||
		other.State != registry.Revoked {
		t.Errorf("after the end: %+v and %+v", one, other)
	}
	stage.wait("the event", func() bool { return len(listener.data(t, "k04.admission.changed")) == 3 })
	if late := time.Since(ended); late > 10*time.Second {
		t.Errorf("the event came after %s", late)
	}
	told := listener.data(t, "k04.admission.changed")[2]
	if told["state"] != "revoked" || told["subject"] != "large-3" {
		t.Errorf("event %v", told)
	}
}

// Two instances end the same admissions, and each one ends once.
func TestAnAdmissionEndsWithItsLastDay(t *testing.T) {
	stage, listener := startWithEvents(t)
	stage.another()
	large := stage.modelWith(nil, "1.0.0", "1.1.0")
	inForce := stage.admitted(large, "1.0.0")
	var proposed registry.Admission
	stage.must(asking(deputy, large, "1.1.0", nil), &proposed)

	stage.Chain.Fail("halted.provider")
	stage.sql("UPDATE admission SET valid_until = current_date - 1")
	if found := stage.check("k03", nil); found.State != registry.Expired || found.Admission != inForce.ID {
		t.Errorf("without a proof: %+v", found)
	}
	stage.wait("the notice that they wait", func() bool {
		return slices.ContainsFunc(stage.unit.Report().Notices, isAboutTheEnd)
	})
	if found := stage.admission(inForce.ID); found.State != registry.Admitted {
		t.Errorf("written down as %s without a proof", found.State)
	}

	stage.Chain.Fail("")
	stage.wait("the end", func() bool {
		return stage.admission(inForce.ID).State == registry.Expired &&
			stage.admission(proposed.ID).State == registry.Expired
	})
	stage.wait("no notice", func() bool {
		return !slices.ContainsFunc(stage.unit.Report().Notices, isAboutTheEnd)
	})
	ends := 0
	for _, proof := range stage.Chain.Entries("k04.admission") {
		if proofValue(t, proof, "change") == "expired" {
			ends++
			if proof.Principal != "" || proof.Purpose != "system.admissions" {
				t.Errorf("proof %+v", proof)
			}
		}
	}
	if ends != 2 {
		t.Errorf("%d proofs of two ends", ends)
	}
	stage.wait("their events", func() bool {
		told := listener.data(t, "k04.admission.changed")
		return len(told) == 5 && told[3]["state"] == "expired" && told[4]["state"] == "expired"
	})
}

// isAboutTheEnd says whether a notice is about admissions whose time is over.
func isAboutTheEnd(notice string) bool {
	return strings.HasPrefix(notice, "admissions whose time is over: ")
}
