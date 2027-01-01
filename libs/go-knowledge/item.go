// Items: what K09 keeps of an item of a source (K09 LLD 2.1).

package knowledge

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Object is an item of a source as K09 keeps it.
type Object struct {
	ID     wire.ID
	Source wire.ID
	Area   wire.Area
	// Name is the ID of the item in its source. After the deletion of the object only its hash is left.
	Name      string
	Container string
	// Label is the sensitivity label of the item in its source, or empty. The data class follows from it
	// whenever somebody asks, so a change of the source or of the catalogue applies to every item at once.
	Label string
	// ExternalAuthor is nil when the connector cannot tell.
	ExternalAuthor *bool
	// Revision is the number of the current revision, Rights the version of the current rights. An item of
	// a mapped source has no rights of its own and version 0.
	Revision int
	Rights   int
	// Described is the hash of the description. The indexes hold the description as well; what does not
	// match is never released.
	Described wire.Hash
	// Confirmed is when the source last confirmed the rights of this item.
	Confirmed time.Time
	// Evidence is the entry about the last ingest that changed something.
	Evidence wire.EvidenceRef
}

// Sealing is the key purpose for everything that K09 keeps sealed.
const Sealing = "k09.data"

// Mark is what decides the data class of an object and the trust in it, also of a deleted one.
type Mark struct {
	Source wire.ID
	// Label is the sensitivity label of the item, or empty.
	Label string
	// Origin is where its present content comes from. A deleted object has lost its container.
	Origin Origin
}

// Held is an item that K09 has, as its connector compares it with the source. The JSON names are those of
// k09.ingest.v1.
type Held struct {
	Object wire.ID `json:"object"`
	// Name is the ID of the item in its source.
	Name          string `json:"external_id"`
	SourceVersion string `json:"source_version,omitzero"`
}

// Description is what people see of an item besides its text. The metadata hold it only sealed.
type Description struct {
	Title string `json:"title,omitzero"`
	Link  string `json:"link,omitzero"`
}

// Hash returns the hash of the description.
func (d Description) Hash() (wire.Hash, error) {
	return hash(d)
}

// Revision is one state of the content of an object. Its content never changes.
type Revision struct {
	Object wire.ID
	Number int
	// Content is the hash of the original.
	Content   wire.Hash
	Size      int
	MediaType string
	// Language is empty when the source does not know it.
	Language      string
	SourceVersion string
	// Modified is when the item got this content in its source.
	Modified time.Time
	// Place is where the sealed original lies in the store. Key and Wrapped are the data key of the
	// revision under the key of K18; without them nobody can open it.
	Place   string
	Key     wire.KeyRef
	Wrapped []byte
	// Description is the sealed Description.
	Description []byte
	// Evidence is the entry about its ingest.
	Evidence wire.EvidenceRef
}

// Rights say who may read an object when its source gives them (ADR-0003). They never change; other
// rights are a new version.
type Rights struct {
	Version int              `json:"-"`
	Groups  []string         `json:"groups"`
	Persons []wire.Pseudonym `json:"persons"`
	// Owner is empty when the source names none, or somebody K02 does not know.
	Owner wire.Pseudonym `json:"owner"`
	// Stale says that the source reported a change nobody has read yet. Such rights have no readers
	// (ADR-0035).
	Stale    bool             `json:"stale"`
	Evidence wire.EvidenceRef `json:"-"`
}

// NewRights returns rights without repetitions. The order in which a source names its readers does not
// make them different.
func NewRights(groups []string, persons []wire.Pseudonym, owner wire.Pseudonym) Rights {
	return Rights{Groups: distinct(groups), Persons: distinct(persons), Owner: owner}
}

// Hash returns the hash over everybody who may read, as the evidence chain keeps it.
func (r Rights) Hash() (wire.Hash, error) {
	return hash(r)
}

// distinct returns the sorted names, each once, and never nil.
func distinct[T ~string](names []T) []T {
	sorted := append([]T{}, names...)
	slices.Sort(sorted)
	return slices.Compact(sorted)
}

// hash returns the hash of the canonical JSON form of a value.
func hash(value any) (wire.Hash, error) {
	text, err := wire.Canonical(value)
	if err != nil {
		return "", err
	}
	return wire.SHA256(text), nil
}

// Reason says why an object was deleted.
type Reason string

// The reasons of a deletion.
const (
	DeletedInSource Reason = "source_deleted"
	Erasure         Reason = "erasure"
	Retention       Reason = "retention"
	Administration  Reason = "admin"
)

// Deletion is the deletion of an object. The numbers have no gaps, so whoever knows the last one knows
// that nothing before it is missing (K09 LLD 3.4).
type Deletion struct {
	Sequence int64
	Object   wire.ID
	Reason   Reason
	// Request is the one at K17; only with Erasure.
	Request wire.ID
	// Decision is the entry of K17 if the controller has chosen the object. Only the evidence chain keeps it.
	Decision wire.EvidenceRef
	Time     time.Time
	// Statements are those that name the object as a source. None of them is valid any more.
	Statements []wire.ID
	Evidence   wire.EvidenceRef
}

// Cause is why an object is deleted.
type Cause struct {
	Reason Reason
	// Request and Decision are those of a Deletion.
	Request  wire.ID
	Decision wire.EvidenceRef
}
