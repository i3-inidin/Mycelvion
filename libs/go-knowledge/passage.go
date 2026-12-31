// Passages: the parts of a text that K09 gives out as evidence (K09 LLD 2.1).

package knowledge

import (
	"fmt"
	"time"
	"uuid"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Partition is one generation of the indexes of an area. A question never spans areas (I-15).
type Partition struct {
	Area       wire.Area
	Generation int
	// Model is the one that all vectors of the generation come from, and Dimensions says how many numbers
	// each of them has. Model is empty as long as there are none.
	Model      string
	Dimensions int
}

// Passage is a part of the text of a revision. Its text and its path are only in the indexes; the
// metadata keep their hash.
type Passage struct {
	ID       wire.ID
	Object   wire.ID
	Revision int
	// Position is its place among the passages of the revision, from 0.
	Position int
	// Start and End are the characters of the text of the revision that it covers.
	Start int
	End   int
	// Page is 0 when the format has no pages.
	Page int
	// Path leads to it within the item, e.g. an attachment or headings. It can be empty.
	Path string
	Text string
	// Language is empty when the source does not know it.
	Language string
}

// Entry is what an index holds of a passage: the passage itself, and what people see of its item. A
// statement is a passage of its own.
type Entry struct {
	Passage   Passage
	Described Description
	// Source is the one of the item. A statement has none, but the knowledge space that it belongs to.
	Source wire.ID
	Space  string
}

// KnownPassage is what the metadata know about a passage. Its text and its path are missing in it.
type KnownPassage struct {
	Passage Passage
	// Hash is that of its text and path.
	Hash wire.Hash
	// Current says that it belongs to what searches find of its object.
	Current bool
	// Modified and MediaType are those of its revision.
	Modified  time.Time
	MediaType string
}

// Vectors are what a model makes of texts, one for each. Texts that say something similar have vectors that
// are near to each other.
type Vectors struct {
	Model string
	Each  [][]float32
}

// Question is what an index looks for: the full-text index for the words, the other one for what is near to
// the vector.
type Question struct {
	Words  string
	Vector []float32
	// Sources and Spaces say where to look: among the items of these sources and the statements of these
	// knowledge spaces. When both are nil, everything is searched.
	Sources []wire.ID
	Spaces  []string
	// Languages narrows the search; nil means all.
	Languages []string
	// Limit is the largest number of passages that come back.
	Limit int
}

// Hash returns the hash of text and path. A passage that comes back from an index with another one is
// never released.
func (p Passage) Hash() (wire.Hash, error) {
	return hash(map[string]string{"path": p.Path, "text": p.Text})
}

// Identified returns the passage with its ID. The same text at the same place of a revision always gets
// the same one, so that a citation still leads there after the indexes were built anew. The ID has the
// form of every other: it begins with the time of the object, and a hash is in the place of chance.
func (p Passage) Identified() (Passage, error) {
	made, err := uuid.Parse(string(p.Object))
	if err != nil {
		return p, fmt.Errorf("object of a passage: %w", err)
	}
	text, err := p.Hash()
	if err != nil {
		return p, err
	}
	sum, err := wire.SHA256(fmt.Appendf(nil, "%s@%d/%d-%d/%s", p.Object, p.Revision, p.Start, p.End, text)).Bytes()
	if err != nil {
		return p, err
	}
	copy(made[6:], sum)
	made[6], made[8] = made[6]&0x0f|0x70, made[8]&0x3f|0x80
	p.ID = wire.ID(made.String())
	return p, nil
}
