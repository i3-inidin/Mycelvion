package declaration_test

import (
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
)

// noon is the time in these tests.
var noon = time.Date(2027, 1, 4, 12, 0, 0, 0, time.UTC)

func TestAnAttemptGetsOneTokenAtMost(t *testing.T) {
	mine := declaration.Declaration{Attempt: declaration.Attempt{Number: 1}, StepToken: "token"}
	this := declaration.Seen{Token: "token"}
	refused := declaration.End{Result: declaration.Refused}
	deciding := declaration.Declaration{State: declaration.Open, Until: noon.Add(time.Second)}
	undecided := declaration.Declaration{State: declaration.Open, Until: noon}
	confirmed := declaration.Declaration{State: declaration.Confirmed}
	withdrawn := declaration.Declaration{State: declaration.Withdrawn, Token: declaration.Token{ID: "action"}}
	beside := func(other declaration.Declaration) declaration.Beside {
		return declaration.Beside{This: this, Others: []declaration.Declaration{other}}
	}
	cases := map[string]struct {
		beside declaration.Beside
		wanted error
	}{
		"nothing beside it": {declaration.Beside{This: this}, nil},
		"another token of the attempt": {
			declaration.Beside{This: declaration.Seen{Token: "other"}}, declaration.ErrStep,
		},
		"an attempt that has ended": {
			declaration.Beside{This: declaration.Seen{Token: "token", End: &refused}}, declaration.ErrStepUsed,
		},
		"one that is being decided":                {beside(deciding), declaration.ErrBusy},
		"one that could not be decided":            {beside(undecided), nil},
		"one that a person has confirmed":          {beside(confirmed), nil},
		"one that had its token and was withdrawn": {beside(withdrawn), declaration.ErrStepUsed},
	}
	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := mine.Admit(each.beside, noon); !errors.Is(err, each.wanted) {
				t.Errorf("%v instead of %v", err, each.wanted)
			}
		})
	}
}

func TestASecondAttemptFollowsOneThatDidNoHarm(t *testing.T) {
	cited := wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("7"))}
	elsewhere := wire.EvidenceRef{Sequence: 8, Hash: cited.Hash}
	same, other := wire.SHA256([]byte("same")), wire.SHA256([]byte("other"))
	mine := declaration.Declaration{
		Attempt: declaration.Attempt{Number: 2}, StepToken: "token", RetryOf: cited, Params: same,
	}
	cases := map[string]struct {
		first *declaration.End
		may   bool
	}{
		"failed": {&declaration.End{Result: declaration.Failed, Evidence: cited, Params: other}, true},
		"failed, but another entry is cited": {
			&declaration.End{Result: declaration.Failed, Evidence: elsewhere}, false,
		},
		"unresolved": {&declaration.End{Result: declaration.Unresolved, Evidence: cited, Params: same}, false},
		"unresolved at a tool that does the same only once": {
			&declaration.End{Result: declaration.Unresolved, Repeatable: true, Evidence: cited, Params: same}, true,
		},
		"unresolved, and now something else": {
			&declaration.End{Result: declaration.Unresolved, Repeatable: true, Evidence: cited, Params: other}, false,
		},
		"done":       {&declaration.End{Result: declaration.Done, Evidence: cited, Params: same}, false},
		"refused":    {&declaration.End{Result: declaration.Refused, Evidence: cited}, false},
		"blocked":    {&declaration.End{Result: declaration.Blocked, Evidence: cited, Params: same}, false},
		"unknown":    {&declaration.End{Result: declaration.Unknown, Evidence: cited, Params: same}, false},
		"still open": {nil, false},
	}
	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			beside := declaration.Beside{
				This: declaration.Seen{Token: "token"}, First: &declaration.Seen{Token: "first", End: each.first},
			}
			_, err := mine.Admit(beside, noon)
			if (err == nil) != each.may || (err != nil && !errors.Is(err, declaration.ErrStep)) {
				t.Errorf("%v", err)
			}
		})
	}
	alone := declaration.Beside{This: declaration.Seen{Token: "token"}}
	if _, err := mine.Admit(alone, noon); !errors.Is(err, declaration.ErrStep) {
		t.Errorf("a second attempt without a first one: %v", err)
	}
}

func TestARequestThatComesAgainFindsItsDeclaration(t *testing.T) {
	content := wire.SHA256([]byte("a mail"))
	this := declaration.Seen{Token: "token"}
	known := declaration.Declaration{
		ID: "first", Attempt: declaration.Attempt{Number: 1}, StepToken: "token", Content: content, Round: 1,
		State: declaration.Open, Until: noon,
	}
	again := known
	again.ID, again.Until = "second", noon.Add(time.Minute)
	admit := func(change func(known, again *declaration.Declaration)) (declaration.Declaration, error) {
		mine, other := again, known
		change(&other, &mine)
		return mine.Admit(declaration.Beside{This: this, Known: &other}, noon)
	}

	taken, err := admit(func(_, _ *declaration.Declaration) {})
	if err != nil || taken.ID != known.ID || taken.Round != 2 || !taken.Until.Equal(again.Until) {
		t.Errorf("an interrupted declaration is taken up as %+v, %v", taken, err)
	}
	answered, err := admit(func(known, _ *declaration.Declaration) { known.State = declaration.Denied })
	if err != nil || answered.ID != known.ID || answered.State != declaration.Denied || answered.Round != 1 {
		t.Errorf("an answered declaration is %+v, %v", answered, err)
	}
	_, err = admit(func(known, _ *declaration.Declaration) { known.Until = noon.Add(time.Second) })
	if !errors.Is(err, declaration.ErrBusy) {
		t.Errorf("a declaration that is being decided: %v", err)
	}
	_, err = admit(func(_, again *declaration.Declaration) { again.Content = wire.SHA256([]byte("a letter")) })
	if !errors.Is(err, declaration.ErrOtherRequest) {
		t.Errorf("the key of another request: %v", err)
	}
	ended := declaration.Beside{Known: &known, This: declaration.Seen{
		Token: "token", End: &declaration.End{Result: declaration.Failed},
	}}
	if _, err := again.Admit(ended, noon); !errors.Is(err, declaration.ErrStepUsed) {
		t.Errorf("an interrupted declaration of an attempt that has ended: %v", err)
	}
}
