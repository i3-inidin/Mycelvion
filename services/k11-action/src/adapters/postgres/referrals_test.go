package postgres_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// ask lets a declaration wait for a person and returns the referral.
func (s *stage) ask(key string) *referral.Referral {
	s.t.Helper()
	waiting, opened := s.referred(s.begin(s.wish(wire.NewID(), key)))
	s.end(waiting, opened)
	return opened
}

// referrals returns those about an action, as the first instance finds them.
func (s *stage) referrals(about referral.Bound) []referral.Referral {
	s.t.Helper()
	found, err := s.instances[0].Referrals(s.t.Context(), about)
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

func TestAReferralWaitsForAPerson(t *testing.T) {
	made := open(t)
	opened := made.ask("one")
	found := made.referrals(opened.Bound)
	if len(found) != 1 || found[0].ID != opened.ID || !found[0].Asks(opened.Bound, opened.Rules, made.now()) {
		t.Fatalf("%+v", found)
	}
	if found[0].Validity != opened.Validity || !slices.Equal(found[0].Reasons, opened.Reasons) || found[0].Run != run {
		t.Errorf("%+v", found[0])
	}
	if len(made.changed) != 1 || made.changed[0].State != referral.Pending || made.changed[0].ID != opened.ID {
		t.Errorf("told of %+v", made.changed)
	}
	other := opened.Bound
	other.Purpose = "office.travel"
	if found := made.referrals(other); len(found) != 0 {
		t.Errorf("found for another purpose: %+v", found)
	}
	readable := made.count(`SELECT count(*) FROM referral r JOIN declaration d ON d.referral = r.id
WHERE concat(r.record, r.content, d.record) LIKE '%ben@example.org%'`)
	if readable != 0 {
		t.Error("the parameters can be read in the database")
	}
	made.wait(referral.Patience)
	if found := made.referrals(opened.Bound); len(found) != 0 {
		t.Errorf("found after its time: %+v", found)
	}
}

func TestADeclarationJoinsAReferralThatWaits(t *testing.T) {
	made := open(t)
	opened := made.ask("one")
	made.end(joined(made.begin(made.wish(wire.NewID(), "two")), opened.ID), nil)
	if len(made.changed) != 1 {
		t.Errorf("told %d times", len(made.changed))
	}
	// The person decides while a third declaration is being decided.
	third := joined(made.begin(made.wish(wire.NewID(), "three")), opened.ID)
	made.execute("UPDATE referral SET state = 'confirmed'")
	if err := made.instances[0].End(t.Context(), third, nil); !errors.Is(err, declaration.ErrOvertaken) {
		t.Errorf("%v", err)
	}
	if count := made.count("SELECT count(*) FROM declaration WHERE referral = $1", string(opened.ID)); count != 2 {
		t.Errorf("%d declarations wait for the referral", count)
	}
}

func TestAConfirmationIsGoodForOneToken(t *testing.T) {
	made := open(t)
	opened := made.ask("one")
	made.execute("UPDATE referral SET state = 'confirmed', expires = $1", made.now().Add(referral.Standard))
	var results [4]error
	wishes := make([]declaration.Declaration, len(results))
	for index := range wishes {
		wishes[index] = made.allowed(made.begin(made.wish(wire.NewID(), string(wire.NewID()))))
		wishes[index].Decision.Referral = opened.ID
	}
	together(len(wishes), func(index int) {
		results[index] = made.instances[index%2].End(t.Context(), wishes[index], nil)
	})
	used := 0
	for _, err := range results {
		if err == nil {
			used++
		} else if !errors.Is(err, declaration.ErrOvertaken) {
			t.Error(err)
		}
	}
	if used != 1 {
		t.Errorf("the confirmation was used %d times", used)
	}
	if found := made.referrals(opened.Bound); len(found) != 0 {
		t.Errorf("found after its use: %+v", found)
	}
}

func TestAnEndedConfirmationGivesNoToken(t *testing.T) {
	made := open(t)
	opened := made.ask("one")
	made.execute("UPDATE referral SET state = 'confirmed', expires = $1", made.now().Add(time.Second))
	late := made.allowed(made.begin(made.wish(wire.NewID(), "two")))
	late.Decision.Referral = opened.ID
	made.wait(time.Second)
	if err := made.instances[0].End(t.Context(), late, nil); !errors.Is(err, declaration.ErrOvertaken) {
		t.Errorf("%v", err)
	}
}

func TestTheRulesSeeWhatCameToNothing(t *testing.T) {
	made := open(t)
	// Each ends in another way, a second after the one before.
	ended := func(key, target string, end func(begun declaration.Declaration) declaration.Declaration) wire.ID {
		t.Helper()
		wish := made.wish(wire.NewID(), key)
		wish.Target = target
		made.end(end(made.begin(wish)), nil)
		made.wait(time.Second)
		return wish.ID
	}
	at := func(step declaration.Step) func(declaration.Declaration) declaration.Declaration {
		return func(begun declaration.Declaration) declaration.Declaration { return denied(begun, step) }
	}
	ended("rules", "erp:one", at(declaration.StepRules))
	ended("limits", "erp:two", at(declaration.StepLimits))
	rejected := ended("person", "erp:three", made.allowed)
	blocked := ended("guardian", "erp:four", made.allowed)
	ended("fine", "erp:five", made.allowed)
	made.execute("UPDATE declaration SET state = 'rejected' WHERE id = $1", string(rejected))
	made.execute("UPDATE declaration SET state = 'executed' WHERE id = $1", string(blocked))
	made.execute(`UPDATE attempt SET ending = '{"result": "blocked"}'
WHERE plan = (SELECT plan FROM declaration WHERE id = $1)`, string(blocked))
	unknown, elsewhere := made.wish(wire.NewID(), "unknown"), made.wish(wire.NewID(), "elsewhere")
	unknown.Params, elsewhere.Run = "", wire.NewID()
	made.end(denied(made.begin(unknown), declaration.StepValidation), nil)
	made.end(denied(made.begin(elsewhere), declaration.StepRules), nil)

	past, err := made.instances[1].Earlier(t.Context(), made.wish(wire.NewID(), "next"))
	if err != nil {
		t.Fatal(err)
	}
	params := wire.SHA256([]byte(toBen))
	wanted := []rulebook.Past{
		{Action: "mail.send", Target: "erp:one", Params: params, Ended: rulebook.Denied, Step: "rulebook"},
		{Action: "mail.send", Target: "erp:two", Params: params, Ended: rulebook.Denied, Step: "k16"},
		{Action: "mail.send", Target: "erp:three", Params: params, Ended: rulebook.Rejected},
		{Action: "mail.send", Target: "erp:four", Params: params, Ended: rulebook.Blocked},
	}
	if !slices.Equal(past, wanted) {
		t.Errorf("%+v\ninstead of\n%+v", past, wanted)
	}
}
