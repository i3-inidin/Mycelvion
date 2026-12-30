// Package people holds the rule that no figure may show what a single person used (I-12, K16 LLD 4).
package people

import (
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Erased takes the place of a person whose data was erased: somebody was there, and nobody knows who.
const Erased wire.Pseudonym = ""

// IsBehind reports whether a principal is a person, known or erased.
func IsBehind(principal wire.Pseudonym) bool {
	return principal == Erased || principal.IsPerson()
}

// Least is how many different people have to be behind a figure before others may see it.
type Least int

// Shows reports whether others may see a figure with so many people behind it. One without any, such
// as the usage of a service, concerns nobody.
func (l Least) Shows(count int) bool {
	return count == 0 || count >= int(l)
}

// With adds a principal to the known people behind a figure. More than have to be behind it are not
// kept, and only people count.
func (l Least) With(known []string, principal wire.Pseudonym) []string {
	if !principal.IsPerson() || len(known) >= int(l) || slices.Contains(known, string(principal)) {
		return known
	}
	return append(known, string(principal))
}
