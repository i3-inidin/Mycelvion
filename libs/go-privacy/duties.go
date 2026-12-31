// What K17 asks of a component, and what the component can answer.

package privacy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Kind is the kind of a request (contract k17.privacy.v1).
type Kind string

// The kinds of requests.
const (
	Access        Kind = "access"
	Erasure       Kind = "erasure"
	Rectification Kind = "rectification"
	Objection     Kind = "objection"
)

// Result is what a component confirms.
type Result string

// The results of k17.privacy.v1.
const (
	resultDone        Result = "done"
	resultNothingHeld Result = "nothing_held"
	resultPartial     Result = "partial"
	resultRefused     Result = "refused_legal_hold"
)

// The most that one confirmation takes (contract k17.privacy.v1).
const (
	maxProof   = 100
	maxObjects = 500
)

// Task is a request of a person that the component has to carry out.
type Task struct {
	Request wire.ID        `json:"request"`
	Kind    Kind           `json:"kind"`
	Subject wire.Pseudonym `json:"subject"`
	Due     wire.Timestamp `json:"due"`
}

// Duty carries out one kind of request, or a step of it. What it writes in the transaction is kept
// together with its answer; what it does elsewhere can happen again after a failure. After an error the
// same step comes again. A step has 25 seconds: a duty with more to do returns GoesOn. An erasure can come
// a second time after it was done, for what the component has learned about the person since, or for what came
// back with a backup. A step that erases something and ends with LeavesOpen has a proof of it; without one K17 does
// not learn that something had come back.
type Duty func(ctx context.Context, tx pgx.Tx, task Task) (Answer, error)

// Duties has what the component does for each kind of request. All of them are there: K17 waits for an
// answer to every request.
type Duties struct {
	Access, Erasure, Rectification, Objection Duty
}

// of returns the duty for a kind of request.
func (d Duties) of(kind Kind) (Duty, error) {
	duty := map[Kind]Duty{
		Access: d.Access, Erasure: d.Erasure, Rectification: d.Rectification, Objection: d.Objection,
	}[kind]
	if duty == nil {
		return nil, fmt.Errorf("the component has no duty for %q", kind)
	}
	return duty, nil
}

// Proof is what a component can prove of a step: its entries in the evidence chain, and certificates
// of K18 for keys that it had destroyed.
type Proof struct {
	Evidence     []wire.EvidenceRef
	Certificates []wire.ID
}

// Answer is the end of a duty or of a step. The functions below make one.
type Answer struct {
	said confirmation
	// handsOver says that K17 gets the data from the export of the component.
	handsOver bool
	// goesOn says that there is more to do from then on.
	goesOn bool
	then   time.Time
}

// Done says that the request is carried out completely. For access it is HandsOver instead.
func Done(proof Proof) Answer {
	return Answer{said: confirmation{Result: resultDone, Evidence: proof.Evidence, Certificates: proof.Certificates}}
}

// NothingHeld says that the component has nothing about the person. After the first step of an erasure
// it means that nothing is left, so the request is done.
func NothingHeld() Answer {
	return Answer{said: confirmation{Result: resultNothingHeld}}
}

// HandsOver says that the component has data of a person who asks for access. K17 gets it with the
// operation that the registry of the holders names, at the earliest after this answer.
func HandsOver() Answer {
	return Answer{said: confirmation{Result: resultDone}, handsOver: true}
}

// LeavesOpen says that the controller has to decide about the rest: about the objects, if there are
// some, otherwise about what the note says. The note is a fixed text of the component without content
// or names.
func LeavesOpen(note string, proof Proof, objects ...wire.ID) Answer {
	return Answer{said: confirmation{
		Result: resultPartial, Note: note, Objects: objects,
		Evidence: proof.Evidence, Certificates: proof.Certificates,
	}}
}

// Noting adds a note to an answer for the data protection officer and the person: what the component leaves
// out and why, in fixed words. LeavesOpen has one of its own.
func (a Answer) Noting(note string) Answer {
	a.said.Note = note
	return a
}

// GoesOn says that there is more to do. The duty is called again at that time, at once when it has
// passed, and earlier when K17 asks a second time.
func GoesOn(then time.Time, proof Proof) Answer {
	return Answer{
		said: confirmation{Evidence: proof.Evidence, Certificates: proof.Certificates}, goesOn: true, then: then,
	}
}

// confirmation is what K17 learns (Confirmation in k17.privacy.v1). It is empty before the first step.
type confirmation struct {
	Result Result `json:"result,omitzero"`
	// Round is the number of the asking; it is only set for K17.
	Round        int                `json:"round,omitzero"`
	Export       string             `json:"export_ref,omitzero"`
	Evidence     []wire.EvidenceRef `json:"evidence,omitempty"`
	Certificates []wire.ID          `json:"destruction_certificates,omitempty"`
	Objects      []wire.ID          `json:"objects,omitempty"`
	Note         string             `json:"note,omitzero"`
	// Repeated is when the component has learned that it has to erase again; it is only set for K17.
	Repeated wire.Timestamp `json:"repeated,omitzero"`
}

// with returns the confirmation of all steps so far together with the next one, or what is wrong with
// the answer of the component. A proof that it names again counts once.
func (c confirmation) with(kind Kind, begun bool, answer Answer) (confirmation, error) {
	next := answer.said
	next.Evidence = together(c.Evidence, next.Evidence)
	next.Certificates = together(c.Certificates, next.Certificates)
	if begun && kind == Erasure && next.Result == resultNothingHeld {
		next.Result = resultDone
	}
	if len(next.Evidence) > maxProof || len(next.Certificates) > maxProof || len(next.Objects) > maxObjects {
		return next, fmt.Errorf("a confirmation has at most %d proofs of a kind and %d objects", maxProof, maxObjects)
	}
	return next, answer.fault(kind)
}

// together returns the proofs of before with those that are new.
func together[T comparable](before, now []T) []T {
	all := slices.Clone(before)
	for _, each := range now {
		if !slices.Contains(all, each) {
			all = append(all, each)
		}
	}
	return all
}

// fault says why K17 cannot use the answer to a kind of request.
func (a Answer) fault(kind Kind) error {
	switch said := a.said; {
	case said.Result == "" && !a.goesOn:
		return errors.New("the duty gave no answer")
	case a.handsOver && kind != Access:
		return errors.New("data is only handed over for access")
	case said.Result == resultDone && kind == Access && !a.handsOver:
		return errors.New("access is done when the data can be handed over")
	case said.Result == resultPartial && said.Note == "" && len(said.Objects) == 0:
		return errors.New("nobody can decide about a part without a note or objects")
	}
	return nil
}
