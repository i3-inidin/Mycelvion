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
