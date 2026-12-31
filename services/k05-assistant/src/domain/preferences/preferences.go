// Package preferences has what a person has told the platform about the form of answers. It is in the
// person's own memory at K12, and nothing else counts as a preference (K05 LLD 4, I-13).
package preferences

import (
	"context"
	"errors"
	"unicode/utf8"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// most is how many preferences an answer follows, longest how many characters they have together.
	most    = 20
	longest = 4000
)

// ErrFull says that the memory of a person takes no more entries until they delete some.
var ErrFull = errors.New("the personal memory is full")

// Preference is a wish in the words of the person.
type Preference struct {
	// ID is that of the entry at K12.
	ID   wire.ID
	Text string
}

// Memory is the personal memory. Somebody who has told it nothing has no preferences; an error says that
// nobody knows them.
type Memory interface {
	Preferences(ctx context.Context) ([]Preference, error)
	// Remember keeps a wish from now on and returns its entry. The same key stands for the same wish. The
	// error is ErrFull when the memory has no room for it.
	Remember(ctx context.Context, key, text string) (wire.ID, error)
}

// Fitting returns as many preferences as an answer follows, the first ones.
func Fitting(all []Preference) []Preference {
	length := 0
	for index, each := range all {
		length += utf8.RuneCountInString(each.Text)
		if index == most || length > longest {
			return all[:index]
		}
	}
	return all
}
