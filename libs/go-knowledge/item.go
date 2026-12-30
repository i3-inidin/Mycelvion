// Items: what K09 keeps of an item of a source.

package knowledge

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Description is what people see of an item besides its text. It is kept sealed only.
type Description struct {
	Title string `json:"title,omitzero"`
	Link  string `json:"link,omitzero"`
}

// Revision is one state of the content of an object. Its content never changes.
type Revision struct {
	Object wire.ID
	Number int
	// Content is the hash of the original.
	Content   wire.Hash
	Size      int
	MediaType string
	// Language is empty when neither the source nor the extraction knows it.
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
