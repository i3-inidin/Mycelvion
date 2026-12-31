// What K09 has about people (K09 LLD 3.7).

package knowledge

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Personal names something that K09 has about a person: an object that belongs to them, or a statement
// that they have written, answer for or have reviewed last.
type Personal struct {
	ID wire.ID
	// Statement is false for an object.
	Statement bool
	// Created is since when K09 has it.
	Created time.Time
}
