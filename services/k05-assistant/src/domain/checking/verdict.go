// What is left of a draft when every claim has been checked (K05 LLD 2.3 to 2.5).

package checking

import (
	"slices"

	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/passages"
)

// conclude returns the verdict. The order of its reasons is that of the LLD.
func (r *review) conclude() *Verdict {
	made := &Verdict{Dropped: map[Drop]int{}}
	left, dropped := r.supportedClaims(made)
	disputes := slices.Clone(r.seen)
	for _, each := range r.known {
		if slices.ContainsFunc(left, func(one *examined) bool { return each.concerns(one.cited) }) {
			disputes = append(disputes, each)
		}
	}
	made.name(disputes)
	if len(made.Conflicting) > 0 {
		made.Abstention, made.Differing = answers.Contradictory, nil
		return made
	}
	left = slices.DeleteFunc(left, func(one *examined) bool {
		lower := r.outranked(one)
		if lower {
			made.Dropped[Outranked]++
		}
		return lower
	})
	switch {
	case len(left) > 0 && !slices.ContainsFunc(left, r.current):
		made.Abstention = answers.Outdated
	case len(left) == 0 || dropped > len(r.claims)-dropped:
		made.Abstention = answers.Insufficient
	default:
		for _, one := range left {
			made.Claims = append(made.Claims, one.claim())
			made.Status = answers.Weaker(made.Status, one.claim().Status)
		}
	}
	return made
}

// supportedClaims returns the claims that passed the checks of their passages, and how many did not.
func (r *review) supportedClaims(made *Verdict) (left []*examined, dropped int) {
	for _, one := range r.claims {
		if one.drop == "" {
			left = append(left, one)
			continue
		}
		made.Dropped[one.drop]++
		dropped++
	}
	return left, dropped
}

// current reports whether a claim rests on evidence that is still valid, at least in part.
func (r *review) current(one *examined) bool {
	return slices.ContainsFunc(one.cited, func(passage *passages.Passage) bool { return passage.Valid(r.brief.Today) })
}

// name puts the sources of contradictions into the verdict, each once.
func (v *Verdict) name(disputes []dispute) {
	for _, each := range disputes {
		if each.tied() {
			v.Conflicting = cite(v.Conflicting, each.one, each.other)
		} else {
			v.Differing = cite(v.Differing, each.lower)
		}
	}
}

// cite adds the passages of some sides to citations.
func cite(citations []answers.Citation, sides ...side) []answers.Citation {
	for _, passage := range slices.Concat(sides...) {
		known := func(citation answers.Citation) bool { return citation.Passage == passage.ID }
		if !slices.ContainsFunc(citations, known) {
			citations = append(citations, passage.Citation())
		}
	}
	return citations
}
