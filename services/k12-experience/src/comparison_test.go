// Tests of the search for people of whose leaving K12 has not heard (K12 LLD 3.6).

package main

import (
	"testing"
	"time"
)

// K02 knows for two months that Anna has left, but the event is lost. Ben is there.
func TestWhoHasLeftIsFoundWithoutAnEvent(t *testing.T) {
	o := opens(t)
	o.directory.know(anna, "active", time.Time{})
	o.directory.know(ben, "active", time.Time{})
	o.give(t, anna)
	o.give(t, ben)
	first := o.now()
	o.directory.know(anna, "deprovisioned", first.AddDate(0, -2, 0))
	o.passes(0, 8)
	o.noted("1")
	if noted := o.text("SELECT person FROM personal.leaver"); noted != string(anna) {
		t.Errorf("%s is noted", noted)
	}
	// The 30 days begin when K12 learns of it. The comparison is the last thing in a night.
	since, err := time.Parse(time.RFC3339, o.text(
		`SELECT to_char(since AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"') FROM personal.leaver`))
	if err != nil || since.Before(first.Truncate(time.Second)) {
		t.Fatalf("noted since %s, %v", since, err)
	}
	before := o.directory.questions()
	o.set(since.AddDate(0, 0, 29))
	o.wait("nobody is compared", func() bool { return o.directory.questions() >= before+2 })
	if stores := o.count("personal.store"); stores != "2" || o.count("personal.leaver") != "1" {
		t.Errorf("%s stores are left before the time is over", stores)
	}
	o.passes(0, 2)
	o.wait("the store of anna stays", func() bool { return o.count("personal.store") == "1" })
	if left := o.text("SELECT person FROM personal.store"); left != string(ben) {
		t.Errorf("the store of %s is left", left)
	}
}

// Nothing is destroyed because K02 does not know somebody, and everything else goes on.
func TestSomebodyWhomK02DoesNotKnowIsReported(t *testing.T) {
	o := opens(t)
	o.give(t, anna)
	o.passes(0, 8)
	o.wait("nobody hears of the stranger", func() bool { return o.noticed("unknown people") })
	o.wait("the night is not finished", func() bool { return !o.noticed("retention") })
	o.passes(0, 60)
	o.wait("the later night is not finished", func() bool { return !o.noticed("retention") })
	if o.count("personal.store") != "1" || o.count("personal.leaver") != "0" {
		t.Error("the store is gone, or its person is noted as gone")
	}
	o.directory.know(anna, "active", time.Time{})
	o.passes(0, 1)
	o.wait("the notice stays", func() bool { return !o.noticed("unknown people") })
}

// Anna is not known, and the answer about Ben is not clear. So the night is tried again and again, but nobody
// asks about everybody each time.
func TestANightThatIsTriedAgainComparesOnce(t *testing.T) {
	o := opens(t)
	o.give(t, anna)
	o.give(t, ben)
	o.directory.know(ben, "deprovisioned", time.Time{})
	o.hears(t, ben, o.now())
	o.noted("1")
	o.passes(0, 31)
	o.wait("the night is not tried again", func() bool { return o.Asked(ben) >= 3 })
	tried, asked := o.Asked(ben), o.directory.questions()
	o.wait("the night is given up", func() bool { return o.Asked(ben) >= tried+5 })
	more := o.directory.questions() - asked
	if tries := o.Asked(ben) - tried; more > tries+1 {
		t.Errorf("K02 is asked %d times in %d attempts", more, tries)
	}
}

// K02 forgets Anna between two weekly comparisons. K12 meets that when the store should end.
func TestAStrangerBetweenTwoComparisonsIsReportedAtOnce(t *testing.T) {
	o := opens(t)
	o.give(t, anna)
	o.leaves(t, anna)
	o.noted("1")
	before := o.directory.questions()
	o.passes(0, 29)
	o.wait("nobody is compared", func() bool { return o.directory.questions() > before })
	o.directory.forget(anna)
	o.passes(0, 2)
	o.wait("nobody hears of the stranger", func() bool { return o.noticed("unknown people") })
	if o.count("personal.store") != "1" {
		t.Error("the store of a stranger is gone")
	}
}

// The clock of K02 was years ahead when Anna and Ben left. For Anna K02 has the right time again, for Ben not.
func TestANoteFromTheFutureHidesNobody(t *testing.T) {
	o := opens(t)
	o.give(t, anna)
	o.give(t, ben)
	left, ahead := o.now(), o.now().AddDate(10, 0, 0)
	o.hears(t, anna, ahead)
	o.hears(t, ben, ahead)
	o.noted("2")
	o.directory.know(anna, "deprovisioned", left)
	o.directory.know(ben, "deprovisioned", ahead)
	o.passes(0, 8)
	o.wait("the note of anna waits for years", func() bool {
		return o.text("SELECT coalesce(string_agg(person, ' '), '') FROM personal.leaver WHERE since <= $1", o.now()) ==
			string(anna)
	})
	o.wait("nobody hears of ben", func() bool { return o.noticed("unknown people") })
	o.passes(0, 31)
	o.wait("the store of anna stays", func() bool { return o.count("personal.store") == "1" })
	if stays := o.text("SELECT person FROM personal.store"); stays != string(ben) {
		t.Errorf("the store of %s is left", stays)
	}
	o.directory.know(ben, "deprovisioned", left)
	o.passes(0, 1)
	o.wait("the notice stays", func() bool { return !o.noticed("unknown people") })
	o.passes(0, 31)
	o.wait("the store of ben stays", func() bool { return o.count("personal.store") == "0" })
}
