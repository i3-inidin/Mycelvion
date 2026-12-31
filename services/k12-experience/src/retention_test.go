// Tests of what K12 deletes because its time is over (K12 LLD 3.6).

package main

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// robot is a service account.
const robot wire.Pseudonym = "sa-01h2xcejqtf2nbrexx3vqjhp61"

// count returns how many rows a table has.
func (s *stage) count(table string) string {
	s.t.Helper()
	return s.text("SELECT count(*)::text FROM " + table)
}

// passes lets days go by.
func (s *stage) passes(months, days int) { s.set(s.now().AddDate(0, months, days)) }

func TestRunRecordsEndAfterThirteenMonths(t *testing.T) {
	o, held := opens(t), privacytest.Somebody()
	o.give(t, anna)
	o.give(t, held)
	if _, _, code := o.records(o.client("k05", robot, helper), "job", answered()); code != "" {
		t.Fatal(code)
	}
	o.Hold(held)
	o.passes(0, 5)
	o.give(t, anna)
	o.passes(13, -2)
	o.wait("old run records stay", func() bool { return o.count("record") == "2" })
	wanted := o.runs[held][0] + " " + o.runs[anna][1]
	if left := o.text("SELECT string_agg(run::text, ' ' ORDER BY recorded) FROM record"); left != wanted {
		t.Errorf("the runs %s are left instead of %s", left, wanted)
	}
	if o.Asked(anna) != 1 || o.Asked(robot) != 0 {
		t.Errorf("asked %d times for the person and %d times for the account", o.Asked(anna), o.Asked(robot))
	}
	proofs := o.Chain.Entries("l.deletion")
	if len(proofs) != 2 || string(proofs[0].Fields) != `{"cause":"retention","records":1}` {
		t.Errorf("proven: %v", proofs)
	}
	// Without its records, nothing is left of the year.
	o.Release(t, held)
	o.passes(0, 3)
	o.wait("something of the year stays", func() bool {
		return o.count("record")+o.count("feedback")+o.count("holder")+o.count("hash_key") == "0000"
	})
}

func TestNothingEndsWithoutAnAnswerOfK17(t *testing.T) {
	o := opens(t)
	o.give(t, anna)
	o.Fail(true)
	o.passes(14, 0)
	o.wait("nobody hears that everything stays", func() bool { return o.noticed("retention") })
	if o.count("record") != "1" {
		t.Error("a run record is gone, although nobody could say whether it has to stay")
	}
	o.Fail(false)
	o.wait("the run record stays", func() bool { return o.count("record") == "0" })
	o.wait("the notice stays", func() bool { return !o.noticed("retention") })
}

// leaves lets K02 say that a person has left.
func (o *office) leaves(t *testing.T, person wire.Pseudonym) {
	t.Helper()
	publish(t, o.identity, "k02.person.deprovisioned", map[string]any{
		"person": person, "revoked_before": wire.Now(),
	})
}

// changes lets K02 say that a person is suspended, or active again.
func (o *office) changes(t *testing.T, person wire.Pseudonym, state string) {
	t.Helper()
	publish(t, o.identity, "k02.person.changed", map[string]any{"person": person, "state": state})
}

func TestAStoreEndsAfterItsPersonHasLeft(t *testing.T) {
	o, held := opens(t), privacytest.Somebody()
	for _, person := range []wire.Pseudonym{anna, ben, held} {
		o.give(t, person)
	}
	o.Hold(held)
	o.leaves(t, held)
	o.wait("nobody has left", func() bool { return o.count("personal.leaver") == "1" })
	o.passes(0, 2)
	o.leaves(t, anna)
	o.leaves(t, ben)
	o.changes(t, anna, "suspended")
	o.wait("two people have not left", func() bool { return o.count("personal.leaver") == "3" })
	o.changes(t, ben, "active")
	o.wait("ben is not back", func() bool { return o.count("personal.leaver") == "2" })
	process := o.text("SELECT process::text FROM personal.leaver WHERE person = $1", string(anna))

	o.passes(0, 29)
	o.wait("the first one is forgotten", func() bool { return o.Asked(held) > 0 })
	if o.count("personal.store") != "3" {
		t.Error("a store is gone too early, or in spite of a legal hold")
	}
	o.passes(0, 2)
	o.wait("the store stays", func() bool { return o.count("personal.store") == "2" })
	if destroyed := o.Vault.Used("destroy k12.user"); strings.Contains(o.everything(), string(anna)) || destroyed != 1 {
		t.Errorf("the person is still there, or %d rings are destroyed", destroyed)
	}
	proof := `{"cause":"left","personal_store":true,"request":"` + process + `"}`
	if fields := o.fields("l.deletion"); fields != proof {
		t.Errorf("proven: %s", fields)
	}
	if got := o.texts(o.client("k01", ben)); !strings.Contains(got, words) {
		t.Errorf("who came back has %s", got)
	}
	o.Release(t, held)
	o.passes(0, 1)
	o.wait("the store stays after the hold", func() bool { return o.count("personal.store") == "1" })
}
