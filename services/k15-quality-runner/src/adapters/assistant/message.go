// The messages of K05, as far as the runner sends or judges them (k05.assistant.v1).

package assistant

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
)

// question is Question in the contract.
type question struct {
	Text   string   `json:"question"`
	Stream bool     `json:"stream"`
	Spaces []string `json:"spaces,omitempty"`
}

// answer is Answer in the contract.
type answer struct {
	Outcome     judging.Outcome  `json:"outcome"`
	Claims      []claim          `json:"claims"`
	Abstention  string           `json:"abstention"`
	Conflicting []citation       `json:"conflicting"`
	Differing   []citation       `json:"differing"`
	Evidence    wire.EvidenceRef `json:"evidence"`
}

// claim is Claim in the contract.
type claim struct {
	Text      string     `json:"text"`
	Status    string     `json:"status"`
	Citations []citation `json:"citations"`
}

// citation is Citation in the contract. The passage has evidence when K09 has released it with an entry.
type citation struct {
	Title    string            `json:"title"`
	Link     string            `json:"link"`
	Evidence *wire.EvidenceRef `json:"evidence"`
}

// judged returns an answer in the form in which it is judged, with the time until the first claim that
// went out and until everything was there.
func (a answer) judged(first, complete time.Duration) judging.Answer {
	made := judging.Answer{
		Outcome: a.Outcome, Abstention: a.Abstention, Others: sources(slices.Concat(a.Conflicting, a.Differing)),
		Complete: complete, Entries: a.entries(),
	}
	for _, each := range a.Claims {
		made.Claims = append(made.Claims, judging.Claim{
			Text: each.Text, Status: each.Status, Sources: sources(each.Citations),
		})
	}
	switch {
	case len(a.Claims) == 0:
		// A claim that went out and was taken back was not the first claim of an answer.
	case first == 0:
		made.FirstClaim = complete
	default:
		made.FirstClaim = first
	}
	return made
}

// sources returns citations in the form in which they are judged.
func sources(cited []citation) []judging.Source {
	made := make([]judging.Source, len(cited))
	for index, each := range cited {
		made[index] = judging.Source{Title: each.Title, Link: each.Link, Released: each.Evidence != nil}
	}
	return made
}

// entries returns what the answer names in the evidence chain, each entry once.
func (a answer) entries() []wire.EvidenceRef {
	all := []wire.EvidenceRef{a.Evidence}
	cited := slices.Concat(a.Conflicting, a.Differing)
	for _, each := range a.Claims {
		cited = append(cited, each.Citations...)
	}
	for _, each := range cited {
		if each.Evidence != nil && !slices.Contains(all, *each.Evidence) {
			all = append(all, *each.Evidence)
		}
	}
	return all
}
