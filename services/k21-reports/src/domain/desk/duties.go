// What K21 has to do at some time without a signal.

package desk

import (
	"context"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Duty is a kind of work that K21 does at some time.
type Duty string

// All are the duties of K21.
var All = []Duty{AskWho, OrderHalt, AskBlock, CheckBlock, AskRenewal, Remind}

// AskWho asks again who answers for an incident, because K02 or K04 could not say it when it opened.
const AskWho Duty = "owners"

// Work is one piece of work that is due.
type Work struct {
	Duty Duty
	// About is the ID of what it is about: for AskWho that of an incident, for Remind that of an obligation,
	// for AskRenewal that of an admission, for all others that of a consequence.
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

// askFirst is the time until K02 or K04 is asked again after an incident has opened without its owners,
// and askPauses are those after that. The incident is only a matter of operations until somebody can say
// who they are.
const askFirst = 2 * time.Second

var askPauses = []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute}

// Duties does what is due.
type Duties struct {
	intake *Intake
	brake  Brake
}

// NewDuties returns the duties of K21. What goes wrong with them becomes a signal of the intake.
func NewDuties(intake *Intake, brake Brake) *Duties {
	return &Duties{intake: intake, brake: brake}
}

// Do does work inside of a change. After an error nothing has happened.
func (d *Duties) Do(ctx context.Context, ledger Ledger, work Work) (Result, error) {
	switch work.Duty {
	case AskWho:
		return d.askWho(ctx, ledger, work)
	case OrderHalt:
		return d.orderHalt(ctx, ledger, work)
	case AskBlock:
		return d.askBlock(ctx, ledger, work)
	case CheckBlock:
		return d.checkBlock(ctx, ledger, work)
	case AskRenewal:
		return d.askRenewal(ctx, ledger, work)
	case Remind:
		return d.remind(ctx, ledger, work)
	default:
		return Result{}, fmt.Errorf("there is no duty %q", work.Duty)
	}
}

// pause returns the time until the next attempt; the last one counts for all further attempts.
func pause(pauses []time.Duration, work Work) time.Duration {
	return pauses[min(work.Attempts, len(pauses)-1)]
}

// askWho asks who answers for an incident. The incident is held only after the answer, so that signals do
// not wait for K02 or K04.
func (d *Duties) askWho(ctx context.Context, ledger Ledger, work Work) (Result, error) {
	asked, err := ledger.Incident(ctx, work.About)
	if err != nil || asked == nil {
		return Result{}, err
	}
	part, name := asked.Kind.About(asked.Subject)
	answers, err := d.intake.directory.WhoAnswers(ctx, part, name)
	if err != nil {
		return Result{Again: pause(askPauses, work), Reason: err}, nil
	}
	current, err := ledger.Hold(ctx, work.About)
	if err != nil || current == nil {
		return Result{}, err
	}
	next, changes := current.Answered(answers, time.Now())
	return Result{}, ledger.Change(ctx, next, changes)
}
