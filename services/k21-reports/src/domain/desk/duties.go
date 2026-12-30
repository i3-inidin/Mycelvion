// What K21 has to do at some time without a signal.

package desk

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Duty is a kind of work that K21 does at some time.
type Duty string

// AskWho asks again who answers for an incident, because K02 or K04 could not say it when it opened.
const AskWho Duty = "owners"

// Work is one piece of work that is due.
type Work struct {
	Duty Duty
	// About is the ID of what it is about, for AskWho that of an incident.
	About wire.ID
	// Attempts counts those before this one.
	Attempts int
}

// Result says how work went.
type Result struct {
	// Again is the time until the next attempt; zero means that nothing is left to do.
	Again time.Duration
	// Reason says why there has to be another attempt.
	Reason error
}

// askPauses are the times until K02 or K04 is asked again. The last one counts for all further attempts:
// an incident without its owners is only a matter of operations until somebody can say who they are.
var askPauses = []time.Duration{2 * time.Second, 10 * time.Second, time.Minute, 5 * time.Minute}

// Duties does what is due.
type Duties struct {
	directory Directory
}

// NewDuties returns the duties of K21.
func NewDuties(directory Directory) *Duties {
	return &Duties{directory: directory}
}

// Do does work inside of a change. After an error nothing has happened.
func (d *Duties) Do(ctx context.Context, ledger Ledger, work Work) (Result, error) {
	return d.askWho(ctx, ledger, work)
}

// askWho asks who answers for an incident. The incident is held only after the answer, so that signals do
// not wait for K02 or K04.
func (d *Duties) askWho(ctx context.Context, ledger Ledger, work Work) (Result, error) {
	asked, err := ledger.Incident(ctx, work.About)
	if err != nil || asked == nil {
		return Result{}, err
	}
	part, name := asked.Kind.About(asked.Subject)
	answers, err := d.directory.WhoAnswers(ctx, part, name)
	if err != nil {
		return Result{Again: askPauses[min(work.Attempts+1, len(askPauses)-1)], Reason: err}, nil
	}
	current, err := ledger.Hold(ctx, work.About)
	if err != nil || current == nil {
		return Result{}, err
	}
	next, changes := current.Answered(answers, time.Now())
	return Result{}, ledger.Change(ctx, next, changes)
}
