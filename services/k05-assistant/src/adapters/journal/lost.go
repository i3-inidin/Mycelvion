// Questions whose instance has died (K05 LLD 2.6).

package journal

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/lost"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
)

// Patience is how old a question without an end has to be. No answer takes that long, with the proof of its end.
const Patience = 10 * time.Minute

// Question is all that is needed for the end of a lost question: nothing but its place and its run.
type Question struct{}

// Questions are those of all instances. It implements lost.Chain.
type Questions struct{ Journal *Journal }

// Read implements lost.Chain. The ends are read last, so an end can be newer than a question that was not read, and
// only questions say how far the chain was read. Both readings are of the current epoch only.
func (q Questions) Read(
	ctx context.Context, since time.Time, begun func(lost.Beginning[Question]), ended func(place string),
) (newest time.Time, err error) {
	written := q.Journal.written
	err = written.Each(ctx, questionType, since, func(entry evidence.Stored) error {
		if entry.Time.After(newest) {
			newest = entry.Time.Time
		}
		begun(lost.Beginning[Question]{
			Place: entry.Reference().Form(), Run: entry.Run, Written: entry.Time.Time,
		})
		return nil
	})
	if err != nil {
		return newest, err
	}
	return newest, written.Each(ctx, answerType, since, func(entry evidence.Stored) error {
		var fields answerFields
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			return fmt.Errorf("entry %d: %w", entry.Sequence, err)
		}
		ended(fields.Question)
		return nil
	})
}

// Close implements lost.Chain. The entry belongs to the run of the question.
func (q Questions) Close(ctx context.Context, question lost.Beginning[Question]) error {
	call, _ := callctx.From(ctx)
	call.Run = question.Run
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	_, err := q.Journal.finish(ctx, answerFields{
		Question: question.Place, Evidence: []string{}, Outcome: answers.Unavailable,
		Reason: q.Journal.catalogue.New("internal.lost").Code,
	})
	return err
}
