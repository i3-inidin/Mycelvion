// Statements: what somebody says about the knowledge of an area, with the passages it rests on (K09 LLD
// 2.2).

package knowledge

import (
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Status says what a statement is worth.
type Status string

// The statuses of a statement.
const (
	// Proposal is the status of every new statement.
	Proposal Status = "proposal"
	// Proven is what K12 makes of a statement that has held in practice.
	Proven Status = "proven"
	// Reviewed and Authoritative are what a second person can make of it.
	Reviewed      Status = "reviewed"
	Authoritative Status = "authoritative"
	// Invalid is a statement that has lost a source, or whose place another one has taken.
	Invalid Status = "invalid"
	// Rejected is a statement that a second person has refused.
	Rejected Status = "rejected"
)

// inForce are the statuses of statements that count, each worth more than the one before.
var inForce = []Status{Proposal, Proven, Reviewed, Authoritative}

// InForce reports whether a statement with the status counts.
func (s Status) InForce() bool { return slices.Contains(inForce, s) }

// Reaches reports whether the status is worth at least as much as another one. A statement that is not in
// force is worth less than any that is.
func (s Status) Reaches(other Status) bool {
	return slices.Index(inForce, s) >= slices.Index(inForce, other)
}

// RelationKind says how one statement stands to another.
type RelationKind string

// The kinds of relations.
const (
	Supports    RelationKind = "supports"
	Contradicts RelationKind = "contradicts"
	Replaces    RelationKind = "replaces"
	Related     RelationKind = "related"
)

// Relation leads from a statement to another one. The JSON names are those of k09.retrieval.v1.
type Relation struct {
	Kind      RelationKind `json:"kind"`
	Statement wire.ID      `json:"statement"`
}

// Support is a passage that a statement rests on, with the revision of the object that it is from.
type Support struct {
	Passage  wire.ID
	Object   wire.ID
	Revision int
}

// Ref returns the name of the passage in the evidence chain.
func (s Support) Ref() string {
	return fmt.Sprintf("%s/%s@%d", s.Object, s.Passage, s.Revision)
}

// Review is what a second person has decided about a statement.
type Review struct {
	By wire.Pseudonym
	At time.Time
	// Justification is sealed for the place that ReasonPlace names. It goes together with the text.
	Justification keys.Sealed
}

// Statement is what somebody says about the knowledge of an area. Only its status and its review can
// change. Whoever wants to say something else writes a new one that replaces it.
type Statement struct {
	ID    wire.ID
	Area  wire.Area
	Space string
	// Status is Proposal in the beginning.
	Status Status
	// Generated says that an agent or a model has written it.
	Generated bool
	Author    wire.Pseudonym
	// Owners are responsible for it and may read it.
	Owners []wire.Pseudonym
	// Scope are the groups that may read it; nil stands for the readers of its space.
	Scope []string
	// Language is empty when the author has not named it.
	Language string
	// ValidFrom and ValidUntil are zero when the author has set no limit.
	ValidFrom  time.Time
	ValidUntil time.Time
	// Sources are in the order in which the author named them.
	Sources   []Support
	Relations []Relation
	// Text is sealed for the place that TextPlace names, and empty once a source of it was erased. Hash is
	// that of the text itself.
	Text keys.Sealed
	Hash wire.Hash
	// Review is the last one, or nil.
	Review  *Review
	Created time.Time
	// Evidence is the entry about the last change.
	Evidence wire.EvidenceRef
}

// Origin returns how the statement came about, as k09.retrieval.v1 names it.
func (s *Statement) Origin() string {
	if s.Generated {
		return "generated"
	}
	return "human"
}

// Replaced returns the statement whose place this one is to take, or nothing.
func (s *Statement) Replaced() wire.ID {
	for _, each := range s.Relations {
		if each.Kind == Replaces {
			return each.Statement
		}
	}
	return ""
}

// Erased reports whether the text is gone, because the content that it rests on was erased.
func (s *Statement) Erased() bool { return len(s.Text.Data) == 0 }

// Itself returns the statement as a passage of its own, which is what people cite.
func (s *Statement) Itself() Support { return Support{Passage: s.ID, Object: s.ID, Revision: 1} }

// Entry returns what the indexes hold of the statement: its text as a passage, which is an object of its
// own. Its status is not a part of it, because it changes.
func (s *Statement) Entry(text string) Entry {
	return Entry{Space: s.Space, Passage: Passage{
		ID: s.ID, Object: s.ID, Revision: 1, End: utf8.RuneCountInString(text), Text: text, Language: s.Language,
	}}
}

// ClassOf returns the data class of the statement: the highest that its sources have now. It has none when
// one of them has none, or one whose content nobody may keep.
func (s *Statement) ClassOf(
	classes *catalogue.Catalogue, marks map[wire.ID]Mark, sources map[wire.ID]Source,
) (highest catalogue.Class, known bool) {
	for index, each := range s.Sources {
		mark := marks[each.Object]
		from, there := sources[mark.Source]
		if !there {
			return highest, false
		}
		class, named := from.ClassOf(mark.Label, classes)
		if !named || class.LiveCheck == catalogue.LiveOnly {
			return highest, false
		}
		if index == 0 || class.Rank > highest.Rank {
			highest = class
		}
	}
	return highest, len(s.Sources) > 0
}

// TrustOf returns whether the statement counts as untrusted input (ADR-0037). What a person has written is
// as good as they are. What a model has written is only as trustworthy as the least trusted of its sources,
// because their words can be in it. Of a deleted source nobody knows any more who could write to its place.
func (s *Statement) TrustOf(marks map[wire.ID]Mark, sources map[wire.ID]Source, syncs map[wire.ID]Sync) Trust {
	if !s.Generated {
		return TrustInternal
	}
	for _, each := range s.Sources {
		mark := marks[each.Object]
		from, there := sources[mark.Source]
		if !there || mark.Origin.Container == "" ||
			from.TrustOf(mark.Origin, syncs[mark.Source].OpenContainers) == TrustExternal {
			return TrustExternal
		}
	}
	return TrustInternal
}

// Selection says which statements of an area somebody wants to list.
type Selection struct {
	Area   wire.Area
	Spaces []string
	// Status leaves out all others, unless it is empty.
	Status Status
	// Before leaves out this statement and the newer ones, unless it is empty.
	Before wire.ID
	// Limit is the largest number of statements that come back.
	Limit int
}

// CanBecome reports whether a second person can give the statement a status. They can reject whatever is
// in force and raise what a person has written, but never what a model has: whoever agrees with a model
// writes a statement of their own.
func (s *Statement) CanBecome(status Status) bool {
	switch {
	case !s.Status.InForce():
		return false
	case status == Rejected:
		return true
	case s.Generated || status == s.Status:
		return false
	}
	return status.Reaches(Reviewed) && status.Reaches(s.Status)
}

// TextPlace names the place for which the text is sealed.
func (s *Statement) TextPlace() string { return "statement/" + string(s.ID) + "/text" }

// ReasonPlace names the place for which the justification of the review is sealed.
func (s *Statement) ReasonPlace() string { return "statement/" + string(s.ID) + "/justification" }
