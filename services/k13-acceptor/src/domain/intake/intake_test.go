package intake_test

import (
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
)

const (
	person = wire.Pseudonym("p-00000000000000000000000001")
	other  = wire.Pseudonym("p-00000000000000000000000002")
	agent  = wire.Pseudonym("a-00000000000000000000000003")
)

// caller returns a component that writes on its own account.
func caller(workload string) intake.Caller {
	return intake.Caller{
		Workload: workload, Source: "spiffe://test/" + workload, Purpose: "answer", Run: wire.NewID(),
	}
}

// signed returns a component that forwards the token of a person whose agent acts.
func signed(workload string) intake.Caller {
	from := caller(workload)
	from.Signed, from.Area, from.Principal, from.Actor = true, "sales", person, agent
	return from
}

// question returns an entry that K05 may write.
func question() intake.Submission {
	return intake.Submission{Key: "1", Type: "f.question", Version: 1, Fields: jsontext.Value(`{"channel":"web"}`)}
}

// grant returns an entry that K02 may write, about a person.
func grant(principal, actor wire.Pseudonym) intake.Submission {
	return intake.Submission{
		Key: "1", Type: "k02.task-grant", Version: 1, Principal: principal, Actor: actor,
		Fields: jsontext.Value(`{"change":"issued"}`),
	}
}

func TestWhoStandsBehindAnEntry(t *testing.T) {
	named := question()
	named.Principal, named.Actor = person, agent
	half := question()
	half.Principal = person
	wrong := question()
	wrong.Principal, wrong.Actor = other, agent
	for name, test := range map[string]struct {
		caller           intake.Caller
		submission       intake.Submission
		refused          bool
		principal, actor wire.Pseudonym
	}{
		"nobody without a token":             {caller: caller("k05"), submission: question()},
		"the token names both":               {signed("k05"), question(), false, person, agent},
		"the entry says the same":            {signed("k05"), named, false, person, agent},
		"the entry says half of it":          {signed("k05"), half, false, person, agent},
		"the entry says something else":      {caller: signed("k05"), submission: wrong, refused: true},
		"a name without a token":             {caller: caller("k05"), submission: named, refused: true},
		"k02 names a person without a token": {caller("k02"), grant(person, agent), false, person, agent},
		"even k02 cannot contradict a token": {caller: signed("k02"), submission: grant(other, ""), refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			draft, err := intake.NewRules(evidence.Types).Check(test.caller, test.submission)
			if errors.Is(err, intake.ErrDenied) != test.refused || (err != nil && !test.refused) {
				t.Fatalf("error %v", err)
			}
			if draft.Entry.Principal != test.principal || draft.Entry.Actor != test.actor {
				t.Errorf("principal %q, actor %q", draft.Entry.Principal, draft.Entry.Actor)
			}
		})
	}
}

func TestADraftCarriesTheContextOfTheCall(t *testing.T) {
	from := signed("k05")
	draft, err := intake.NewRules(evidence.Types).Check(from, question())
	if err != nil {
		t.Fatal(err)
	}
	got := draft.Entry
	if got.Source != from.Source || got.Run != from.Run || got.Purpose != from.Purpose || got.Area != from.Area {
		t.Errorf("entry %+v", got)
	}
}

func TestWhatDoesNotFitTheCatalogueIsRefused(t *testing.T) {
	change := func(change func(*intake.Submission)) intake.Submission {
		changed := question()
		change(&changed)
		return changed
	}
	for name, test := range map[string]struct {
		writer     string
		submission intake.Submission
		reason     error
	}{
		"unknown type":    {"k05", change(func(s *intake.Submission) { s.Type = "f.unknown" }), intake.ErrField},
		"unknown version": {"k05", change(func(s *intake.Submission) { s.Version = 9 }), intake.ErrField},
		"unknown field": {"k05", change(func(s *intake.Submission) {
			s.Fields = jsontext.Value(`{"channel":"web","text":"x"}`)
		}), intake.ErrField},
		"foreign type": {"k09", question(), intake.ErrDenied},
		"too large": {"k05", intake.Submission{Key: "1", Type: "f.answer", Version: 1, Fields: fullLists()},
			entry.ErrTooLarge},
		"personal part": {"k05", change(func(s *intake.Submission) {
			s.Persons = []intake.Person{{Pseudonym: person, Fields: jsontext.Value(`{}`)}}
		}), intake.ErrNotBuilt},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := intake.NewRules(evidence.Types).Check(caller(test.writer), test.submission)
			if !errors.Is(err, test.reason) {
				t.Errorf("error %v, expected %v", err, test.reason)
			}
		})
	}
}

// fullLists returns the fields of an answer whose two lists are as long as the catalogue allows.
func fullLists() jsontext.Value {
	reference := `"k09:` + strings.Repeat("r", 252) + `"`
	list := "[" + strings.Repeat(reference+",", 199) + reference + "]"
	return jsontext.Value(`{"evidence":` + list + `,"memory":` + list + `}`)
}

// Personal data that ends up in a field by mistake must never get into the chain (K13 LLD 9), and
// the reason for the refusal must not repeat it.
func TestPersonalDataInAFieldIsRefusedAndNotRepeated(t *testing.T) {
	for _, canary := range []string{"DE02120300000000202051", "erika.mustermann@example.org", "Erika Mustermann"} {
		for _, field := range []string{"channel", "question_hash", "data_class"} {
			submission := question()
			submission.Fields = jsontext.Value(`{"` + field + `":"` + canary + `"}`)
			_, err := intake.NewRules(evidence.Types).Check(caller("k05"), submission)
			switch {
			case err == nil && field == "data_class" && !strings.ContainsAny(canary, " @"):
				// A code is any identifier; an account number has the form of one.
			case !errors.Is(err, intake.ErrField):
				t.Errorf("%s in %s: %v", canary, field, err)
			case strings.Contains(err.Error(), canary):
				t.Errorf("the reason repeats the value: %v", err)
			}
		}
	}
}

func TestTheSameContentMatchesWhateverItsPlace(t *testing.T) {
	from := signed("k05")
	check := func(submission intake.Submission) intake.Draft {
		draft, err := intake.NewRules(evidence.Types).Check(from, submission)
		if err != nil {
			t.Fatal(err)
		}
		return draft
	}
	first := question()
	first.Fields = jsontext.Value(`{"channel":"web", "data_class":"internal"}`)
	stored := check(first).Entry
	stored.Time, stored.Previous = wire.Now(), entry.Empty
	same := question()
	same.Fields = jsontext.Value(`{"data_class":"internal","channel":"web"}`)
	if !check(same).Matches(stored) {
		t.Error("the order of the fields makes a difference")
	}
	if check(question()).Matches(stored) {
		t.Error("other fields match")
	}
	from.Run = wire.NewID()
	if check(same).Matches(stored) {
		t.Error("another run matches")
	}
}
