// Calls to models that have no end in the evidence chain (K10 LLD 3.6).

package journal

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/lost"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
)

// margin is for the ends of a call with several providers, for clocks that differ and for an instance that stood
// still for a while.
const margin = 5 * time.Minute

// Patience is how old a call without an end has to be before it counts as lost.
var Patience = calls.Longest() + margin

// Lost implements lost.Chain for calls to models.
type Lost struct {
	Calls    Calls
	Written  *evidence.Reader
	Problems *problem.Catalogue
}

// Read implements lost.Chain. It reads only the current epoch of the chain. Beginnings and ends come in one reading,
// so every entry says how far the chain was read, also one about a call that nobody could take.
func (l Lost) Read(
	ctx context.Context, since time.Time, begun func(lost.Beginning[calls.Entry]), ended func(place string),
) (newest time.Time, err error) {
	err = l.Written.Each(ctx, modelType, since, func(entry evidence.Stored) error {
		var fields calls.Entry
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			return fmt.Errorf("entry %d: %w", entry.Sequence, err)
		}
		if entry.Time.After(newest) {
			newest = entry.Time.Time
		}
		if !fields.Begins() {
			ended(fields.RefersTo)
			return nil
		}
		begun(lost.Beginning[calls.Entry]{
			Place: entry.Reference().Form(), Run: entry.Run, Written: entry.Time.Time, Fields: fields,
		})
		return nil
	})
	return newest, err
}

// Close implements lost.Chain. The entry belongs to the run of the call.
func (l Lost) Close(ctx context.Context, beginning lost.Beginning[calls.Entry]) error {
	call, _ := callctx.From(ctx)
	call.Run = beginning.Run
	ctx, end := callctx.With(ctx, call)
	defer end()
	reason := l.Problems.New("internal.lost").Code
	_, err := l.Calls.End(ctx, []calls.Entry{beginning.Fields.Lost(beginning.Place, reason)}, nil)
	return err
}
