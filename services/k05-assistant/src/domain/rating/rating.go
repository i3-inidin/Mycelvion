// Package rating has what people think of the answers they have got (K05 LLD 4).
package rating

import "github.com/i3-inidin/Mycelvion/libs/go-wire"

// Rating is what a person thinks of an answer.
type Rating struct {
	Answer wire.ID
	// Class is helpful, wrong, incomplete or outdated.
	Class string
	// Correction is what would have been right, in the words of the person; empty when they do not say.
	Correction string
}

// Rated is the answer as K12 knows it.
type Rated struct {
	// Run is the run in which the answer was given.
	Run wire.ID
	// Preferences are the entries of the personal memory that the answer has followed.
	Preferences []wire.ID
}
