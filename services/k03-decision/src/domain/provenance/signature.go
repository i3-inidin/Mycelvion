// The signature with which K03 has put a version into force. Whoever can write into the database can also
// change or remove it, so a version without a valid one is as doubtful as one that the chain does not know.

package provenance

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
)

// ErrSignature means that K03 has not signed the statement, or that its key does not count any more.
var ErrSignature = errors.New("no valid signature of K03")

// Verify returns ErrSignature unless K03 has signed the statement. After any other error nobody knows.
type Verify func(statement []byte, signature jsontext.Value) error

// Seals checks the signatures of K03.
type Seals interface {
	// Check returns what checks the signatures of versions that somebody has already read. However many these
	// are, it waits for the keys of K03 only as long as for one of them.
	Check(ctx context.Context) Verify
}

// seal is what a check has found out about the signature of a version.
type seal struct {
	// checked is the hash of the statement and the signature.
	checked wire.Hash
	err     error
}

// check checks the signatures of versions. K18 can take long to answer, so nobody has the lock meanwhile.
func (h *History) check(ctx context.Context, versions []lifecycle.Version) []seal {
	verify, found := h.seals.Check(ctx), make([]seal, len(versions))
	for index, version := range versions {
		statement, err := version.Statement()
		if err == nil {
			err = verify(statement, version.Signature)
		}
		checked := wire.SHA256(slices.Concat(statement, []byte("\n"), version.Signature))
		found[index] = seal{checked: checked, err: err}
	}
	return found
}

// unsigned returns why a version does not have the signature of K03, or nil: ErrUnproven when it has none, and
// any other error when nobody knows. A signature that was valid the last time stays so while nobody can check
// it again, so a silent K18 stops no rules that are already in use. The caller has the lock.
func (h *History) unsigned(version lifecycle.Version, found seal) error {
	switch {
	case found.err == nil:
		h.signed[version.Set] = found.checked
		return nil
	case errors.Is(found.err, ErrSignature):
		delete(h.signed, version.Set)
		return contradiction("version %d of %s: %v", version.Number, version.Set, found.err)
	case h.signed[version.Set] == found.checked:
		return nil
	default:
		return fmt.Errorf("signature of version %d of %s: %w", version.Number, version.Set, found.err)
	}
}
