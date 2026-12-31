// Derivatives: what K09 makes of originals (K09 LLD 2.1).

package knowledge

import (
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// DerivativeKind says what a derivative is.
type DerivativeKind string

// The kinds of derivatives.
const (
	// FulltextIndex are the passages of a revision in the full-text index.
	FulltextIndex DerivativeKind = "fulltext"
	// VectorIndex are the vectors of these passages.
	VectorIndex DerivativeKind = "vector"
	// KnowledgeStatement is a statement that names passages of the originals as its sources.
	KnowledgeStatement DerivativeKind = "statement"
)

// Input is a revision from which a derivative was made.
type Input struct {
	Object   wire.ID
	Revision int
}

// Ref returns the name of the revision in the evidence chain.
func (i Input) Ref() string {
	return fmt.Sprintf("%s@%d", i.Object, i.Revision)
}

// Derivative is something K09 made from originals. It names each of them, so that it becomes invalid
// with the deletion of any (I-09).
type Derivative struct {
	ID        wire.ID
	Kind      DerivativeKind
	Partition Partition
	// Generator is what made it, with its version.
	Generator string
	Inputs    []Input
	// Complete is false when not everything of the originals could be read.
	Complete bool
	Evidence wire.EvidenceRef
}

// Remains says where something of a deleted object is left.
type Remains struct {
	Partitions []Partition
	// Places are those of its sealed originals.
	Places []string
}
