// Tests of what people open again after the database of K17 came back from a backup, when K02 has erased the person
// already (K17 LLD 3.6).

package main

import (
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// onBehalf is a request that a data protection officer opens for somebody else.
func onBehalf(person wire.Pseudonym, kind string) client.Input {
	return sends(nil, map[string]any{"kind": kind, "subject": person})
}

// K02 has erased somebody, and K17 has lost the request before it had asked the others. The data protection officer of
// the area opens it again, and the others erase as well. Nothing else can be opened for somebody who is erased.
func TestAnErasureThatK17HasLostIsOpenedAgain(t *testing.T) {
	s := start(t)
	putBack := s.backup()
	s.later(time.Hour)
	lost := s.opens(mia, "erasure")
	s.expect(lost.asked(1, "k02"))
	s.done(lost.ID, 1, "done", "k02")
	s.directory.know(mia, "erased")
	s.directory.know(mats, "erased")
	if code := s.call(dora, "openRequest", onBehalf(mia, "erasure"), nil); code != "invalid.person" {
		t.Errorf("for somebody who is erased while nothing is lacking: %q", code)
	}
	s.Chain.Fail("halted.provider")
	putBack()
	for name, person := range map[string]wire.Pseudonym{"erased": mia, "unknown": stranger, "there": lena} {
		if code := s.call(dora, "openRequest", onBehalf(person, "erasure"), nil); code != "halted.comparison" {
			t.Errorf("before the comparison for somebody who is %s: %q", name, code)
		}
		if code := s.call(lena, "proposeLegalHold", sends(nil, proposal(person)), nil); code != "halted.comparison" {
			t.Errorf("a hold before the comparison on somebody who is %s: %q", name, code)
		}
	}
	s.Chain.Fail("")
	s.notice(comparisons+lacks+": erasures: 1", true)
	for name, each := range map[string]struct {
		officer wire.Pseudonym
		input   client.Input
	}{
		"a typing error":             {dora, onBehalf(stranger, "erasure")},
		"another kind":               {dora, onBehalf(mia, "access")},
		"an area that lacks nothing": {olga, onBehalf(mia, "erasure")},
	} {
		if code := s.call(each.officer, "openRequest", each.input, nil); code != "invalid.person" {
			t.Errorf("%s: %q", name, code)
		}
	}
	var made, repeated dataRequest
	input := onBehalf(mia, "erasure")
	for _, answer := range []*dataRequest{&made, &repeated} {
		if code := s.call(dora, "openRequest", input, answer); code != "" {
			t.Fatalf("Dora opens it again: %q", code)
		}
	}
	if made.ID == lost.ID || repeated.ID != made.ID {
		t.Errorf("the requests %s, %s and %s", lost.ID, made.ID, repeated.ID)
	}
	s.wait("K17 asks K02", func() bool { return s.round(made.ID, "k02") == 1 })
	s.done(made.ID, 1, "nothing_held", "k02")
	s.later(time.Hour)
	s.wait("K17 asks the others", func() bool { return s.round(made.ID, "k12") == 1 })
	s.silent()
}

// K02 has erased somebody, and a legal hold keeps what other holders have. K17 has lost the hold, and two people set it
// again, also after the administrator has said that the losses are dealt with.
func TestALostLegalHoldOnSomebodyWhoIsErasedIsSetAgain(t *testing.T) {
	s := start(t)
	putBack := s.backup()
	s.later(time.Hour)
	s.decided(lars, s.propose(mats).ID, "confirm", "active")
	s.directory.know(mats, "erased")
	hold := sends(nil, proposal(mats))
	if code := s.call(lena, "proposeLegalHold", hold, nil); code != "invalid.person" {
		t.Errorf("while nothing is lacking: %q", code)
	}
	putBack()
	s.notice(comparisons+lacks+": legal holds: 1", true)
	if code := s.call(dora, "openRequest", onBehalf(mats, "erasure"), nil); code != "invalid.person" {
		t.Errorf("a lost hold lets somebody open an erasure: %q", code)
	}
	if code := s.call(lena, "proposeLegalHold", sends(nil, proposal(mats, stranger)), nil); code != "invalid.person" {
		t.Errorf("together with somebody whom nobody knows: %q", code)
	}
	s.handled()
	s.decided(lars, s.propose(mats).ID, "confirm", "active")
	if found := s.kept("k16", mats); found == "" {
		t.Error("the hold keeps nothing")
	}
	s.silent()
}

// The controller has refused an erasure before K02 had erased anything, and the person has asked again later. K17 has
// lost only the second request. The refused one does not keep anybody from opening it again.
func TestALostErasureIsOpenedAgainAfterAnEarlierRefusal(t *testing.T) {
	s := start(t)
	s.refuses(mia, "erasure")
	putBack := s.backup()
	s.later(time.Hour)
	s.done(s.opens(mia, "erasure").ID, 1, "done", "k02")
	s.directory.know(mia, "erased")
	putBack()
	s.notice(comparisons+lacks+": erasures: 1", true)
	if code := s.call(dora, "openRequest", onBehalf(mia, "erasure"), nil); code != "" {
		t.Errorf("Dora opens it again: %q", code)
	}
	s.silent()
}

// The controller has refused an erasure after K02 had erased. What the others have stays, also when the backup does not
// have what K02 had confirmed, and although K17 lacks the erasure of somebody else.
func TestARefusedErasureIsNotOpenedAgain(t *testing.T) {
	s := start(t)
	before := s.opens(mia, "erasure").ID
	after := s.opens(lena, "erasure").ID
	reject := func(id wire.ID) {
		s.done(id, 1, "done", "k02")
		if code := s.call(dora, "decideRequest", verdict(id, map[string]any{"decision": "reject"}), nil); code != "" {
			t.Fatalf("Dora refuses it: %q", code)
		}
	}
	reject(before)
	putBack := s.backup()
	s.later(time.Hour)
	reject(after)
	s.done(s.opens(mats, "erasure").ID, 1, "done", "k02")
	for _, person := range []wire.Pseudonym{mia, lena, mats} {
		s.directory.know(person, "erased")
	}
	putBack()
	s.notice(comparisons+lacks+": erasures: 1", true)
	for person, wanted := range map[wire.Pseudonym]string{mia: "invalid.person", lena: "invalid.person", mats: ""} {
		if code := s.call(dora, "openRequest", onBehalf(person, "erasure"), nil); code != wanted {
			t.Errorf("for %s: %q", person, code)
		}
	}
	s.silent()
}

// K17 has lost an erasure together with its refusal. Nothing is left to do for it, so nobody counts it, and the log
// says once which one it is, and not whose.
func TestTheLogHasARefusedErasureThatIsLost(t *testing.T) {
	const message = "the evidence chain has a refused erasure that the database lacks"
	s := start(t)
	putBack := s.backup()
	s.later(time.Hour)
	refused := s.refuses(mia, "erasure")
	s.refuses(mats, "access")
	putBack()
	id, area := s.unit.Log.Attribute(t, message, "id"), s.unit.Log.Attribute(t, message, "area")
	if id != string(refused) || area != "default" {
		t.Errorf("the log names %q in the area %q", id, area)
	}
	s.later(time.Minute)
	if found := strings.Count(strings.Join(s.unit.Log.Messages(), "\n"), message); found != 1 {
		t.Errorf("the log has it %d times", found)
	}
	s.notice(comparisons, false)
	s.silent()
}
