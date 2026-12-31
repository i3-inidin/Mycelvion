// The preferences of the person. The personal memory is asked for them while the plan is made and the evidence
// is searched.

package asking

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/composing"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/preferences"
)

// recallTime is how long the personal memory has at least. An answer that can be written does not wait
// longer to know in which form.
const recallTime = time.Second

// recall is a question to the personal memory.
type recall struct {
	begun time.Time
	// end ends the question, answered or not.
	end  context.CancelFunc
	done chan struct{}

	found []preferences.Preference
	err   error
}

// remember asks for the preferences of the person, beside everything else.
func remember(ctx context.Context, memory preferences.Memory) *recall {
	ctx, end := context.WithCancel(ctx)
	made := &recall{begun: time.Now(), end: end, done: make(chan struct{})}
	go func() {
		defer close(made.done)
		made.found, made.err = memory.Preferences(ctx)
	}()
	return made
}

// result returns the preferences, or why nobody knows them.
func (r *recall) result() ([]preferences.Preference, error) {
	late := time.AfterFunc(recallTime-time.Since(r.begun), r.end)
	defer late.Stop()
	<-r.done
	return preferences.Fitting(r.found), r.err
}

// follow puts the preferences into the brief, which has a class for everything else that is in it.
func (w *Work) follow(remembered *recall, brief *composing.Brief, class catalogue.Class) {
	wishes, err := remembered.result()
	if err != nil {
		w.result.Answer.Memory, w.result.Unread = answers.Unread, err
		return
	}
	if len(wishes) == 0 {
		w.result.Answer.Memory = answers.None
		return
	}
	w.result.Answer.Memory = answers.Applied
	for _, each := range wishes {
		w.result.Preferences = append(w.result.Preferences, each.ID)
		brief.Preferences = append(brief.Preferences, each.Text)
	}
	// Nobody has said how much protection these words need.
	if unlabelled := w.current.Unlabelled(); unlabelled.Rank > class.Rank {
		brief.Class = unlabelled.ID
	}
}
