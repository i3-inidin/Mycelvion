// Package checkpoint makes and checks the checkpoints of the evidence chain (K13 LLD 4.1): signed notes
// that say which root the tree has at a size, in the form of C2SP tlog-checkpoint. Each one is signed
// with Ed25519 and with ML-DSA-65 and counts only with both signatures.
package checkpoint

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/mod/sumdb/note"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// ErrInvalid is wrapped by every error about a note that does not count.
var ErrInvalid = errors.New("checkpoint is not valid")

// Checkpoint is what a note says.
type Checkpoint struct {
	// Origin names the tree.
	Origin string
	Size   uint64
	Root   wire.Hash
}

// Origin returns the name of the tree of an epoch. The first epoch has the name of the installation
// alone (K13 LLD 6.1).
func Origin(installation string, epoch uint64) string {
	if epoch <= 1 {
		return "mycelvion/" + installation
	}
	return "mycelvion/" + installation + "/epoch-" + strconv.FormatUint(epoch, 10)
}

// Sign returns the note of a checkpoint with both signatures and the two keys that made them, so that
// the keys can be kept as long as the note. The published keys are those of the signer. K18 makes both
// signatures in one call, so they share one entry of its journal.
func Sign(
	ctx context.Context, signer jose.DualSigner, published jose.KeySet, of Checkpoint,
) (signed []byte, by []jose.PublicKey, err error) {
	text, err := of.text()
	if err != nil {
		return nil, nil, err
	}
	classical, postQuantum, err := signer.SigningKeys(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("choose the keys of a checkpoint: %w", err)
	}
	first, errFirst := find(published, classical, of.Origin)
	second, errSecond := find(published, postQuantum, of.Origin)
	if err := errors.Join(errFirst, errSecond); err != nil {
		return nil, nil, err
	}
	one, other, err := signer.SignBoth(ctx, jose.DualRequest{
		Classical: classical, ClassicalInput: text, PostQuantum: postQuantum, PostQuantumInput: text,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("sign a checkpoint: %w", err)
	}
	signed, err = note.Sign(&note.Note{Text: string(text)}, signature{first, one}, signature{second, other})
	if err != nil {
		return nil, nil, fmt.Errorf("write a checkpoint: %w", err)
	}
	by = []jose.PublicKey{first.key, second.key}
	if _, err := Open(signed, of.Origin, by...); err != nil {
		return nil, nil, fmt.Errorf("a checkpoint that was just signed: %w", err)
	}
	return signed, by, nil
}

// Open checks the note of a tree and returns what it says. The keys are those the reader trusts, of all
// versions; signatures by others, such as a witness, neither help nor harm.
func Open(signed []byte, origin string, keys ...jose.PublicKey) (Checkpoint, error) {
	said, _, err := read(signed, origin, keys)
	return said, err
}

// Signers checks the note of a tree like Open and returns those of the keys that have signed it. They go
// with the note to somebody who does not have the keys of the installation.
func Signers(signed []byte, origin string, keys ...jose.PublicKey) ([]jose.PublicKey, error) {
	_, by, err := read(signed, origin, keys)
	return by, err
}

// read checks a note and returns what it says and who has signed it.
func read(signed []byte, origin string, keys []jose.PublicKey) (Checkpoint, []jose.PublicKey, error) {
	known, owners := make([]note.Verifier, 0, len(keys)), map[uint32]jose.PublicKey{}
	for _, key := range keys {
		trusted, err := signatoryFor(origin, key)
		if err != nil {
			return Checkpoint{}, nil, err
		}
		known, owners[trusted.id] = append(known, trusted), key
	}
	opened, err := note.Open(signed, note.VerifierList(known...))
	if err != nil {
		return Checkpoint{}, nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	by, valid := []jose.PublicKey{}, map[jose.Algorithm]bool{}
	for _, each := range opened.Sigs {
		key := owners[each.Hash]
		by, valid[key.Algorithm] = append(by, key), true
	}
	if !valid[jose.EdDSA] || !valid[jose.MLDSA65] {
		return Checkpoint{}, nil, fmt.Errorf("%w: it needs a signature with %s and one with %s", ErrInvalid,
			jose.EdDSA, jose.MLDSA65)
	}
	said, err := parse(opened.Text)
	if err == nil && said.Origin != origin {
		err = fmt.Errorf("%w: it is about the tree %.200q", ErrInvalid, said.Origin)
	}
	return said, by, err
}

// text returns the text of the note: three lines and no extension.
func (c Checkpoint) text() ([]byte, error) {
	root, err := bytesOf(c.Root)
	if err != nil {
		return nil, fmt.Errorf("%w: root: %w", ErrInvalid, err)
	}
	if c.Origin == "" || strings.ContainsAny(c.Origin, "\r\n") {
		return nil, fmt.Errorf("%w: origin %.200q", ErrInvalid, c.Origin)
	}
	return fmt.Appendf(nil, "%s\n%d\n%s\n", c.Origin, c.Size, base64.StdEncoding.EncodeToString(root)), nil
}

// parse reads the text of a note. Every checkpoint has exactly one text, so a second way to write the
// same number or hash is refused.
func parse(text string) (Checkpoint, error) {
	lines := strings.Split(text, "\n")
	if len(lines) != 4 {
		return Checkpoint{}, fmt.Errorf("%w: %d lines", ErrInvalid, len(lines)-1)
	}
	size, errSize := strconv.ParseUint(lines[1], 10, 64)
	root, errRoot := base64.StdEncoding.DecodeString(lines[2])
	if err := errors.Join(errSize, errRoot); err != nil {
		return Checkpoint{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	said := Checkpoint{Origin: lines[0], Size: size, Root: wire.Hash("sha256:" + hex.EncodeToString(root))}
	again, err := said.text()
	if err != nil {
		return Checkpoint{}, err
	}
	if string(again) != text {
		return Checkpoint{}, fmt.Errorf("%w: its text is not in the only form there is", ErrInvalid)
	}
	return said, nil
}

// bytesOf returns the bytes of a SHA-256 hash, the only kind of hash in the trees.
func bytesOf(hash wire.Hash) ([]byte, error) {
	value, err := hash.Bytes()
	if err != nil || !strings.HasPrefix(string(hash), "sha256:") {
		return nil, fmt.Errorf("%.80q is no SHA-256 hash", hash)
	}
	return value, nil
}
