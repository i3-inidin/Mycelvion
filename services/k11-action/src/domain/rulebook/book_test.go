package rulebook

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// rule makes a version of a rule that speaks when the condition holds.
func rule(t *testing.T, id string, kind Type, condition string, changes ...func(*Content)) *Rule {
	t.Helper()
	content := Content{ID: id, Tier: TierDefault, Type: kind, ActionTypes: []string{"*"}}
	content.Rego = "package rule\n\n" + answers[kind] + " if " + condition + "\n"
	first, _, _ := strings.Cut(id, ".")
	switch {
	case kind == Exception:
		content.Tier, content.Area = TierException, "sales"
	case first == "baseline":
		content.Tier = TierBaseline
	case first != "default":
		content.Area = "sales"
	}
	for _, change := range changes {
		change(&content)
	}
	made, err := Compile(content, 1)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func relaxes(id string) func(*Content) { return func(c *Content) { c.Relaxes = id } }

func book(t *testing.T, rules ...*Rule) *Book {
	t.Helper()
	made, err := NewBook(rules)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// about is an action whose purpose lists the words the rules of a test look for.
func about(words string) Input {
	return Input{
		Action: Action{
			Type: "mail.send", Mode: "write", Target: "smtp:mailbox/self", Parameters: jsontext.Value(`{}`),
		},
		DataClass: "internal", Purpose: words,
	}
}

// deciding names the rules a verdict rests on.
func deciding(verdict Verdict) string {
	found := make([]string, 0, len(verdict.Deciding))
	for _, each := range verdict.Deciding {
		found = append(found, each.ID)
	}
	return strings.Join(found, " ")
}

func TestHowRulesBecomeOneDecision(t *testing.T) {
	has := func(word string) string { return `contains(input.purpose, "` + word + `")` }
	rules := book(t,
		rule(t, "baseline.never", Condition, has("never")),
		rule(t, "default.usually", Condition, has("usually")),
		rule(t, "default.secrets", Condition, has("secrets"), func(c *Content) { c.DataClasses = []string{"secret"} }),
		rule(t, "default.files", Condition, has("files"), func(c *Content) { c.ActionTypes = []string{"file.write"} }),
		rule(t, "default.ask", Referral, has("ask")),
		rule(t, "default.target", Prohibition, `input.target == "smtp:mailbox/closed"`),
		rule(t, "sales.usually", Exception, has("except"), relaxes("default.usually")),
		rule(t, "sales.usually-too", Exception, has("neither"), relaxes("default.usually")),
		rule(t, "sales.ask", Exception, has("unasked"), relaxes("default.ask")),
		// An exception that no check would let pass relaxes nothing.
		rule(t, "sales.never", Exception, "true", relaxes("baseline.never")),
		rule(t, "sales.target", Exception, "true", relaxes("default.target")),
	)
	for name, each := range map[string]struct {
		words, target, confirmed string
		result                   Result
		// spoken and deciding are the names of the rules, all of version 1.
		spoken, deciding string
	}{
		"nothing speaks":        {"x", "", "", Allow, "", ""},
		"the baseline":          {"never", "", "", Deny, "baseline.never", "baseline.never"},
		"a default":             {"usually", "", "", Deny, "default.usually", "default.usually"},
		"a default, relaxed":    {"usually except", "", "", Allow, "default.usually sales.usually", ""},
		"a prohibition":         {"", "smtp:mailbox/closed", "", Deny, "default.target", "default.target"},
		"another action":        {"files", "", "", Allow, "", ""},
		"another class of data": {"secrets", "", "", Allow, "", ""},
		"a referral":            {"ask", "", "", Refer, "default.ask", "default.ask"},
		"a confirmed referral":  {"ask", "", "default.ask@1", Allow, "default.ask", ""},
		"another version of it": {"ask", "", "default.ask@2", Refer, "default.ask", "default.ask"},
		"a relaxed referral":    {"ask unasked", "", "", Allow, "default.ask sales.ask", ""},
		"no person helps":       {"ask usually", "", "default.ask@1", Deny, "default.usually", "default.usually"},
		"relaxed and forbidden": {
			"usually except never", "", "", Deny, "baseline.never default.usually sales.usually", "baseline.never",
		},
	} {
		t.Run(name, func(t *testing.T) {
			input := about(each.words)
			if each.target != "" {
				input.Target = each.target
			}
			verdict, err := rules.Decide(t.Context(), input, []string{each.confirmed})
			if err != nil {
				t.Fatal(err)
			}
			spoken := strings.ReplaceAll(strings.Join(verdict.Rules, " "), "@1", "")
			if verdict.Result != each.result || spoken != each.spoken || deciding(verdict) != each.deciding {
				t.Errorf("got %s by %q of %q, %v", verdict.Result, deciding(verdict), spoken, verdict.Unanswered())
			}
		})
	}
}

// fails is a condition without an answer when the purpose has the word.
const fails = `to_number(split(input.purpose, "fail")[1]) == 1`

// A dry run denies only what would be denied with every value of what it does not know, and says what that is.
func TestWhatIsMissingDecidesNothing(t *testing.T) {
	const (
		unknown = `not input.access.policy_version`
		alone   = `input.autonomy == "unattended"`
	)
	a := func(kind Type, condition string, changes ...func(*Content)) *Rule {
		return rule(t, "default.a", kind, condition, changes...)
	}
	except := func(condition string) *Rule { return rule(t, "sales.a", Exception, condition, relaxes("default.a")) }
	ask, never := rule(t, "default.ask", Referral, "true"), rule(t, "default.never", Condition, "true")
	forFiles := func(c *Content) { c.ActionTypes = []string{"file.write"} }
	only := func(class string) func(*Content) { return func(c *Content) { c.DataClasses = []string{class} } }
	// These add a second rule, which reads only in its name.
	second := func(rule string) func(*Content) { return func(c *Content) { c.Rego += "\n" + rule + "\n" } }
	at := second(`seen.at[input.access.policy_version] := true if input.purpose`)
	in := second(`seen[input.autonomy] contains "x" if input.purpose`)
	access, autonomy := []Member{MemberAccess}, []Member{MemberAutonomy}
	class, clock := []Member{MemberDataClass}, []Member{MemberTime}
	for name, each := range map[string]struct {
		rules  []*Rule
		result Result
		open   []Member
	}{
		"a rule that says no without it":     {[]*Rule{a(Condition, unknown)}, Allow, access},
		"in quotes":                          {[]*Rule{a(Condition, `not input["access"].rules`)}, Allow, access},
		"by going through all":               {[]*Rule{a(Condition, `input[_] == "x"`)}, Allow, members},
		"by taking all":                      {[]*Rule{a(Condition, `count(input) > 3`)}, Allow, members},
		"in the name of a value":             {[]*Rule{a(Condition, `not seen.at["7"]`, at)}, Allow, access},
		"in the name of a set":               {[]*Rule{a(Condition, `not seen.supervised`, in)}, Allow, autonomy},
		"the time":                           {[]*Rule{a(Condition, `input.time > "2027"`)}, Allow, clock},
		"the class":                          {[]*Rule{a(Condition, `input.data_class != "public"`)}, Allow, class},
		"a rule for another class":           {[]*Rule{a(Condition, "true", only("secret"))}, Allow, class},
		"a rule for the class of the target": {[]*Rule{a(Condition, "true", only("internal"))}, Allow, class},
		"the autonomy":                       {[]*Rule{a(Condition, alone)}, Allow, autonomy},
		"a rule that fails without it":       {[]*Rule{a(Condition, `to_number(input.autonomy) > 1`)}, Allow, autonomy},
		"a referral that needs it":           {[]*Rule{a(Referral, unknown)}, Allow, access},
		"a person is asked in any case":      {[]*Rule{a(Condition, unknown), ask}, Refer, access},
		"another rule says no in any case":   {[]*Rule{a(Condition, unknown), never}, Deny, access},
		"an exception that may count":        {[]*Rule{a(Condition, "true"), except(unknown)}, Allow, access},
		"an exception that is not needed":    {[]*Rule{a(Condition, "false"), except(unknown)}, Allow, nil},
		"an exception that counts for sure":  {[]*Rule{a(Condition, "true"), except("true")}, Allow, nil},
		"a rule about something else":        {[]*Rule{a(Condition, unknown, forFiles)}, Allow, nil},
		"a rule that only names the word":    {[]*Rule{a(Condition, `input.purpose == "access"`)}, Allow, nil},
		"a prohibition, which never sees it": {[]*Rule{a(Prohibition, `count(input) > 3`)}, Deny, nil},
	} {
		input := about("x")
		input.Missing = members
		verdict, err := book(t, each.rules...).Decide(t.Context(), input, nil)
		if err != nil || verdict.Result != each.result || !slices.Equal(verdict.Open, each.open) {
			t.Errorf("%s: %s, open %q, %v", name, verdict.Result, verdict.Open, err)
		}
	}
	// When nothing is missing, the same rules decide.
	verdict, err := book(t, a(Condition, unknown)).Decide(t.Context(), about("x"), nil)
	if err != nil || verdict.Result != Deny || verdict.Open != nil {
		t.Errorf("%+v, %v", verdict, err)
	}
}

func TestARuleWithoutAnAnswerDenies(t *testing.T) {
	for name, rules := range map[string][]*Rule{
		"a condition": {rule(t, "default.a", Condition, fails)},
		"a referral":  {rule(t, "default.a", Referral, fails)},
		"an exception": {
			rule(t, "default.b", Condition, "true"), rule(t, "sales.a", Exception, fails, relaxes("default.b")),
		},
		"a rule with an exception": {
			rule(t, "default.a", Condition, fails), rule(t, "sales.b", Exception, "true", relaxes("default.a")),
		},
	} {
		t.Run(name, func(t *testing.T) {
			verdict, err := book(t, rules...).Decide(t.Context(), about("fail"), []string{"default.a@1"})
			if err != nil {
				t.Fatal(err)
			}
			if verdict.Result != Deny || len(verdict.Failures) != 1 {
				t.Errorf("got %+v", verdict)
			}
			if err := verdict.Unanswered(); err == nil || !strings.Contains(err.Error(), ".a@1: ") {
				t.Errorf("the reason is %v", err)
			}
		})
	}
}

func TestNobodyWaitsForTheVerdict(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rules := book(t, rule(t, "default.a", Condition, "false"))
	if verdict, err := rules.Decide(ctx, about("x"), nil); !errors.Is(err, context.Canceled) || verdict.Result != "" {
		t.Errorf("got %+v, %v", verdict, err)
	}
}

// Before the target only the prohibitions count, and they get the facts of what really leaves.
func TestOnlyProhibitionsAreAskedAgain(t *testing.T) {
	rules := book(t,
		rule(t, "baseline.numbers", Prohibition, "input.facts.ibans.count > 0"),
		rule(t, "default.usually", Condition, "true"),
		rule(t, "default.ask", Referral, "true"),
	)
	action := about("x").Action
	if verdict, err := rules.Prohibits(t.Context(), action); err != nil || verdict.Result != Allow {
		t.Errorf("got %+v, %v", verdict, err)
	}
	action.Facts.IBANs.Count = 1
	verdict, err := rules.Prohibits(t.Context(), action)
	if err != nil || verdict.Result != Deny || !slices.Equal(verdict.Rules, []string{"baseline.numbers@1"}) {
		t.Errorf("got %+v, %v", verdict, err)
	}
}

func TestTheVersionNamesTheRules(t *testing.T) {
	first, second := rule(t, "default.a", Condition, "true"), rule(t, "default.b", Condition, "true")
	version := book(t, first, second).Version
	if len(version) != 16 || version != book(t, second, first).Version {
		t.Errorf("version %q depends on the order", version)
	}
	newer := *second
	newer.Version, newer.Hash = 2, wire.SHA256([]byte("newer"))
	for name, other := range map[string]*Book{
		"fewer rules": book(t, first), "a newer rule": book(t, first, &newer), "no rules": book(t),
	} {
		if other.Version == version {
			t.Errorf("%s have the same version", name)
		}
	}
	if _, err := NewBook([]*Rule{second, first, &newer}); err == nil {
		t.Error("two versions of a rule are in force")
	}
}
