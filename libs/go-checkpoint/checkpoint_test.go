package checkpoint_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/mod/sumdb/note"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const origin = "mycelvion/example"

// tree is what the notes in these tests say.
var tree = checkpoint.Checkpoint{Origin: origin, Size: 20852163, Root: wire.SHA256([]byte("root"))}

func TestASignedCheckpointSaysWhatWasSigned(t *testing.T) {
	signer := checkpointtest.New(t, "1")
	signed, by, err := checkpoint.Sign(t.Context(), signer, checkpointtest.Publish(t, signer.Keys...), tree)
	if err != nil || len(by) != 2 || by[0].KeyID != signer.Keys[0].KeyID || by[1].KeyID != signer.Keys[1].KeyID {
		t.Fatalf("signed by %+v, %v", by, err)
	}
	if read, err := checkpoint.Open(signed, origin, by...); err != nil || read != tree {
		t.Errorf("read %+v, %v", read, err)
	}
}

func TestOldKeysOpenOldNotes(t *testing.T) {
	old, current := checkpointtest.New(t, "1"), checkpointtest.New(t, "2")
	keys := slices.Concat(current.Keys, old.Keys)
	for _, signer := range []*checkpointtest.Signer{old, current} {
		read, by, err := checkpoint.OpenBy(signer.Note(t, tree), origin, keys...)
		if err != nil || read != tree {
			t.Fatalf("read %+v, %v", read, err)
		}
		if len(by) != 2 || by[0].KeyID != signer.Keys[0].KeyID || by[1].KeyID != signer.Keys[1].KeyID {
			t.Errorf("signed by %+v", by)
		}
	}
	_, err := checkpoint.Open(old.Note(t, tree), origin, current.Keys...)
	if !errors.Is(err, checkpoint.ErrInvalid) || !errors.Is(err, jose.ErrUnknownKey) {
		t.Errorf("without the old keys: %v", err)
	}
}

func TestANoteByANewKeyIsReadWithNewKeys(t *testing.T) {
	old, current := checkpointtest.New(t, "1"), checkpointtest.New(t, "2")
	before, after := checkpointtest.Publish(t, old.Keys...), checkpointtest.Publish(t, current.Keys...)
	renewed := func(ctx context.Context, check func(jose.KeySet) error) error {
		if err := before.Check(ctx, check); !errors.Is(err, jose.ErrUnknownKey) {
			return err
		}
		return after.Check(ctx, check)
	}
	read, by, err := checkpoint.OpenWith(t.Context(), renewed, current.Note(t, tree), origin)
	if err != nil || read != tree || len(by) != 2 {
		t.Errorf("read %+v, signed by %+v, %v", read, by, err)
	}
	silent := func(context.Context, func(jose.KeySet) error) error { return jose.ErrNoKeys }
	_, _, err = checkpoint.OpenWith(t.Context(), silent, current.Note(t, tree), origin)
	if !errors.Is(err, jose.ErrNoKeys) || errors.Is(err, checkpoint.ErrInvalid) {
		t.Errorf("without an answer about the keys: %v", err)
	}
	// Another tree is no question of keys, and neither is a note without a signature.
	_, err = checkpoint.Open(current.Note(t, tree), "mycelvion/other", current.Keys...)
	if !errors.Is(err, checkpoint.ErrInvalid) || errors.Is(err, jose.ErrUnknownKey) {
		t.Errorf("the note of another tree: %v", err)
	}
}

// material returns a public key as its standard writes it.
func material(t *testing.T, key jose.PublicKey) []byte {
	t.Helper()
	encoded, err := json.Marshal(key)
	if err != nil {
		t.Fatal(err)
	}
	var form map[string]string
	if err := json.Unmarshal(encoded, &form); err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(form["x"] + form["pub"])
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

// Whoever knows C2SP notes can read ours, and the identifier of the second key follows the same rule.
func TestTheFormIsThatOfC2SP(t *testing.T) {
	signer := checkpointtest.New(t, "1")
	edwards, postQuantum := material(t, signer.Keys[0]), material(t, signer.Keys[1])
	encoded, err := note.NewEd25519VerifierKey(origin, ed25519.PublicKey(edwards))
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := note.NewVerifier(encoded)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := note.Open(signer.Note(t, tree), note.VerifierList(foreign))
	if err != nil {
		t.Fatal(err)
	}
	if opened.Text != "mycelvion/example\n20852163\n"+rootOf("root")+"\n" {
		t.Errorf("text %q", opened.Text)
	}
	if len(opened.Sigs) != 1 || len(opened.UnverifiedSigs) != 1 || opened.UnverifiedSigs[0].Name != origin {
		t.Fatalf("signatures %+v and %+v", opened.Sigs, opened.UnverifiedSigs)
	}
	line, err := base64.StdEncoding.DecodeString(opened.UnverifiedSigs[0].Base64)
	if err != nil {
		t.Fatal(err)
	}
	identifier := sha256.Sum256(slices.Concat(
		[]byte(origin+"\n\xffgithub.com/i3-inidin/Mycelvion/ml-dsa-65"), postQuantum))
	if string(line[:4]) != string(identifier[:4]) {
		t.Errorf("identifier %x, expected %x", line[:4], identifier[:4])
	}
	if err := signer.Keys[1].Verify([]byte(opened.Text), line[4:]); err != nil {
		t.Errorf("second signature: %v", err)
	}
}

func TestWhatWasChangedIsNotACheckpoint(t *testing.T) {
	signer, other := checkpointtest.New(t, "1"), checkpointtest.New(t, "1")
	signed := string(signer.Note(t, tree))
	text, signatures, _ := strings.Cut(signed, "\n\n")
	lines := strings.SplitAfter(signatures, "\n")
	elsewhere := tree
	elsewhere.Origin = checkpoint.Origin("example", 2)
	for name, changed := range map[string]string{
		"nothing":                     "",
		"no signature":                text + "\n",
		"another size":                strings.Replace(signed, "20852163", "20852162", 1),
		"another root":                strings.Replace(signed, rootOf("root"), rootOf("another"), 1),
		"another tree":                string(signer.Note(t, elsewhere)),
		"only the classical half":     text + "\n\n" + lines[0],
		"only the post-quantum half":  text + "\n\n" + lines[1],
		"the same half twice":         text + "\n\n" + lines[0] + lines[0],
		"signatures of somebody else": string(other.Note(t, tree)),
		"a line more":                 strings.Replace(signed, "\n\n", "\nmore\n\n", 1),
	} {
		read, err := checkpoint.Open([]byte(changed), origin, signer.Keys...)
		if !errors.Is(err, checkpoint.ErrInvalid) {
			t.Errorf("%s: %+v, %v", name, read, err)
		}
	}
	if _, err := checkpoint.Open([]byte(signed), origin); !errors.Is(err, checkpoint.ErrInvalid) {
		t.Errorf("without keys: %v", err)
	}
}

// rootOf returns a root as notes write it.
func rootOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// Even with both signatures a text counts only in the one form it can have.
func TestATextHasOneForm(t *testing.T) {
	signer := checkpointtest.New(t, "1")
	root := rootOf("root")
	for name, text := range map[string]string{
		"zeros before the size": origin + "\n007\n" + root + "\n",
		"a short root":          origin + "\n7\nAAAA\n",
		"no root":               origin + "\n7\n",
		"no size":               origin + "\n-\n" + root + "\n",
		"an extension":          origin + "\n7\n" + root + "\nmore\n",
	} {
		one, other, err := signer.SignBoth(t.Context(), jose.DualRequest{
			ClassicalInput: []byte(text), PostQuantumInput: []byte(text),
		})
		if err != nil {
			t.Fatal(err)
		}
		signed, err := note.Sign(&note.Note{Text: text}, made(t, signer, 0, one), made(t, signer, 1, other))
		if err != nil {
			t.Fatal(err)
		}
		if read, err := checkpoint.Open(signed, origin, signer.Keys...); !errors.Is(err, checkpoint.ErrInvalid) {
			t.Errorf("%s: %+v, %v", name, read, err)
		}
	}
}

// line is a signature with the name and identifier of one of our keys.
type line struct {
	id    uint32
	value []byte
}

func (l line) Name() string                { return origin }
func (l line) KeyHash() uint32             { return l.id }
func (l line) Sign([]byte) ([]byte, error) { return l.value, nil }

// made returns a signature as the line of a note. It takes the identifier from a note that is valid.
func made(t *testing.T, signer *checkpointtest.Signer, index int, value []byte) line {
	t.Helper()
	_, err := note.Open(signer.Note(t, tree), nil)
	unverified, isUnverified := errors.AsType[*note.UnverifiedNoteError](err)
	if !isUnverified {
		t.Fatal(err)
	}
	return line{unverified.Note.UnverifiedSigs[index].Hash, value}
}

func TestWhatCannotBeACheckpointIsNotSigned(t *testing.T) {
	signer := checkpointtest.New(t, "1")
	published := checkpointtest.Publish(t, signer.Keys...)
	for name, of := range map[string]checkpoint.Checkpoint{
		"no origin":            {Size: 1, Root: tree.Root},
		"an origin of 2 words": {Origin: "mycelvion/an example", Size: 1, Root: tree.Root},
		"an origin of 2 lines": {Origin: "mycelvion/example\n7", Size: 1, Root: tree.Root},
		"no root":              {Origin: origin, Size: 1},
		"another kind of hash": {Origin: origin, Size: 1, Root: wire.Hash("sha3-256:" + strings.Repeat("0", 64))},
	} {
		if signed, _, err := checkpoint.Sign(t.Context(), signer, published, of); err == nil {
			t.Errorf("%s: %s", name, signed)
		}
	}
}

func TestOnlyTheTwoAgreedAlgorithmsSign(t *testing.T) {
	signer := checkpointtest.New(t, "1")
	curve, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer.Keys[0] = checkpointtest.Describe(t, signer.Keys[0].KeyID, curve.Public())
	for name, keys := range map[string]jose.KeySet{
		"ES256":                       checkpointtest.Publish(t, signer.Keys...),
		"a key that is not published": checkpointtest.Publish(t, signer.Keys[1]),
	} {
		if _, _, err := checkpoint.Sign(t.Context(), signer, keys, tree); !errors.Is(err, jose.ErrKey) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// replaced is a signer whose keys are locked while somebody signs with them.
type replaced struct {
	*checkpointtest.Signer

	asked int
}

func (r *replaced) SignBoth(context.Context, jose.DualRequest) (classical, postQuantum []byte, err error) {
	r.asked++
	return nil, nil, jose.ErrKeyReplaced
}

// The caller has to look again at what the checkpoint follows, so nothing here signs with other keys than it knows.
func TestAReplacedKeyEndsTheSigning(t *testing.T) {
	old, current := checkpointtest.New(t, "1"), checkpointtest.New(t, "2")
	for name, published := range map[string][]jose.PublicKey{
		"both keys are new":       old.Keys,
		"the classical one":       {old.Keys[0], current.Keys[1]},
		"the post-quantum one":    {current.Keys[0], old.Keys[1]},
		"nobody has read the set": nil,
	} {
		signed, _, err := checkpoint.Sign(t.Context(), current, checkpointtest.Publish(t, published...), tree)
		if signed != nil || !errors.Is(err, jose.ErrKeyReplaced) {
			t.Errorf("%s: %q, %v", name, signed, err)
		}
	}
	during := &replaced{Signer: old}
	signed, _, err := checkpoint.Sign(t.Context(), during, checkpointtest.Publish(t, old.Keys...), tree)
	if signed != nil || !errors.Is(err, jose.ErrKeyReplaced) || during.asked != 1 {
		t.Errorf("between choosing and signing: %q after %d questions, %v", signed, during.asked, err)
	}
}

// broken signs something else than it was asked for.
type broken struct{ *checkpointtest.Signer }

func (b broken) SignBoth(ctx context.Context, request jose.DualRequest) (classical, postQuantum []byte, err error) {
	request.PostQuantumInput = []byte("something else")
	return b.Signer.SignBoth(ctx, request)
}

func TestAWrongSignatureIsFoundAtOnce(t *testing.T) {
	signer := checkpointtest.New(t, "1")
	published := checkpointtest.Publish(t, signer.Keys...)
	if _, _, err := checkpoint.Sign(t.Context(), broken{signer}, published, tree); err == nil {
		t.Error("a note with a wrong signature")
	}
}

func TestEveryEpochHasItsOwnTree(t *testing.T) {
	for epoch, name := range map[uint64]string{1: "mycelvion/example", 2: "mycelvion/example/epoch-2"} {
		if made := checkpoint.Origin("example", epoch); made != name {
			t.Errorf("epoch %d: %s", epoch, made)
		}
	}
}
