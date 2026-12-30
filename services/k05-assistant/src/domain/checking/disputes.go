// Contradictions between sources, and which side of one counts more (K05 LLD 2.3).

package checking

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/composing"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/passages"
)

// side is the evidence on one side of a contradiction.
type side []*passages.Passage

// dispute is a contradiction between released passages.
type dispute struct {
	one, other side
	// lower is the side that counts less; nil when both count the same.
	lower side
}

// settle finds the side that counts less. A statement that replaces another one beats it; then evidence
// within its validity beats evidence past it; then the status counts. A side is as strong as its best
// evidence.
func settle(one, other side, now time.Time) dispute {
	made := dispute{one: one, other: other}
	switch forward, back := one.replaces(other), other.replaces(one); {
	case forward && !back:
		made.lower = other
	case back && !forward:
		made.lower = one
	case one.beats(other, now):
		made.lower = other
	case other.beats(one, now):
		made.lower = one
	}
	return made
}

// tied reports whether nobody can say which side is right.
func (d *dispute) tied() bool { return d.lower == nil }

// concerns reports whether one of the passages is on a side of the contradiction.
func (d *dispute) concerns(cited []*passages.Passage) bool {
	return d.one.holds(cited) || d.other.holds(cited)
}

// holds reports whether one of the passages is on this side.
func (s side) holds(cited []*passages.Passage) bool {
	return slices.ContainsFunc(cited, func(passage *passages.Passage) bool { return slices.Contains(s, passage) })
}

// replaces reports whether a statement of this side replaces one of the other side.
func (s side) replaces(other side) bool {
	for _, passage := range s {
		for _, relation := range passage.Relations {
			if relation.Kind == passages.Replaces && other.has(relation) {
				return true
			}
		}
	}
	return false
}

// has reports whether a relation leads to a statement of this side.
func (s side) has(relation passages.Relation) bool {
	return slices.ContainsFunc(s, func(passage *passages.Passage) bool { return passage.Is(relation.Statement) })
}

// beats reports whether the best evidence of this side is stronger than that of the other one.
func (s side) beats(other side, now time.Time) bool {
	valid, status := s.best(now)
	otherValid, otherStatus := other.best(now)
	if valid != otherValid {
		return valid
	}
	return status.Outranks(otherStatus)
}

// best returns the validity and the status of the strongest evidence.
func (s side) best(now time.Time) (valid bool, status answers.Status) {
	for _, passage := range s {
		current := passage.Valid(now)
		if current && !valid || current == valid && passage.Status.Outranks(status) {
			valid, status = current, passage.Status
		}
	}
	return valid, status
}

// recorded returns the contradictions between released statements that K09 knows of, in either direction.
func recorded(evidence []passages.Passage, now time.Time) []dispute {
	var found []dispute
	for index := range evidence {
		one := side{&evidence[index]}
		for next := index + 1; next < len(evidence); next++ {
			other := side{&evidence[next]}
			if one.contradicts(other) || other.contradicts(one) {
				found = append(found, settle(one, other, now))
			}
		}
	}
	return found
}

// contradicts reports whether a statement of this side contradicts one of the other side.
func (s side) contradicts(other side) bool {
	for _, passage := range s {
		for _, relation := range passage.Relations {
			if relation.Kind == passages.Contradicts && other.has(relation) {
				return true
			}
		}
	}
	return false
}

// reported returns the contradiction that the model has seen. A side of which nothing was released is an
// invention, and then there is none.
func (r *review) reported(seen *composing.Contradiction) []dispute {
	if seen == nil {
		return nil
	}
	one, _ := r.released(seen.One)
	other, _ := r.released(seen.Other)
	if len(one) == 0 || len(other) == 0 {
		return nil
	}
	return []dispute{settle(one, other, r.brief.Today)}
}
