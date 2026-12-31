// Package proof makes the package with which a person can show what has become of their request (K17 LLD
// 3.4). It knows no database and no other component.
package proof

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

// Purpose is the purpose of K18 that signs the packages.
const Purpose = "k17.proof"

var (
	// ErrEarly is returned as long as the evidence chain has no checkpoint over every entry of a request.
	ErrEarly = errors.New("no checkpoint covers every entry of the request yet")
	// ErrAltered is returned when the evidence chain gives an entry back that K17 has not written like this.
	ErrAltered = errors.New("an entry in the evidence chain is not what K17 has written")
)

// Evidence is what the evidence chain gives back about the entries of a request.
type Evidence struct {
	// Checkpoint is the checkpoint as K13 gives it, and Keys are those that have signed it.
	Checkpoint jsontext.Value
	Keys       jose.KeySet
	// Entries are in the order of the chain. Earlier are those of an earlier epoch: K13 was restored since,
	// and the tree of the checkpoint does not have them.
	Entries []Entry
	Earlier []wire.EvidenceRef
}

// Entry is an entry as K13 gives it, with the proof of its place in the tree of the checkpoint.
type Entry struct {
	wire.EvidenceRef

	Text      jsontext.Value
	Inclusion []wire.Hash
	// Withheld says that the text does not lead to the leaf. K13 gives nobody the personal part of an entry,
	// and the leaf covers it too.
	Withheld bool
}

// Chain gives entries of K17 back with proofs that it has checked; chain.Chain does.
type Chain interface {
	// Prove returns ErrEarly as long as a checkpoint is missing.
	Prove(ctx context.Context, places []wire.EvidenceRef) (Evidence, error)
}

// Maker makes proof packages.
type Maker struct {
	Chain Chain
	// Keys signs for Purpose.
	Keys jose.DualSigner
	// Installation is part of the name of its evidence chain.
	Installation string
	// NotAsked are the components that have data of people and that no request asks.
	NotAsked []holders.Unasked
}

// Package is a finished proof package.
type Package struct {
	// Archive is the ZIP file.
	Archive []byte
	// Manifest is the hash of the file that names all others. The entry about the end of the request has it.
	Manifest wire.Hash
}

// Make makes the package of a finished request.
func (m Maker) Make(ctx context.Context, request requests.Request, now time.Time) (Package, error) {
	found, err := m.Chain.Prove(ctx, request.Entries)
	if err != nil {
		return Package{}, err
	}
	for _, each := range found.Entries {
		// Only the opening for somebody else has a personal part.
		personal := request.OnBehalf() && each.EvidenceRef == request.Evidence
		if each.Withheld && !personal {
			return Package{}, fmt.Errorf("%w: number %d", ErrAltered, each.Sequence)
		}
	}
	files, err := m.files(request, found, now)
	if err != nil {
		return Package{}, err
	}
	index, err := m.index(request.ID, files, now)
	if err != nil {
		return Package{}, err
	}
	manifest := wire.SHA256(index.text)
	signature, err := m.sign(ctx, request.ID, manifest)
	if err != nil {
		return Package{}, err
	}
	archive, err := pack(append(files, index, signature), now)
	return Package{archive, manifest}, err
}

// statement is what K17 signs. It says what it is, so that no other signature of K17 can stand for it.
type statement struct {
	Statement    string    `json:"statement"`
	Request      wire.ID   `json:"request"`
	Installation string    `json:"installation"`
	Manifest     wire.Hash `json:"manifest"`
}

// sign returns the file with both signatures over the statement about a manifest.
func (m Maker) sign(ctx context.Context, request wire.ID, manifest wire.Hash) (file, error) {
	text, err := wire.Canonical(statement{Purpose, request, m.Installation, manifest})
	if err != nil {
		return file{}, err
	}
	signed, err := jose.SignSet(ctx, m.Keys, text)
	if err != nil {
		return file{}, err
	}
	return readable("signature.json", signed)
}
