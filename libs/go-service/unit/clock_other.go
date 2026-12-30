//go:build !linux

// Systems that only people use who develop; nobody asks them about their clock.

package unit

import "time"

// clockError returns nothing.
func clockError() (largest time.Duration, known bool) {
	return 0, false
}
