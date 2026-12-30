// What the kernel knows about the clock of the machine.

package unit

import (
	"syscall"
	"time"
)

// clockError returns the largest error that the clock of the machine can have. Whoever sets the clock by
// a time server tells the kernel. Without news from there the kernel lets the number grow, by one second
// in 33 minutes and up to 16 seconds.
func clockError() (largest time.Duration, known bool) {
	var state syscall.Timex // without modes the call changes nothing and needs no right
	if _, err := syscall.Adjtimex(&state); err != nil {
		return 0, false
	}
	return time.Duration(state.Maxerror) * time.Microsecond, true
}
