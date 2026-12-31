package declaration_test

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// asking returns a rule of an area that wants a person to look at every mail.
func asking(t *testing.T, id string, minutes int) *rulebook.Rule {
	t.Helper()
	rule, err := rulebook.Compile(rulebook.Content{
		ID: id, Area: "finance", Tier: rulebook.TierDefault, Type: rulebook.Referral, Title: "Somebody reads it",
		ReasonCode: "mail_read", Owner: "s-finance", ActionTypes: []string{"mail.send"}, ApprovalMinutes: minutes,
		Rego: "package rule\n\nrefer if input.facts.recipients.count > 0\n",
	}, 1)
	if err != nil {
		t.Fatal(err)
	}
	return rule
}

func TestAReferralWaitsForAPerson(t *testing.T) {
	w := newWorld(t, asking(t, "finance.mail.read", 0), asking(t, "finance.mail.quick", 5))
	made, err := w.declare(mail())
	if err != nil {
		t.Fatal(err)
	}
	if made.State != declaration.Referred || made.Decision.Result != rulebook.Refer || w.wasAsked("k19") {
		t.Fatalf("state %s, result %s, asked %q", made.State, made.Decision.Result, w.asked)
	}
	opened := w.opened[0]
	if opened == nil || opened.ID != made.Decision.Referral || opened.Declaration != made.ID {
		t.Fatalf("the referral %+v of %+v", opened, made.Decision)
	}
	wanted := []string{"finance.mail.quick@1", "finance.mail.read@1"}
	if !slices.Equal(opened.Rules, wanted) || len(opened.Reasons) != 2 {
		t.Errorf("rules %q, reasons %q", opened.Rules, opened.Reasons)
	}
	// The strictest rule says how long a confirmation lasts.
	if opened.Validity != 5*time.Minute || !opened.Expires.Equal(noon.Add(24*time.Hour)) {
		t.Errorf("a confirmation lasts %s, and the person has until %s", opened.Validity, opened.Expires)
	}
	if !w.wasAsked("release") || w.ended[0].Reservation != "" {
		t.Error("K16 holds room for something that waits for a person")
	}
}

func TestNobodyIsAskedTwiceAboutTheSame(t *testing.T) {
	w := newWorld(t, asking(t, "finance.mail.read", 0))
	first, err := w.declare(mail())
	if err != nil {
		t.Fatal(err)
	}
	w.referrals = []referral.Referral{*w.opened[0]}
	second, err := w.declare(mail())
	if err != nil {
		t.Fatal(err)
	}
	if second.Decision.Referral != first.Decision.Referral || w.opened[1] != nil {
		t.Errorf("a new referral %s beside %s", second.Decision.Referral, first.Decision.Referral)
	}
}

func TestAConfirmationIsAboutTheRulesItNames(t *testing.T) {
	rule := asking(t, "finance.mail.read", 0)
	cases := map[string]struct {
		rules   []string
		allowed bool
	}{
		"the rule that asks": {[]string{rule.Name()}, true},
		"another version":    {[]string{"finance.mail.read@2"}, false},
		"another rule":       {[]string{"finance.mail.quick@1"}, false},
	}
	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			w, wish := newWorld(t, rule), mail()
			before, err := w.declare(wish)
			if err != nil {
				t.Fatal(err)
			}
			confirmed := *w.opened[0]
			confirmed.State, confirmed.Rules = referral.Confirmed, each.rules
			confirmed.Expires = noon.Add(time.Minute)
			w.referrals = []referral.Referral{confirmed}
			after, err := w.declare(wish)
			if err != nil {
				t.Fatal(err)
			}
			if allowed := after.State == declaration.Allowed; allowed != each.allowed {
				t.Errorf("state %s", after.State)
			}
			if used := after.Decision.Referral == before.Decision.Referral; used != each.allowed {
				t.Errorf("referral %s after %s", after.Decision.Referral, before.Decision.Referral)
			}
		})
	}
}

func TestOneConfirmationHasToCoverEveryRuleThatAsks(t *testing.T) {
	first, second := asking(t, "finance.mail.read", 0), asking(t, "finance.mail.quick", 0)
	w := newWorld(t, first, second)
	probe, err := w.declare(mail())
	if err != nil {
		t.Fatal(err)
	}
	w.referrals = []referral.Referral{{
		ID: "waiting", Bound: probe.Bound(), Rules: []string{first.Name()},
		State: referral.Confirmed, Expires: noon.Add(time.Minute),
	}}
	made, err := w.declare(mail())
	if err != nil {
		t.Fatal(err)
	}
	if made.State != declaration.Referred || !slices.Equal(w.opened[1].Rules, []string{second.Name(), first.Name()}) {
		t.Errorf("state %s, and a person is asked about %q", made.State, w.opened[1].Rules)
	}
}

func TestAConfirmationThatNoRuleNeedsIsNotUsed(t *testing.T) {
	w := newWorld(t)
	probe, err := w.declare(mail())
	if err != nil {
		t.Fatal(err)
	}
	w.referrals = []referral.Referral{{
		ID: "waiting", Bound: probe.Bound(), Rules: []string{"finance.mail.read@1"},
		State: referral.Confirmed, Expires: noon.Add(time.Minute),
	}}
	made, err := w.declare(mail())
	if err != nil || made.State != declaration.Allowed || made.Decision.Referral != "" {
		t.Errorf("%+v, %v", made, err)
	}
}
