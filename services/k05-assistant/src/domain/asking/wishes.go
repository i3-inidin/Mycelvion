// What the person wants to be remembered. The personal memory gets it while the evidence is searched.

package asking

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/planning"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/preferences"
)

// storeTime is how long the personal memory has for everything that one question wants to be remembered. The
// answer waits for it, because it says what came of that.
const storeTime = 5 * time.Second

// storing is the work on what a question wants to be remembered.
type storing struct {
	done  chan struct{}
	found []answers.Remembered
	// lost is why the memory has not taken something.
	lost []error
}

// store gives the personal memory what the person wants to be remembered, beside everything else.
func (w *Work) store(ctx context.Context, plan *planning.Plan, remembered *recall) *storing {
	made := &storing{done: make(chan struct{})}
	go func() {
		defer close(made.done)
		ctx, end := context.WithTimeout(ctx, storeTime)
		defer end()
		for index, text := range plan.Remember {
			came, err := w.storeOne(ctx, index, text, remembered)
			made.found = append(made.found, came)
			if err != nil {
				made.lost = append(made.lost, err)
			}
		}
		if plan.Unclear {
			made.found = append(made.found, answers.Remembered{State: answers.Unclear})
		}
	}()
	return made
}

// storeOne returns what came of one wish, and why the memory has not taken it. What it has already is not stored
// a second time.
func (w *Work) storeOne(
	ctx context.Context, index int, text string, remembered *recall,
) (answers.Remembered, error) {
	if conversation := w.dialogue.Conversation(); !w.question.Direct || !conversation.Personal() {
		return answers.Remembered{Text: text, State: answers.NotHere}, nil
	}
	if before, found := remembered.entry(ctx, text); found {
		return answers.Remembered{Text: text, State: answers.Stored, Entry: before}, nil
	}
	key := string(w.result.Answer.ID) + "." + strconv.Itoa(index)
	switch entry, err := w.with.parts.Memory.Remember(ctx, key, text); {
	case errors.Is(err, preferences.ErrFull):
		return answers.Remembered{Text: text, State: answers.Full}, nil
	case err != nil:
		return answers.Remembered{Text: text, State: answers.Failed}, err
	default:
		return answers.Remembered{Text: text, State: answers.Stored, Entry: entry}, nil
	}
}

// into waits for the end of the work and puts what came of it into the result.
func (s *storing) into(result *Result) {
	<-s.done
	result.Answer.Remembered, result.Unstored = s.found, s.lost
}
