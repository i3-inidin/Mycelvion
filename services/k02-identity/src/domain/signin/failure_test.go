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
	for name, change := range map[string]func(bench *bench){
		"the IDM is gone":          func(b *bench) { b.noAnswer = signin.ErrNoIDM },
		"K13 does not answer":      func(b *bench) { b.noEntry = halted() },
		"K18 does not answer":      func(b *bench) { b.noPerson = halted() },
		"the database is gone":     func(b *bench) { b.noRow = halted() },
		"others change the person": func(b *bench) { b.noPerson = directory.ErrMeanwhile },
		"a refusal without K13": func(b *bench) {
			b.noAnswer, b.noEntry = signin.Refuse(signin.ByIDM, nil), halted()
		},
	} {
		bench := newBench(t)
		state := bench.begin(request())
		change(bench)
		step, err := bench.finish(state)
		if err != nil || step.Failure == nil {
			t.Errorf("%s: %+v, %v", name, step, err)
			continue
		}
		if answer := bench.answer(step); answer.Get("error") != "temporarily_unavailable" || answer.Has("code") {
			t.Errorf("%s: the client gets %v", name, answer)
		}
		if len(bench.outcomes) != 0 {
			t.Errorf("%s: recorded %+v", name, bench.outcomes)
		}
	}
}

func TestTheClientLearnsThatThereIsNoWayToTheIDM(t *testing.T) {
	for name, change := range map[string]func(bench *bench){
		"the IDM is gone":      func(b *bench) { b.noWay = signin.ErrNoIDM },
		"the database is gone": func(b *bench) { b.noRow = halted() },
	} {
		bench := newBench(t)
		uri, err := bench.Push(bench.inRun("chat.answer"), "k01-web", request())
		if err != nil {
			t.Fatal(err)
		}
		change(bench)
		step, err := bench.Begin(bench.inRun("system.anonymous"), "s-k01-web", uri, browser)
		if err != nil || step.Failure == nil || bench.answer(step).Get("error") != "temporarily_unavailable" {
			t.Errorf("%s: %+v, %v", name, step, err)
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
