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

// Seals checks the signatures of K03.
type Seals interface {
	// Verify returns ErrSignature unless K03 has signed the statement. After any other error nobody knows.
	Verify(ctx context.Context, statement []byte, signature jsontext.Value) error
}

// unsigned returns why a version does not have the signature of K03, or nil: ErrUnproven when it has none, and
// any other error when nobody knows. A signature that was valid the last time stays so while nobody can check
// it again, so a silent K18 stops no rules that are already in use. The caller has the lock.
func (h *History) unsigned(ctx context.Context, version lifecycle.Version) error {
	statement, err := version.Statement()
	if err != nil {
		return err
	}
	checked := wire.SHA256(slices.Concat(statement, []byte("\n"), version.Signature))
	err = h.seals.Verify(ctx, statement, version.Signature)
	switch {
	case err == nil:
		h.signed[version.Set] = checked
		return nil
	case errors.Is(err, ErrSignature):
		delete(h.signed, version.Set)
		return contradiction("version %d of %s: %v", version.Number, version.Set, err)
	case h.signed[version.Set] == checked:
		return nil
	default:
		return fmt.Errorf("signature of version %d of %s: %w", version.Number, version.Set, err)
	}
}
