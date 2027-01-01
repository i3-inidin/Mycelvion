// Tests of a sign-in while something does not answer (K02 LLD part 4, 3; I-03).

package signin_test

import (
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
)

// halted is what K02 gets when K13 or K18 does not answer.
func halted() error {
	return &problem.Problem{Code: "k02.halted.evidence", Class: problem.Halted}
}

func TestWhatPassesIsNoRefusal(t *testing.T) {
	away := &problem.Problem{Code: "k02.unavailable.provider", Class: problem.Unavailable}
	for name, each := range map[string]struct {
		change func(bench *bench)
		class  string
	}{
		"the IDM is gone":          {func(b *bench) { b.noAnswer = signin.ErrNoIDM }, ""},
		"K13 does not answer":      {func(b *bench) { b.noEntry = halted() }, "halted"},
		"K18 does not answer":      {func(b *bench) { b.noPerson = halted() }, "halted"},
		"the database is gone":     {func(b *bench) { b.noRow = halted() }, "halted"},
		"something else is away":   {func(b *bench) { b.noPerson = away }, ""},
		"others change the person": {func(b *bench) { b.noPerson = directory.ErrMeanwhile }, ""},
		"a refusal without K13": {func(b *bench) {
			b.noAnswer, b.noEntry = signin.Refuse(signin.ByIDM, nil), halted()
		}, "halted"},
	} {
		bench := newBench(t)
		state := bench.begin(request())
		each.change(bench)
		step, err := bench.finish(state)
		if err != nil || step.Failure == nil {
			t.Errorf("%s: %+v, %v", name, step, err)
			continue
		}
		if answer := bench.answer(step); answer.Get("error") != "temporarily_unavailable" || answer.Has("code") ||
			answer.Get("error_class") != each.class {
			t.Errorf("%s: the client gets %v", name, answer)
		}
		if len(bench.outcomes) != 0 {
			t.Errorf("%s: recorded %+v", name, bench.outcomes)
		}
	}
}

func TestThatTheNamesAreOldIsRecorded(t *testing.T) {
	for reason, refused := range map[signin.Reason]error{"": nil, signin.NotAllowed: directory.ErrNotAllowed} {
		bench := newBench(t)
		bench.unnamed, bench.noPerson = true, refused
		step, err := bench.finish(bench.begin(request()))
		if err != nil || !step.Unnamed || bench.answer(step).Has("code") != (refused == nil) {
			t.Errorf("%q: %+v, %v", reason, step, err)
		}
		expected := signin.Outcome{Connection: "staff", Principal: person, Reason: reason, Unnamed: true}
		if len(bench.outcomes) != 1 || bench.outcomes[0] != expected {
			t.Errorf("%q: recorded %+v", reason, bench.outcomes)
		}
	}
}

// What a halt causes in the middle of a sign-in is no reason of a refusal, and the other way round.
func TestARefusalSaysNothingAboutAHalt(t *testing.T) {
	bench := newBench(t)
	state := bench.begin(request())
	bench.noAnswer = signin.Refuse(signin.ByIDM, halted())
	step, err := bench.finish(state)
	if err != nil {
		t.Fatal(err)
	}
	if answer := bench.answer(step); answer.Get("error") != "access_denied" || answer.Has("error_class") {
		t.Errorf("the client gets %v", answer)
	}
}

func TestTheClientLearnsThatThereIsNoWayToTheIDM(t *testing.T) {
	for name, each := range map[string]struct {
		change func(bench *bench)
		class  string
	}{
		"the IDM is gone":      {func(b *bench) { b.noWay = signin.ErrNoIDM }, ""},
		"the database is gone": {func(b *bench) { b.noRow = halted() }, "halted"},
	} {
		bench := newBench(t)
		uri, err := bench.Push(bench.inRun("chat.answer"), "k01-web", request())
		if err != nil {
			t.Fatal(err)
		}
		each.change(bench)
		step, err := bench.Begin(bench.inRun("system.anonymous"), "s-k01-web", uri, browser)
		if err != nil || step.Failure == nil {
			t.Errorf("%s: %+v, %v", name, step, err)
			continue
		}
		answer := bench.answer(step)
		if answer.Get("error") != "temporarily_unavailable" || answer.Get("error_class") != each.class {
			t.Errorf("%s: the client gets %v", name, answer)
		}
	}
}

func TestADefectIsNotHidden(t *testing.T) {
	bench, defect := newBench(t), errors.New("a defect")
	state := bench.begin(request())
	bench.noPerson = defect
	if step, err := bench.finish(state); !errors.Is(err, defect) || step != nil {
		t.Errorf("%+v, %v", step, err)
	}
	if len(bench.outcomes) != 0 || len(bench.tickets) != 0 {
		t.Errorf("recorded %+v, %d codes", bench.outcomes, len(bench.tickets))
	}
}
