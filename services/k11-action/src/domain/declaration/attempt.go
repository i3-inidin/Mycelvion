// The rules for the attempts of a plan step (K11 LLD 2.4, 3.1 and 3.5): an attempt gets one action token
// at most, and a second attempt follows only a first one that did nothing, or whose tool does the same
// request only once. The rules know no database; the adapter applies them to rows that it has locked.

package declaration

import (
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// End is how an attempt has ended, as the entry t.step says it.
type End struct {
	Result Result
	Reason string
	// Repeatable says that the tool does the same request only once, so that a second attempt can do no
	// harm although nobody knows what the first one did.
	Repeatable bool
	Evidence   wire.EvidenceRef
	// Action, Tool and Params are what was sent, if anything was: the type, the tool with its version, and the
	// hash of the parameters.
	Action string
	Tool   string
	Params wire.Hash
}

// isRepeatedBy reports whether a declaration is about the request that was sent. The tool takes both for one only
// then: another version of it can have another guarantee, or look for the key in another place.
func (e End) isRepeatedBy(next Declaration) bool {
	return e.Action == next.Action && e.Tool == next.Tool && e.Params == next.Params
}

// MayHaveActed reports whether the action of an attempt may have taken place.
func (e End) MayHaveActed() bool {
	return e.Result == Done || e.Result == Unresolved || e.Result == Unknown
}

// After returns the end of a second attempt as it is when the first one may have acted. Failed would say that
// nothing has happened, and somebody could order the same again (K11 LLD 3.5).
func (e End) After(mayHaveActed bool) End {
	if mayHaveActed && e.Result == Failed {
		e.Result = Unresolved
	}
	return e
}

// Result is the result of an attempt (t.step).
type Result string

// The results that K11 writes.
const (
	Done       Result = "done"
	Failed     Result = "failed"
	Unresolved Result = "unresolved"
	Refused    Result = "refused"
	Blocked    Result = "blocked"
	Unknown    Result = "unknown"
)

// The reasons that K11 gives for a result (t.step).
const (
	// NotExecuted means that nothing was sent.
	NotExecuted = "not_executed"
	// TokenExpired means that nothing was sent before the step token ended.
	TokenExpired = "token_expired"
	// Halted means that a halt came between the use of the action token and the tool, or that nobody knew the
	// state of the halts any more. Nothing was sent.
	Halted = "halted"
	// TargetError means that the tool has refused the action.
	TargetError = "target_error"
	// Timeout means that the action was sent and no answer came that says what became of it.
	Timeout = "timeout"
	// Internal means that the action may have been sent, and that K11 cannot say more: it has stopped on the
	// way, or tool and guardian contradict each other.
	Internal = "internal"
)

// Seen is an attempt that K11 knows.
type Seen struct {
	Attempt Attempt
	// Token is the step token by which K11 knows the attempt.
	Token wire.ID
	// End is nil as long as the attempt can still be used.
	End *End
}

// Beside is what K11 knows about the plan step of a declaration.
type Beside struct {
	// Known is the declaration that the same caller has made with the same key, if there is one.
	Known *Declaration
	// First is the first attempt, for a declaration of the second one; nil when K11 has not seen it.
	First *Seen
	// This is the attempt of the declaration itself.
	This Seen
	// Others are the other declarations of this attempt.
	Others []Declaration
}

// Admit returns the declaration that somebody can begin to decide now. When its request was there
// before, that is the known one: with its answer if it has one, and otherwise in a new round. Only what is
// Open then has to be stored.
func (d Declaration) Admit(beside Beside, now time.Time) (Declaration, error) {
	if known := beside.Known; known != nil {
		switch {
		case known.Content != d.Content:
			return Declaration{}, ErrOtherRequest
		case known.State != Open:
			return *known, nil
		case known.beingDecided(now):
			return Declaration{}, ErrBusy
		}
		round, until := known.Round+1, d.Until
		d = *known
		d.Round, d.Until = round, until
	}
	return d, d.mayBegin(beside, now)
}

// mayBegin returns nil when the attempt can still get its action token.
func (d Declaration) mayBegin(beside Beside, now time.Time) error {
	switch {
	case beside.This.Token != d.StepToken:
		return fmt.Errorf("%w: K02 has given out one token for the attempt, and it was another one", ErrStep)
	case beside.This.End != nil:
		return fmt.Errorf("%w: it has ended with %s", ErrStepUsed, beside.This.End.Result)
	}
	if err := d.follows(beside.First); err != nil {
		return err
	}
	for _, other := range beside.Others {
		switch {
		case other.Token.ID != "":
			return fmt.Errorf("%w: it had its action token", ErrStepUsed)
		case other.beingDecided(now):
			return ErrBusy
		}
	}
	return nil
}

// follows returns nil for a first attempt, and for a second one that cites the end of the first one and
// is allowed after it.
func (d Declaration) follows(first *Seen) error {
	if d.Attempt.Number == 1 {
		return nil
	}
	if first == nil || first.End == nil || first.End.Evidence != d.RetryOf {
		return fmt.Errorf("%w: it does not cite the end of the first attempt", ErrStep)
	}
	switch end := first.End; {
	case end.Result == Failed:
		return nil
	case end.Result == Unresolved && end.Repeatable && end.isRepeatedBy(d):
		return nil
	case end.Result == Unresolved && end.Repeatable:
		return fmt.Errorf("%w: after an unknown outcome the action, the tool with its version and the "+
			"parameters have to stay the same", ErrStep)
	}
	return fmt.Errorf("%w: nothing follows an attempt that has ended with %s", ErrStep, first.End.Result)
}
