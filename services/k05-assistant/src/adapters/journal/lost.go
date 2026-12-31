// Questions whose instance has died.

package journal

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/lost"
)

// Questions implements lost.Chain. Like Ends it reads only the current epoch of the chain, because a question counts
// as lost when its end is missing, and before a loss of the chain the end can be what was lost.
func (j *Journal) Questions(ctx context.Context, since time.Time, take func(lost.Question)) error {
	return j.written.Each(ctx, questionType, since, func(entry evidence.Stored) error {
		take(lost.Question{Entry: entry.Reference().Form(), Run: entry.Run, Asked: entry.Time.Time})
		return nil
	})
}

// Ends implements lost.Chain.
func (j *Journal) Ends(ctx context.Context, since time.Time, take func(entry string)) error {
	return j.written.Each(ctx, answerType, since, func(entry evidence.Stored) error {
		var fields answerFields
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			return fmt.Errorf("entry %d: %w", entry.Sequence, err)
		}
		take(fields.Question)
		return nil
	})
}

// Lost implements lost.Chain. The entry belongs to the run of the question.
func (j *Journal) Lost(ctx context.Context, question lost.Question) error {
	call, _ := callctx.From(ctx)
	call.Run = question.Run
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	_, err := j.finish(ctx, answerFields{
		Question: question.Entry, Evidence: []string{}, Outcome: answers.Unavailable,
		Reason: j.catalogue.New("internal.lost").Code,
	})
	return err
}
