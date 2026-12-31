// Tests of what the controller decides about requests (K17 LLD 3.3).

package main

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// verdict is a decision about a request with a new key.
func verdict(id wire.ID, body map[string]any) client.Input {
	body["justification"] = grounds
	return sends(map[string]string{"request": string(id)}, body)
}

// leftOpen returns an erasure of Mia in which K09 has left two objects of others to the controller.
func (s *stage) leftOpen() (made dataRequest, first, second wire.ID) {
	s.t.Helper()
	made, first, second = s.opens(mia, "erasure"), wire.NewID(), wire.NewID()
	s.done(made.ID, 1, "nothing_held", "k02")
	s.pass(time.Hour)
	s.expect(made.asked(1, "k02"), made.asked(1, others...))
	s.done(made.ID, 1, "done", slices.DeleteFunc(slices.Clone(others), func(each string) bool {
		return each == "k09"
	})...)
	said := map[string]any{"result": "partial", "round": 1, "objects": []wire.ID{first, second}}
	if code := s.confirms("k09", made.ID, said); code != "" {
		s.t.Fatalf("K09 leaves objects open: %q", code)
	}
	if found := s.sees(mia, made.ID); found.State != "waiting_for_decision" {
		s.t.Fatalf("with open objects: %+v", found)
	}
	return made, first, second
}

// What a holder leaves open is for the data protection officer of the area. Without K09 nothing is
// decided, and the same decision works later.
func TestWhoSettlesWhatIsLeftOpen(t *testing.T) {
	s := start(t)
	made, first, _ := s.leftOpen()
	settle := verdict(made.ID, map[string]any{"decision": "settle", "holder": "k09", "erase": []wire.ID{first}})
	s.knowledge.fail("halted.halt_state")
	for person, wanted := range map[wire.Pseudonym]string{
		mia: "forbidden.denied", olga: "invalid.not_found", dora: "halted.provider",
	} {
		if code := s.call(person, "decideRequest", settle, nil); code != wanted {
			t.Errorf("%s decides: %q instead of %q", person, code, wanted)
		}
	}
	if found := s.sees(mia, made.ID); found.State != "waiting_for_decision" || len(found.Decisions) != 0 {
		t.Errorf("decided without K09: %+v", found)
	}
	s.knowledge.fail("")
	if code := s.call(dora, "decideRequest", settle, nil); code != "" {
		t.Errorf("when K09 is back: %q", code)
	}
}

// The objects that the controller chooses are erased in their name, once, and all others stay.
func TestTheControllerSettlesWhatIsLeftOpen(t *testing.T) {
	s := start(t)
	made, first, _ := s.leftOpen()
	settle := verdict(made.ID, map[string]any{"decision": "settle", "holder": "k09", "erase": []wire.ID{first}})
	for range 2 {
		var found dataRequest
		code := s.call(dora, "decideRequest", settle, &found)
		if code != "" || found.State != "closing" || found.part("k09") != "settled" {
			t.Errorf("Dora settles it: %q, %+v", code, found)
		}
	}
	if found := s.knowledge.orders(); !slices.Equal(found, []string{fmt.Sprintf("%s %s %s", dora, made.ID, first)}) {
		t.Errorf("erased: %q", found)
	}
	decided := s.sees(mia, made.ID).Decisions
	if len(decided) != 1 || decided[0].Decision != "settle" || decided[0].Justification != grounds {
		t.Errorf("Mia reads %+v", decided)
	}
	if found := s.proofs(); found[len(found)-1] != "settled k09" {
		t.Errorf("evidence %q", found)
	}
	if s.count("SELECT count(*) FROM data_request_decision AS each WHERE each::text LIKE '%Smith%'") != 0 {
		t.Error("the database gives away the justification")
	}
	s.silent()
}

// A refused request is over: the holders drop it, the note goes, and the person can open a new one.
func TestTheControllerRefusesARequest(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "objection")
	reject := verdict(made.ID, map[string]any{"decision": "reject"})
	if code := s.call(dora, "decideRequest", reject, nil); code != "" {
		t.Fatalf("Dora refuses it: %q", code)
	}
	s.expect(made.asked(1, append([]string{"k01", "k02"}, others[1:]...)...),
		fmt.Sprintf(`k17.request.rejected {"kind":"objection","request":%q,"subject":%q}`, made.ID, mia))
	found := s.sees(mia, made.ID)
	if found.State != "rejected" || found.Note != "" || len(found.Decisions) != 1 {
		t.Errorf("after the refusal: %+v", found)
	}
	if s.count("SELECT count(*) FROM data_request WHERE note IS NOT NULL") != 0 {
		t.Error("the note is still there")
	}
	late := map[string]any{"result": "nothing_held", "round": 1}
	if code := s.confirms("k12", made.ID, late); code != "conflict.confirmed" {
		t.Errorf("a confirmation after the end: %q", code)
	}
	again := verdict(made.ID, map[string]any{"decision": "reject"})
	if code := s.call(dora, "decideRequest", again, nil); code != "conflict.state" {
		t.Errorf("a second refusal: %q", code)
	}
	if s.opens(mia, "objection").ID == made.ID {
		t.Error("there is no new request")
	}
	if proofs := s.proofs(); !slices.Equal(proofs, []string{"opened", "rejected", "opened"}) {
		t.Errorf("evidence %q", proofs)
	}
}
