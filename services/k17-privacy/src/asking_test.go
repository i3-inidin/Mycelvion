// Tests of what K17 does with data requests over time, with a holder that really acts (K17 LLD 3.3).

package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const day = 24 * time.Hour

// holder starts a K16 that has records of people and does what K17 asks.
func (s *stage) holder() *privacytest.Simulation {
	s.t.Helper()
	made := &privacytest.Simulation{}
	settings := storetest.Settings(s.t, s.Installation)
	maps.Copy(settings, s.carrier.Settings())
	settings["K17_ADDRESS"] = s.unit.Address()
	s.Start(made.Component(), settings).Address()
	return made
}

// reaches waits until a holder has a state in a request.
func (s *stage) reaches(person wire.Pseudonym, id wire.ID, component, state string) {
	s.t.Helper()
	s.wait(fmt.Sprintf("%s is %s", component, state), func() bool {
		return s.sees(person, id).part(component) == state
	})
}

// What a legal hold keeps stays, everything else is erased in time. After the release K17 asks the holder
// again, and nobody has to think of it.
func TestAnErasureGoesOnAfterALegalHold(t *testing.T) {
	s := start(t)
	k16 := s.holder()
	k16.Give(t, mia)
	hold := s.propose(mia)
	s.decided(lars, hold.ID, "confirm", "active")
	made := s.opens(mia, "erasure")
	s.done(made.ID, 1, "done", "k02")
	s.pass(time.Hour)
	s.reaches(mia, made.ID, "k16", "refused_legal_hold")
	s.done(made.ID, 1, "done", allBut("k02", "k16")...)
	if found := s.sees(mia, made.ID); found.State != "kept_by_legal_hold" || !k16.Has(t, mia) {
		t.Errorf("under the hold: %+v", found)
	}
	s.decided(lena, hold.ID, "propose_release", "release_proposed")
	s.pass(2 * time.Hour)
	if found := s.sees(mia, made.ID); found.State != "kept_by_legal_hold" {
		t.Errorf("with half a release: %+v", found)
	}
	s.decided(lars, hold.ID, "confirm_release", "released")
	s.reaches(mia, made.ID, "k16", "done")
	if found := s.sees(mia, made.ID); found.State != "closing" || k16.Has(t, mia) {
		t.Errorf("after the release: %+v", found)
	}
	s.expect(made.asked(1, "k02"), made.asked(1, others...), made.asked(2, "k16"), hold.reviewed("released"))
	proofs := s.proofs()
	if !slices.Equal(proofs[len(proofs)-2:], []string{"resumed", "confirmed k16 done"}) {
		t.Errorf("evidence %q", proofs)
	}
	s.silent()
}

// If K02 erases the person only after a hold, the others are asked a second time. A confirmation from
// before does not count.
func TestTheErasureInK02CountsForAll(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "erasure")
	s.done(made.ID, 1, "refused_legal_hold", "k02")
	s.expect(made.asked(1, "k02"), made.asked(1, others...))
	s.done(made.ID, 1, "done", others...)
	s.pass(time.Hour)
	s.reaches(mia, made.ID, "k02", "waiting")
	s.done(made.ID, 2, "done", "k02")
	if found := s.sees(mia, made.ID); found.State != "waiting_for_holders" || found.part("k09") != "waiting" {
		t.Errorf("after the erasure in K02: %+v", found)
	}
	s.pass(time.Hour)
	s.expect(made.asked(1, "k02"), made.asked(1, others...), made.asked(2, "k02"), made.asked(2, others...))
	late := map[string]any{"result": "nothing_held", "round": 1}
	if code := s.confirms("k09", made.ID, late); code != "conflict.confirmed" {
		t.Errorf("another result from before: %q", code)
	}
	s.done(made.ID, 1, "done", "k09")
	if found := s.sees(mia, made.ID); found.part("k09") != "waiting" {
		t.Errorf("K09 has only repeated what it said before: %+v", found)
	}
	s.done(made.ID, 2, "done", others...)
	if found := s.sees(mia, made.ID); found.State != "closing" {
		t.Errorf("in the end: %+v", found)
	}
}

// A holder that does not answer is asked again before the transport forgets the event. After 14 days K17
// tells people, once, and the health report names the holder until it has confirmed.
func TestAHolderThatDoesNotAnswer(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "access")
	everybody := append([]string{"k01", "k02"}, others[1:]...)
	s.expect(made.asked(1, everybody...))
	s.done(made.ID, 1, "nothing_held", slices.DeleteFunc(slices.Clone(everybody), func(each string) bool {
		return each == "k09"
	})...)
	again := made.asked(1, "k09")
	s.pass(6 * day)
	s.expect(made.asked(1, everybody...), again)
	s.pass(6 * day)
	s.expect(made.asked(1, everybody...), again, again)
	s.notice("requests of people", false)
	s.pass(2 * day)
	s.expect(made.asked(1, everybody...), again, again,
		fmt.Sprintf(`k17.request.delayed {"due":%q,"kind":"access","missing":["k09"],"request":%q}`, made.Due, made.ID))
	s.notice("requests of people: delayed: 1, waiting for k09", true)
	s.Collector.Await(t, "k17", "mycelvion.k17.data-requests.delayed", "mycelvion.k17.data-requests.remaining")
	if found := s.sees(mia, made.ID); !found.Delayed || found.State != "waiting_for_holders" {
		t.Errorf("after 14 days: %+v", found)
	}
	s.done(made.ID, 1, "nothing_held", "k09")
	s.notice("requests of people", false)
	if found := s.proofs(); found[len(found)-2] != "delayed k09" {
		t.Errorf("evidence %q", found)
	}
}

// What a holder confirms has to fit the request, and it is final.
func TestWhatAHolderCanConfirm(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "access")
	object := wire.NewID()
	export := map[string]any{"result": "done", "export_ref": "/v1/data-requests/" + string(made.ID) + "/usage"}
	open := map[string]any{"result": "partial", "objects": []wire.ID{object}, "note": "documents of others"}
	for _, each := range []struct {
		component string
		said      map[string]any
		code      string
	}{
		{"k16", map[string]any{"result": "done"}, "invalid.request"},
		{"k16", map[string]any{"result": "refused_legal_hold"}, "invalid.request"},
		{"k13", export, "invalid.request"},
		{"k16", export, ""},
		{"k16", export, ""},
		{"k16", open, "conflict.confirmed"},
		{"k09", open, ""},
	} {
		if code := s.confirms(each.component, made.ID, each.said); code != each.code {
			t.Errorf("%s says %v: %q instead of %q", each.component, each.said, code, each.code)
		}
	}
	if code := s.confirms("k16", wire.NewID(), export); code != "invalid.not_found" {
		t.Errorf("a request that is not there: %q", code)
	}
	input := client.Input{Path: map[string]string{"request": string(made.ID)}, Body: open}
	if code := s.send(s.Client("k12", s.provider(), nil), "audit", "confirm", input, nil); code != "forbidden.denied" {
		t.Errorf("a confirmation with the purpose of people: %q", code)
	}
	if found := s.proofs(); len(found) != 3 {
		t.Errorf("evidence %q", found)
	}
	for person, objects := range map[wire.Pseudonym]int{mia: 0, dora: 1} {
		for _, each := range s.sees(person, made.ID).Holders {
			if each.Component == "k09" && (each.ObjectsOpen != 1 || len(each.Objects) != objects) {
				t.Errorf("%s sees %+v", person, each)
			}
			if each.Component == "k16" && !each.Export {
				t.Errorf("%s does not see that there is data: %+v", person, each)
			}
		}
	}
}

// Without its proof nothing is opened, and what is due waits until K13 answers again.
func TestRequestsWaitForTheEvidenceChain(t *testing.T) {
	s := start(t)
	s.Chain.Fail("halted.provider")
	body := map[string]any{"kind": "erasure", "note": words}
	if code := s.call(mia, "openRequest", sends(nil, body), nil); code != "halted.evidence" {
		t.Errorf("without K13: %q", code)
	}
	if found := s.count("SELECT count(*) FROM data_request"); found != 0 {
		t.Errorf("%d requests without a proof", found)
	}
	s.Chain.Fail("")
	made := s.opens(mia, "erasure")
	s.done(made.ID, 1, "refused_legal_hold", "k02")
	s.Chain.Fail("halted.provider")
	s.pass(time.Hour)
	s.notice("requests of people: they wait", true)
	s.Chain.Fail("")
	s.reaches(mia, made.ID, "k02", "waiting")
	s.notice("requests of people", false)
	readable := s.count("SELECT count(*) FROM data_request AS each WHERE each::text LIKE '%Sample%'")
	if readable != 0 {
		t.Error("the database gives away what Mia has said")
	}
	for _, line := range s.unit.Log.Messages() {
		if strings.Contains(line, "Sample") {
			t.Errorf("the log says %s", line)
		}
	}
}
