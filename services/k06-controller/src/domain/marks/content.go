// What content does to a session that reads it (K06 LLD 4 and part 2, 4).

package marks

import (
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
)

// sensitiveFrom is the lowest data class that makes a session sensitive.
const sensitiveFrom = "confidential"

// ErrClass says that content is of a data class that a step must not read, or of one that nobody knows.
var ErrClass = errors.New("the step must not read data of this class")

// Classes has the data classes of the installation in their order; catalogue.Catalogue does.
type Classes interface {
	Class(id string) (catalogue.Class, bool)
}

// Content is something that a session would read: a passage, an entry of a memory, the result of a tool.
type Content struct {
	// Outside says that somebody outside of the organisation has written it, or could have (ADR-0037).
	Outside bool
	// Class is its data class.
	Class string
}

// State is what a session has touched so far.
type State struct {
	Marks Set
	// Class is the highest data class that it has read; empty as long as it has read nothing.
	Class string
}

// Reach is how far a step can read: up to its data class, and with the marks that the profile allows.
type Reach struct {
	Profile Profile
	Classes Classes
	// Limit is the data class of the step.
	Limit string
}

// Sift returns the places of the content that the session may have, and its state after it has read that.
// Everything else has to stay out, also content of a class that nobody knows.
func (r Reach) Sift(now State, found []Content) ([]int, State) {
	kept := []int{}
	for place, each := range found {
		if after, err := r.Take(now, each); err == nil {
			kept, now = append(kept, place), after
		}
	}
	return kept, now
}

// Take returns the state after one piece of content. The error is ErrClass or a Refusal when the session must
// not have it.
func (r Reach) Take(now State, each Content) (State, error) {
	if !AtLeast(r.Classes, r.Limit, each.Class) || each.Class == "" {
		return now, ErrClass
	}
	var brought []Mark
	if each.Outside {
		brought = append(brought, Untrusted)
	}
	if AtLeast(r.Classes, each.Class, sensitiveFrom) {
		brought = append(brought, Sensitive)
	}
	marks, err := r.Profile.Add(now.Marks, brought...)
	if err != nil {
		return now, err
	}
	now.Marks = marks
	if AtLeast(r.Classes, each.Class, now.Class) {
		now.Class = each.Class
	}
	return now, nil
}

// AtLeast reports whether a data class needs at least as much protection as another one. Every class that
// is known does so against none. A class that is not known never does, and nothing does against it.
func AtLeast(classes Classes, class, other string) bool {
	upper, known := classes.Class(class)
	if !known || other == "" {
		return known
	}
	lower, known := classes.Class(other)
	return known && upper.Rank >= lower.Rank
}
