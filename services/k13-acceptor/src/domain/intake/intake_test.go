package intake_test

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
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
	name := identity.Name{Installation: "test", Component: workload}
	return intake.Caller{Name: name, Purpose: "answer", Run: wire.NewID()}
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
		Key: "1", Type: "k02.task-grant", Version: 2, Principal: principal, Actor: actor,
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

// The type is one that any unit of K02 may write, so the name of the unit is not that of the component.
func TestADraftCarriesTheContextOfTheCall(t *testing.T) {
	from := signed("k02-directory")
	draft, err := intake.NewRules(evidence.Types).Check(from, grant(person, agent))
	if err != nil {
		t.Fatal(err)
	}
	got := draft.Entry
	if got.Source != "spiffe://test/k02-directory" || got.Run != from.Run || got.Purpose != from.Purpose ||
		got.Area != from.Area || draft.Component != "k02" {
		t.Errorf("entry %+v of %s", got, draft.Component)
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
		"exact type of another unit": {"k09-connector-files", change(func(s *intake.Submission) {
			s.Type = "w.deletion"
		}), intake.ErrDenied},
		"too large": {"k05", intake.Submission{Key: "1", Type: "f.answer", Version: 3, Fields: fullLists()},
			entry.ErrTooLarge},
		"personal part of a type without any": {"k05", change(func(s *intake.Submission) {
			s.Persons = []intake.Person{{Pseudonym: string(person), Fields: jsontext.Value(`{}`)}}
		}), intake.ErrField},
		"unknown personal field": {"k11", approval(`{"name":"x"}`), intake.ErrField},
		"the same person twice":  {"k11", approval(`{}`, `{}`), intake.ErrField},
		"too many people":        {"k11", crowd(1000), entry.ErrTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := intake.NewRules(evidence.Types).Check(caller(test.writer), test.submission)
			if !errors.Is(err, test.reason) {
				t.Errorf("error %v, expected %v", err, test.reason)
			}
		})
	}
}

// While an installation is updated, units of the release before, of this one and of the next one write. Each entry is
// checked against the version that it names and keeps it.
func TestEveryVersionThatCanBeWrittenIsTaken(t *testing.T) {
	schemas := `"schemas":{"$defs":{
		"before":{"type":"object","properties":{"old":{"type":"number"}},"additionalProperties":false},
		"now":{"type":"object","properties":{"step":{"type":"number"}},"additionalProperties":false}}}`
	kind := `{"type":"f.access","version":%d,"writers":["%s"],"fields":"%s"%s}`
	part := func(text string, values ...any) *contract.Contract {
		return contract.MustLoad(fmt.Appendf(nil, "{"+text+","+schemas+"}", values...))
	}
	types := part(`"types":[`+kind+`],"next":[`+kind+`]`, 3, "k03", "now", "", 4, "k03-other", "now", "")
	earlier := part(`"released":[`+kind+`,`+kind+`]`, 1, "k03", "before", `,"gone":true`, 2, "k03", "before", "")
	for name, test := range map[string]struct {
		writer  string
		version int
		fields  string
		reason  error
	}{
		"of this release":                {"k03", 3, `{"step":1}`, nil},
		"of the release before":          {"k03", 2, `{"old":1}`, nil},
		"of the next release":            {"k03-other", 4, `{"step":1}`, nil},
		"of a release that is gone":      {"k03", 1, `{"old":1}`, intake.ErrField},
		"of a release that nobody knows": {"k03", 5, `{"step":1}`, intake.ErrField},
		"with fields of another version": {"k03", 2, `{"step":1}`, intake.ErrField},
		"by who may write another one":   {"k05", 4, `{"step":1}`, intake.ErrDenied},
	} {
		submission := intake.Submission{Key: "1", Type: "f.access", Version: test.version}
		submission.Fields = jsontext.Value(test.fields)
		draft, err := intake.NewRules(types, earlier).Check(caller(test.writer), submission)
		if !errors.Is(err, test.reason) || err == nil && draft.Entry.Version != test.version {
			t.Errorf("%s: version %d, %v", name, draft.Entry.Version, err)
		}
	}
	own, err := intake.NewRules(types, earlier).Own(caller("k03").Name, "f.access", struct{}{})
	if err != nil || own.Entry.Version != 3 {
		t.Errorf("K13 itself writes version %d, %v", own.Entry.Version, err)
	}
}

// approval returns an entry of K11 with personal parts that all belong to the same person.
func approval(parts ...string) intake.Submission {
	made := intake.Submission{
		Key: "1", Type: "h.approval", Version: 1, Fields: jsontext.Value(`{"result":"confirmed"}`),
	}
	for _, part := range parts {
		made.Persons = append(made.Persons, intake.Person{Pseudonym: string(person), Fields: jsontext.Value(part)})
	}
	return made
}

// crowd returns an entry of K11 about many people.
func crowd(count int) intake.Submission {
	made := approval()
	for number := range count {
		pseudonym := fmt.Sprintf("p-%026d", number)
		made.Persons = append(made.Persons, intake.Person{Pseudonym: pseudonym, Fields: jsontext.Value(`{}`)})
	}
	return made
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

func TestWhatIsSaidAboutPeopleIsNotRepeatedInAReason(t *testing.T) {
	const canary = "Erika Mustermann of the third floor, whose title is longer than a field"
	_, err := intake.NewRules(evidence.Types).Check(caller("k11"), approval(`{"approver":"`+canary+`"}`))
	if !errors.Is(err, intake.ErrField) || strings.Contains(err.Error(), "Erika") {
		t.Errorf("error %v", err)
	}
}

func TestTheOrderOfPeopleMakesNoDifference(t *testing.T) {
	rules, from := intake.NewRules(evidence.Types), caller("k11")
	one := intake.Person{Pseudonym: string(person), Fields: jsontext.Value(`{"approver": "a"}`)}
	two := intake.Person{Pseudonym: string(other), Fields: jsontext.Value(`{"approver": "b"}`)}
	check := func(persons ...intake.Person) intake.Draft {
		submission := approval()
		submission.Persons = persons
		draft, err := rules.Check(from, submission)
		if err != nil {
			t.Fatal(err)
		}
		return draft
	}
	first, second := check(one, two), check(two, one)
	if !first.Equal(second) || first.Persons[0].Pseudonym != string(person) || first.Retention != "standard" {
		t.Errorf("drafts %+v and %+v", first, second)
	}
	stored := first.Entry
	stored.PersonalParts = []entry.PersonalPart{
		{Ring: "k13.person/" + string(person) + "/2026/standard"},
		{Ring: "k13.person/" + string(other) + "/2026/standard"},
	}
	if !second.Matches(stored) {
		t.Error("the same people do not match")
	}
	if check(one).Matches(stored) || check(one).Equal(first) {
		t.Error("fewer people match")
	}
	two.Fields = jsontext.Value(`{"approver": "c"}`)
	if check(one, two).Equal(first) {
		t.Error("other fields are equal")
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
