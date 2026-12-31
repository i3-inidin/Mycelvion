// Tests of what the controller decides about requests (K17 LLD 3.3).

package main

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// verdict is a decision about a request with a new key.
func verdict(id wire.ID, body map[string]any) client.Input {
	body["justification"] = grounds
	return sends(map[string]string{"request": string(id)}, body)
}

// leftOpen returns an erasure of Mia in which K09 has left two objects of others to the controller. The real K09
// lists none so far, because it cannot look for a person in objects of others (K09 LLD 3.7).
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

// settled returns the entries about settlements, with the place of each in the evidence chain.
func (s *stage) settled() (places []wire.EvidenceRef, counts []int, hashes []wire.Hash) {
	s.t.Helper()
	leaves := s.Chain.Leaves()
	for place, entry := range s.Chain.Entries("") {
		var fields struct {
			Change string    `json:"change"`
			Count  int       `json:"objects_count"`
			Hash   wire.Hash `json:"objects_hash"`
		}
		if entry.Type != "k17.request" {
			continue
		}
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			s.t.Fatal(err)
		}
		if fields.Change == "settled" {
			places = append(places, wire.EvidenceRef{Sequence: uint64(place), Hash: leaves[place]})
			counts, hashes = append(counts, fields.Count), append(hashes, fields.Hash)
		}
	}
	return places, counts, hashes
}

// Without a proof of the decision nothing is erased (I-03). If the erasure fails, the entry about the decision has
// no effect; the same decision then gets another one, which K09 names.
func TestADecisionIsProvenBeforeAnythingIsErased(t *testing.T) {
	s := start(t)
	made, first, second := s.leftOpen()
	erase := []wire.ID{second, first}
	settle := verdict(made.ID, map[string]any{"decision": "settle", "holder": "k09", "erase": erase})
	s.Chain.Fail("halted.provider")
	if code := s.call(dora, "decideRequest", settle, nil); code != "halted.evidence" {
		t.Errorf("without K13: %q", code)
	}
	s.Chain.Fail("")
	if places, _, _ := s.settled(); len(places) != 0 || len(s.knowledge.orders()) != 0 {
		t.Errorf("without a proof there are the entries %v and the orders %v", places, s.knowledge.orders())
	}
	s.knowledge.spoil("halted.halt_state")
	if code := s.call(dora, "decideRequest", settle, nil); code != "halted.provider" {
		t.Errorf("K09 erases nothing: %q", code)
	}
	if found := s.sees(mia, made.ID); found.State != "waiting_for_decision" || len(found.Decisions) != 0 {
		t.Errorf("decided without an erasure: %+v", found)
	}
	s.knowledge.spoil("")
	if code := s.call(dora, "decideRequest", settle, nil); code != "" {
		t.Errorf("when K09 is back: %q", code)
	}
	slices.Sort(erase)
	list := wire.SHA256([]byte(fmt.Sprintf(`["%s","%s"]`, erase[0], erase[1])))
	places, counts, hashes := s.settled()
	if !slices.Equal(counts, []int{2, 2}) || !slices.Equal(hashes, []wire.Hash{list, list}) {
		t.Fatalf("proven are %v objects with the hashes %v", counts, hashes)
	}
	if named := s.knowledge.named(); !slices.Equal(named, places[1:]) {
		t.Errorf("the order names %v instead of %v", named, places[1:])
	}
}

// Somebody else's data can be under a legal hold. K17 then refuses the decision and names the object, not the
// person, and only a hold on data of K09 counts.
func TestALegalHoldKeepsAnObjectOfSomebodyElse(t *testing.T) {
	s := start(t)
	made, first, second := s.leftOpen()
	s.knowledge.belongs(first, mats)
	s.knowledge.belongs(second, dora)
	s.decided(lars, s.propose(dora).ID, "confirm", "active")
	body := proposal(mats)
	body["holders"] = []string{"k09"}
	var proposed hold
	if code := s.call(lena, "proposeLegalHold", sends(nil, body), &proposed); code != "" {
		t.Fatalf("propose: %q", code)
	}
	s.decided(lars, proposed.ID, "confirm", "active")
	settling := func(objects ...wire.ID) client.Input {
		return verdict(made.ID, map[string]any{"decision": "settle", "holder": "k09", "erase": objects})
	}
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall("audit"))
	defer cancel()
	_, err := s.person(dora).Call(ctx, "decideRequest", settling(first, second), nil)
	refused, _ := client.Received(err)
	if refused == nil || refused.Code != "k17.conflict.legal_hold" {
		t.Fatalf("the decision about an object under a hold: %v", err)
	}
	said := refused.Detail
	if !strings.Contains(said, string(first)) || strings.Contains(said, string(second)) ||
		strings.Contains(said, string(mats)) {
		t.Errorf("the refusal says %q", said)
	}
	if places, _, _ := s.settled(); len(places) != 0 || len(s.knowledge.orders()) != 0 {
		t.Errorf("there are the entries %v and the orders %v", places, s.knowledge.orders())
	}
	if code := s.call(dora, "decideRequest", settling(second), nil); code != "" {
		t.Errorf("without that object: %q", code)
	}
	s.silent()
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
