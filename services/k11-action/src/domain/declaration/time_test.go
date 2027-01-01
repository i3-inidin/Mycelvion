package declaration_test

import (
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
)

// decisions are the ways to ask K11 about a mail, for a caller that waits until some time.
var decisions = map[string]func(w *world, end time.Time) error{
	"a declaration": func(w *world, end time.Time) error {
		wish := mail()
		wish.Call.Deadline = end
		_, err := w.declare(wish)
		return err
	},
	"a dry run": func(w *world, end time.Time) error {
		ctx, cancel := callctx.With(w.t.Context(), callctx.Call{Deadline: end})
		defer cancel()
		_, err := w.desk.Preview(ctx, trial())
		return err
	},
}

// Who asks K11 waits a little longer than this, and gets the error of K11 and not one of its own.
func TestADecisionEndsInTime(t *testing.T) {
	const longest = 30 * time.Second
	for name, decide := range decisions {
		for _, end := range []time.Time{{}, time.Now().Add(time.Hour)} {
			w, before := newWorld(t), time.Now()
			if err := decide(w, end); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if w.ends.Before(before.Add(longest)) || w.ends.After(time.Now().Add(longest)) {
				t.Errorf("%s that begins at %s may last until %s", name, before, w.ends)
			}
		}
		w, soon := newWorld(t), time.Now().Add(20*time.Second)
		if err := decide(w, soon); err != nil || !w.ends.Equal(soon) {
			t.Errorf("%s may last until %s instead of %s, %v", name, w.ends, soon, err)
		}
	}
}

// Storing a decision can ask K18, so it has all the time there is. Nobody else begins before, or two decisions
// would take effect.
func TestNobodyBeginsWhileADecisionIsStored(t *testing.T) {
	w, wish := newWorld(t), mail()
	w.desk.Now = time.Now
	wish.Call.Deadline = time.Now().Add(2 * time.Second)
	made, err := w.declare(wish)
	if err != nil || !w.stored.Equal(made.Until) {
		t.Errorf("stored until %s, and the next one may begin at %s, %v", w.stored, made.Until, err)
	}
}

// Time that is over is no fault of whoever happened to be asked last, and a fault of theirs is no lack of time.
func TestADecisionThatIsLateSaysSo(t *testing.T) {
	for name, decide := range decisions {
		for _, end := range []time.Time{{}, time.Now().Add(-time.Second)} {
			w := newWorld(t)
			w.failures["adapter"] = errors.New("no answer")
			err := decide(w, end)
			if err == nil || errors.Is(err, declaration.ErrLate) == end.IsZero() {
				t.Errorf("%s until %s: %v", name, end, err)
			}
		}
	}
}
