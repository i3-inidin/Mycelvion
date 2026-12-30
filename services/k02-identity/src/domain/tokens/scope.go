// Scopes: what a token may be used for (K02 LLD 4.1).

package tokens

import (
	"slices"
	"strings"
)

// Scope is a set of entries of the form <mode>:<resource> (ADR-0022), in alphabetical order.
type Scope []string

// NewScope returns the scope with the given entries.
func NewScope(entries ...string) Scope {
	return slices.Compact(slices.Sorted(slices.Values(entries)))
}

// ParseScope reads a scope as it is in a request or in a token.
func ParseScope(text string) Scope {
	return NewScope(strings.Fields(text)...)
}

// String returns the scope as it is in a token.
func (s Scope) String() string {
	return strings.Join(s, " ")
}

// narrow returns what a token gets when a holder asks for a scope: all that is allowed when it asks
// for nothing, and never more than that. Entries are compared as they are; an entry that is allowed
// only by the meaning of a wider one is refused.
func narrow(wanted, allowed Scope) (Scope, error) {
	if len(wanted) == 0 {
		return allowed, nil
	}
	for _, entry := range wanted {
		if !slices.Contains(allowed, entry) {
			return nil, refuse(invalidScope, WiderScope, nil)
		}
	}
	return wanted, nil
}
