// The end of a call. An answer that is ready only when its caller stops waiting reaches nobody. Then the
// caller, its log and K15 see a component that is silent, and cannot tell it from one that is gone.

package server

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
)

// A tenth of the time that a call has left, but never more than answerTime, is for the answer.
const (
	answerShare = 10
	answerTime  = 200 * time.Millisecond
)

// inTime gives a call an earlier deadline, so that its work ends while the caller still waits and can learn that
// the time was too short. Everything behind the call sees only this deadline, also the components it asks.
func inTime(call callctx.Call) callctx.Call {
	if left := time.Until(call.Deadline); !call.Deadline.IsZero() && left > 0 {
		call.Deadline = call.Deadline.Add(-min(left/answerShare, answerTime))
	}
	return call
}
