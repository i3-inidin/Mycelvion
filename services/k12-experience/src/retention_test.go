// Tests of what K12 deletes because its time is over (K12 LLD 3.6).

package main

import (
	"strings"
	"testing"
	"time"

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

func TestTheEndOfRunRecordsIsProvenOnceAndRepeated(t *testing.T) {
	o := opens(t)
	o.give(t, anna)
	mend := o.breaks("record")
	o.passes(14, 0)
	o.unit.Log.Attribute(t, "end of retention not finished", "error")
	if proofs := o.Chain.Entries("l.deletion"); len(proofs) != 1 || o.count("record") != "1" {
		t.Errorf("after the failure %s records are there, and proven is %v", o.count("record"), proofs)
	}
	mend()
	o.wait("the run record stays", func() bool { return o.count("record") == "0" })
	if proofs := o.Chain.Entries("l.deletion"); len(proofs) != 1 {
		t.Errorf("proven: %v", proofs)
	}
}

// leaves lets a person leave now. K02 knows it and says so.
func (o *office) leaves(t *testing.T, person wire.Pseudonym) {
	t.Helper()
	o.directory.know(person, "deprovisioned", o.now())
	o.hears(t, person, o.now())
}

// hears brings K12 only the event that a person has left at a time.
func (o *office) hears(t *testing.T, person wire.Pseudonym, moment time.Time) {
	t.Helper()
	publishAt(t, o.identity, moment, "k02.person.deprovisioned", map[string]any{
		"person": person, "revoked_before": wire.At(moment),
	})
}

// changes lets a person be suspended, or active again. K02 knows it and says so.
func (o *office) changes(t *testing.T, person wire.Pseudonym, state string) {
	t.Helper()
	o.directory.know(person, state, time.Time{})
	publishAt(t, o.identity, o.now(), "k02.person.changed", map[string]any{"person": person, "state": state})
}

// noted waits until K12 has noted that so many people have left.
func (o *office) noted(people string) {
	o.t.Helper()
	o.wait("not "+people+" people are noted", func() bool { return o.count("personal.leaver") == people })
}

func TestAStoreEndsAfterItsPersonHasLeft(t *testing.T) {
	o, held := opens(t), privacytest.Somebody()
	for _, person := range []wire.Pseudonym{anna, ben, held} {
		o.give(t, person)
	}
	o.Hold(held)
	o.leaves(t, held)
	o.noted("1")
	o.passes(0, 2)
	o.changes(t, anna, "suspended")
	o.leaves(t, anna)
	o.leaves(t, ben)
	o.noted("3")
	o.changes(t, ben, "active")
	o.noted("2")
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

func TestAnOldEventAfterAReturnEndsNoStore(t *testing.T) {
	o := opens(t)
	o.give(t, anna)
	o.give(t, ben)
	left := o.now()
	o.leaves(t, anna)
	o.noted("1")
	o.passes(0, 1)
	o.changes(t, anna, "active")
	o.noted("0")
	// K12 hears the first event once more and cannot know better. K02 does.
	o.hears(t, anna, left)
	o.leaves(t, ben)
	o.noted("2")
	o.passes(0, 31)
	o.wait("the store of ben stays", func() bool { return o.count("personal.store") == "1" })
	o.noted("0")
	if got := o.texts(o.client("k01", anna)); !strings.Contains(got, words) {
		t.Errorf("who came back has %s", got)
	}
}

// K12 has heard of everybody that they left. What K02 says when their time is over is what counts.
func TestK02SaysWhoseStoreEnds(t *testing.T) {
	o := opens(t)
	stranger, vague, gone := privacytest.Somebody(), privacytest.Somebody(), privacytest.Somebody()
	first := o.now()
	o.directory.know(anna, "active", first)
	o.directory.know(ben, "deprovisioned", first.AddDate(0, 0, 30))
	o.directory.know(vague, "deprovisioned", time.Time{})
	o.directory.know(gone, "deprovisioned", first)
	for _, person := range []wire.Pseudonym{anna, ben, stranger, vague, gone} {
		o.give(t, person)
		o.hears(t, person, first)
	}
	o.noted("5")
	o.passes(0, 31)
	// Anna is there, Ben has left again only yesterday, and about two people K02 says nothing clear.
	o.wait("the store of who is gone stays", func() bool { return o.count("personal.store") == "4" })
	o.noted("3")
	o.wait("nobody hears that stores stay", func() bool { return o.noticed("retention") })
	o.wait("nobody hears of the stranger", func() bool { return o.noticed("unknown people") })
	if destroyed := o.Vault.Used("destroy k12.user"); destroyed != 1 || o.count("personal.store") != "4" {
		t.Errorf("%d rings are destroyed, and %s stores are left", destroyed, o.count("personal.store"))
	}
	for _, person := range []wire.Pseudonym{stranger, vague} {
		o.directory.know(person, "deprovisioned", first)
	}
	o.wait("two stores stay", func() bool { return o.count("personal.store") == "2" })
	o.wait("the notice stays", func() bool { return !o.noticed("retention") })
	o.passes(0, 31)
	o.wait("the store of ben stays", func() bool { return o.count("personal.store") == "1" })
	o.wait("the notice of strangers stays", func() bool { return !o.noticed("unknown people") })
	if got := o.texts(o.client("k01", anna)); !strings.Contains(got, words) {
		t.Errorf("who is there has %s", got)
	}
}

// After a restore K02 can know only of an earlier time at which Anna left. Then what K12 has heard counts.
func TestTheLaterOfTwoTimesCounts(t *testing.T) {
	o := opens(t)
	o.give(t, anna)
	o.give(t, ben)
	first := o.now()
	o.leaves(t, anna)
	o.leaves(t, ben)
	o.noted("2")
	o.passes(0, 20)
	o.hears(t, anna, o.now())
	o.wait("the later time is not noted", func() bool {
		return o.text("SELECT count(*)::text FROM personal.leaver WHERE since > $1", first) == "1"
	})
	// Anna comes before Ben in the same night, so their turn is over when the store of Ben is gone.
	o.passes(0, 11)
	o.wait("the store of ben stays", func() bool { return o.count("personal.store") == "1" })
	if o.text("SELECT person FROM personal.store") != string(anna) {
		t.Error("the store of anna ends too early")
	}
	o.passes(0, 20)
	o.wait("the store of anna stays", func() bool { return o.count("personal.store") == "0" })
}

// The clock of K02 is 40 days behind, so the event and the answer of K02 name the same wrong time. Ben is there.
func TestAStoreStaysForThirtyDaysAfterTheNews(t *testing.T) {
	o := opens(t)
	o.give(t, anna)
	o.give(t, ben)
	o.directory.know(ben, "active", time.Time{})
	left := o.now().AddDate(0, 0, -40)
	o.directory.know(anna, "deprovisioned", left)
	o.hears(t, anna, left)
	o.noted("1")
	before := o.directory.questions()
	o.passes(0, 29)
	// The comparison is the last thing in a night, and asks about both.
	o.wait("nobody is compared", func() bool { return o.directory.questions() >= before+2 })
	if o.count("personal.store") != "2" || o.Vault.Used("destroy k12.user") != 0 {
		t.Error("the store of anna ends too early")
	}
	o.passes(0, 2)
	o.wait("the store of anna stays", func() bool { return o.count("personal.store") == "1" })
	if stays := o.text("SELECT person FROM personal.store"); stays != string(ben) {
		t.Errorf("the store of %s is left", stays)
	}
}

func TestTheEndOfAStoreIsProvenOnceAndRepeated(t *testing.T) {
	o := opens(t)
	o.give(t, anna)
	o.leaves(t, anna)
	o.noted("1")
	mend := o.breaks("personal.store")
	o.passes(0, 31)
	o.unit.Log.Attribute(t, "end of retention not finished", "error")
	if proofs := o.Chain.Entries("l.deletion"); len(proofs) != 1 || o.count("personal.store") != "1" {
		t.Errorf("after the failure %s stores are there, and proven is %v", o.count("personal.store"), proofs)
	}
	mend()
	o.wait("the store stays", func() bool { return o.count("personal.store") == "0" })
	if proofs := o.Chain.Entries("l.deletion"); len(proofs) != 1 {
		t.Errorf("proven: %v", proofs)
	}
}

func TestNoStoreEndsWithoutAnAnswerOfK02(t *testing.T) {
	o := opens(t)
	o.give(t, anna)
	o.directory.fail("unavailable.provider")
	o.leaves(t, anna)
	o.noted("1")
	o.passes(0, 31)
	o.wait("nobody hears that the store stays", func() bool { return o.noticed("retention") })
	for _, reason := range []string{"halted.evidence", "unavailable.provider"} {
		o.directory.fail(reason)
		before := o.directory.questions()
		o.wait("K02 is not asked again", func() bool { return o.directory.questions() > before+1 })
	}
	if o.count("personal.store") != "1" || o.Vault.Used("destroy k12.user") != 0 ||
		len(o.Chain.Entries("l.deletion")) != 0 {
		t.Error("a store is gone, although nobody could say whether its person has left")
	}
	o.directory.fail("")
	o.wait("the store stays", func() bool { return o.count("personal.store") == "0" })
	o.wait("the notice stays", func() bool { return !o.noticed("retention") })
}
