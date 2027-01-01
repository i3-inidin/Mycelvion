// Which calls a check has failed with, so that the stand can show what the containers say about them.

package checks

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
)

// blame is a fault with the call that showed it.
type blame struct {
	error
	call containers.Call
}

// Unwrap returns the fault.
func (b *blame) Unwrap() error { return b.error }

// blamed adds the call to a fault, if there is one.
func blamed(fault error, name string, call callctx.Call, began time.Time) error {
	if fault == nil {
		return nil
	}
	return &blame{fault, containers.Call{
		Name: name, Run: string(call.Run), Trace: call.Trace.ID, Began: began, Ended: time.Now(),
	}}
}

// Failed returns the calls that a check has failed with, in the order of their faults.
func Failed(err error) []containers.Call {
	if found, is := err.(*blame); is {
		return []containers.Call{found.call}
	}
	switch wrapping := err.(type) {
	case interface{ Unwrap() error }:
		return Failed(wrapping.Unwrap())
	case interface{ Unwrap() []error }:
		var all []containers.Call
		for _, each := range wrapping.Unwrap() {
			all = append(all, Failed(each)...)
		}
		return all
	}
	return nil
}
