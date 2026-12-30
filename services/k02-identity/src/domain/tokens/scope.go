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

// Narrow returns what somebody gets who asks for a part of the scope: all of it when they ask for
// nothing, and nothing when they ask for more than it. Entries are compared as they are; an entry that
// is allowed only by the meaning of a wider one is not in the scope.
func (s Scope) Narrow(wanted Scope) (Scope, bool) {
	if len(wanted) == 0 {
		return s, true
	}
	for _, entry := range wanted {
		if !slices.Contains(s, entry) {
			return nil, false
		}
	}
	return wanted, true
}

// narrow returns what a token gets when its holder asks for a scope.
func narrow(wanted, allowed Scope) (Scope, error) {
	scope, within := allowed.Narrow(wanted)
	if !within {
		return nil, refuse(invalidScope, WiderScope, nil)
	}
	return scope, nil
}
