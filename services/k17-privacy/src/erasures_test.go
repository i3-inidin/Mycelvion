// Tests of what K17 tells a holder whose database came back from a backup (K17 LLD 3.6).

package main

import (
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// confirmedBy returns the requests of the erasures that a holder has confirmed since a time.
func (s *stage) confirmedBy(component string, since time.Time) (found []wire.ID) {
	s.t.Helper()
	var page struct {
		Erasures []struct {
			Request wire.ID        `json:"request"`
			Subject wire.Pseudonym `json:"subject"`
			Round   int            `json:"round"`
		} `json:"erasures"`
	}
	if code := s.ask(component, "listErasures", sinceThen(since), &page); code != "" {
		s.t.Fatalf("%s asks for its erasures: %q", component, code)
	}
	for _, each := range page.Erasures {
		if each.Subject != mia && each.Subject != mats || each.Round != 1 {
			s.t.Errorf("K17 names %+v", each)
		}
		found = append(found, each.Request)
	}
	return found
}

// sinceThen is the question for everything since a time.
func sinceThen(at time.Time) client.Input {
	return client.Input{Query: url.Values{"since": {wire.At(at).String()}}}
}

// A holder learns of the erasures that it has confirmed itself, and of no others.
func TestAHolderLearnsWhatItHasErased(t *testing.T) {
	s := start(t)
	begin := s.now()
	first := s.opens(mia, "erasure")
	s.done(first.ID, 1, "done", "k02")
	s.pass(time.Hour)
	s.expect(first.asked(1, "k02"), first.asked(1, others...))
	s.done(first.ID, 1, "done", "k12", "k21")
	s.done(first.ID, 1, "refused_legal_hold", "k16")
	access := s.opens(mats, "access")
	s.done(access.ID, 1, "nothing_held", "k12")
	second := s.opens(mats, "erasure")
	s.done(second.ID, 1, "nothing_held", "k02")
	for _, each := range []struct {
		component string
		since     time.Time
		wanted    []wire.ID
	}{
		{"k02", begin, []wire.ID{first.ID, second.ID}},
		{"k02", begin.Add(time.Minute), []wire.ID{second.ID}},
		{"k12", begin, []wire.ID{first.ID}},
		{"k16", begin, nil},
		{"k09", begin, nil},
	} {
		if found := s.confirmedBy(each.component, each.since); !slices.Equal(found, each.wanted) {
			t.Errorf("%s learns of %q instead of %q", each.component, found, each.wanted)
		}
	}
	code := s.send(s.Client("k12", s.provider(), nil), "audit", "listErasures", sinceThen(begin), nil)
	if code != "forbidden.denied" {
		t.Errorf("a holder asks for another purpose: %q", code)
	}
	s.silent()
}

// What the controller has refused is not named any more, also to a holder that had erased already: the person goes
// on. What K17 waits for in a new round still is, because the holder had erased it before.
func TestWhatAHolderHasToEraseAgain(t *testing.T) {
	s := start(t)
	begin := s.now()
	refused := s.opens(mia, "erasure")
	s.done(refused.ID, 1, "done", "k02")
	if found := s.confirmedBy("k02", begin); !slices.Equal(found, []wire.ID{refused.ID}) {
		t.Errorf("before the refusal K02 learns of %q", found)
	}
	reject := verdict(refused.ID, map[string]any{"decision": "reject"})
	if code := s.call(dora, "decideRequest", reject, nil); code != "" {
		t.Fatalf("Dora refuses it: %q", code)
	}
	if found := s.confirmedBy("k02", begin); len(found) != 0 {
		t.Errorf("after the refusal K02 learns of %q", found)
	}
	waits := s.opens(mats, "erasure")
	s.done(waits.ID, 1, "refused_legal_hold", "k02")
	s.wait("K12 is asked", func() bool { return s.round(waits.ID, "k12") == 1 })
	s.done(waits.ID, 1, "done", "k12")
	s.pass(time.Hour)
	s.reaches(mats, waits.ID, "k02", "waiting")
	s.done(waits.ID, 2, "done", "k02")
	s.pass(time.Hour)
	s.wait("K12 is asked again", func() bool { return s.round(waits.ID, "k12") == 2 })
	if found := s.confirmedBy("k12", begin); !slices.Equal(found, []wire.ID{waits.ID}) {
		t.Errorf("as long as K17 waits for the second round K12 learns of %q", found)
	}
	again := map[string]any{"result": "done", "round": 1, "repeated": wire.At(s.now())}
	if code := s.confirms("k12", waits.ID, again); code != "" {
		t.Errorf("K12 has repeated the first round: %q", code)
	}
	if found := s.sees(mats, waits.ID).part("k12"); found != "waiting" {
		t.Errorf("after the repetition K12 is %q", found)
	}
}

// A holder whose database came back from a backup learns that a request was refused, and only about requests for
// which K17 has asked it.
func TestAHolderLearnsWhetherItMayStillAct(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "erasure")
	s.done(made.ID, 1, "refused_legal_hold", "k02")
	s.wait("K12 is asked", func() bool { return s.round(made.ID, "k12") == 1 })
	may := func(component string, request wire.ID) (wanted bool, code string) {
		var said struct {
			Wanted bool `json:"wanted"`
		}
		path := client.Input{Path: map[string]string{"request": string(request)}}
		code = s.ask(component, "checkRequest", path, &said)
		return said.Wanted, code
	}
	if wanted, code := may("k12", made.ID); !wanted || code != "" {
		t.Errorf("before the refusal K12 learns %t, %q", wanted, code)
	}
	reject := verdict(made.ID, map[string]any{"decision": "reject"})
	if code := s.call(dora, "decideRequest", reject, nil); code != "" {
		t.Fatalf("Dora refuses it: %q", code)
	}
	if wanted, code := may("k12", made.ID); wanted || code != "" {
		t.Errorf("after the refusal K12 learns %t, %q", wanted, code)
	}
	if _, code := may("k12", wire.NewID()); code != "invalid.not_found" {
		t.Errorf("about a request that nobody has opened K12 learns %q", code)
	}
	early := s.opens(mats, "erasure")
	if _, code := may("k12", early.ID); code != "forbidden.holder" {
		t.Errorf("about a request that it does not have yet K12 learns %q", code)
	}
}

// round returns how often K17 has asked a holder for something new.
func (s *stage) round(request wire.ID, component string) int {
	s.t.Helper()
	return s.count("SELECT round FROM data_request_part WHERE request = $1 AND component = $2",
		string(request), component)
}

// What a holder says about data that came back is in the evidence chain once and stands in the request, whose
// result it does not change. A legal hold can keep the data for a time.
func TestAnErasureThatWasCarriedOutAgain(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "erasure")
	s.expect(made.asked(1, "k02")) // Until its event is out the request is still open.
	at := wire.At(s.now().Add(time.Hour))
	kept := map[string]any{"result": "refused_legal_hold", "round": 1, "repeated": at, "note": "It is there again."}
	again := map[string]any{"result": "done", "round": 1, "repeated": at}
	if code := s.confirms("k12", made.ID, again); code != "forbidden.holder" {
		t.Errorf("a holder that was not asked erases again: %q", code)
	}
	s.done(made.ID, 1, "done", "k02")
	for _, said := range []map[string]any{kept, kept, again, again} {
		if code := s.confirms("k02", made.ID, said); code != "" {
			t.Fatalf("K02 says %v: %q", said, code)
		}
		for _, each := range s.sees(mia, made.ID).Holders {
			found, wanted := each.Repetition, said["result"]
			if each.Component != "k02" {
				wanted = ""
			}
			if found.Result != wanted || found.At.Equal(at.Time) != (wanted != "") ||
				(found.Note != "") != (wanted == kept["result"]) {
				t.Errorf("%s has said %+v instead of %q", each.Component, found, wanted)
			}
		}
	}
	wanted := []string{
		"opened", "confirmed k02 done", "repeated k02 refused_legal_hold", "repeated k02 done",
	}
	if found := s.proofs(); !slices.Equal(found, wanted) {
		t.Errorf("evidence %q", found)
	}
	found := s.sees(mia, made.ID)
	if found.State != "waiting_for_holders" || found.part("k02") != "done" {
		t.Errorf("after the repetition: %+v", found)
	}
	code := s.confirms("k02", made.ID, map[string]any{"result": "partial", "round": 1})
	if code != "conflict.confirmed" {
		t.Errorf("another result without a repetition: %q", code)
	}
	s.silent()
}

// The connectors of K09 reach systems outside of the platform. None of them confirms an erasure in the name of K09, or
// learns who had one. Every unit asks for legal holds, because each one that deletes has to.
func TestOnlyTheHolderSpeaksForItsComponent(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "erasure")
	s.done(made.ID, 1, "done", "k02")
	s.pass(time.Hour) // K17 asks the others an hour after K02.
	s.wait("K09 is asked", func() bool { return s.round(made.ID, "k09") == 1 })
	const connector = "k09-connector-files"
	for operation, code := range map[string]string{
		"confirm":      s.confirms(connector, made.ID, map[string]any{"result": "done", "round": 1}),
		"checkRequest": s.ask(connector, "checkRequest", at(made.ID), nil),
		"listErasures": s.ask(connector, "listErasures", sinceThen(s.now().Add(-time.Hour)), nil),
	} {
		if code != "forbidden.holder" {
			t.Errorf("%s of a connector: %q", operation, code)
		}
	}
	if found := s.sees(mia, made.ID).part("k09"); found != "waiting" {
		t.Errorf("after the confirmation of a connector K09 is %q", found)
	}
}
