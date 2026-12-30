// Package timestamp asks time-stamping authorities for time stamps and checks them (RFC 3161, with the
// certificate of the signer as in RFC 5816). A time stamp proves that a text existed at a time, to
// everybody who trusts the authority. Here is only what the messages look like and what they have to say;
// hashes, signatures and chains of certificates are checked by the standard library.
package timestamp

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/internal/form"
)

// How questions and answers travel over HTTP (RFC 3161, 3.4).
const (
	QuestionType = "application/timestamp-query"
	AnswerType   = "application/timestamp-reply"
	// MaxAnswer is a length that no answer reaches; one with a chain of certificates has about 8 KB.
	MaxAnswer = 64 << 10
)

var (
	// ErrInvalid is wrapped by every error that says that something is no time stamp of the text by an
	// authority the reader trusts.
	ErrInvalid = errors.New("no valid time stamp")
	// ErrRefused is wrapped by the error that says that the authority gave none, and why.
	ErrRefused = errors.New("the authority gave no time stamp")
)

// Stamp is a time stamp that was checked.
type Stamp struct {
	// Token is what the authority signed, as it came.
	Token []byte
	// Time is the one at which the text existed, by the clock of the authority.
	Time time.Time
	// Signer is the certificate of the authority.
	Signer *x509.Certificate
}

// Query asks for a time stamp over one text.
type Query struct {
	text  []byte
	nonce *big.Int
}

// NewQuery returns a query for a text.
func NewQuery(text []byte) (*Query, error) {
	nonce, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 63))
	if err != nil {
		return nil, fmt.Errorf("a number for the question: %w", err)
	}
	return &Query{text, nonce}, nil
}

// Question returns what has to be sent to an authority. Of the text it has only the hash.
func (q *Query) Question() ([]byte, error) {
	encoded, err := asn1.Marshal(form.Question{
		Version: 1, Nonce: q.nonce, Certificates: true,
		Imprint: form.Imprint{
			Algorithm: pkix.AlgorithmIdentifier{Algorithm: form.SHA256, Parameters: asn1.NullRawValue},
			Hash:      sum(crypto.SHA256, q.text),
		},
	})
	if err != nil {
		return nil, fmt.Errorf("write the question: %w", err)
	}
	return encoded, nil
}

// Read returns the time stamp in an answer. One that answers another question does not count, even if it
// is about the same text: it may be older than the question.
func (q *Query) Read(answer []byte, trusted *Authorities) (Stamp, error) {
	var read form.Answer
	if err := form.Decode(answer, &read, ""); err != nil {
		return Stamp{}, fmt.Errorf("%w: answer: %w", ErrInvalid, err)
	}
	const granted, grantedWithChanges = 0, 1
	if status := read.Status; status.Code != granted && status.Code != grantedWithChanges {
		return Stamp{}, fmt.Errorf("%w: status %d, reasons %x, %.300q",
			ErrRefused, status.Code, status.Reason.Bytes, status.Text)
	}
	stamp, said, err := open(read.Token.FullBytes, q.text, trusted)
	if err != nil {
		return Stamp{}, err
	}
	if said.Nonce == nil || said.Nonce.Cmp(q.nonce) != 0 {
		return Stamp{}, fmt.Errorf("%w: it answers another question", ErrInvalid)
	}
	return stamp, nil
}

// Open checks a time stamp over a text that somebody has kept.
func Open(token, text []byte, trusted *Authorities) (Stamp, error) {
	stamp, _, err := open(token, text, trusted)
	return stamp, err
}

// open checks a time stamp and also returns its statement.
func open(token, text []byte, trusted *Authorities) (Stamp, *form.Statement, error) {
	said, signer, others, err := unpack(token)
	if err == nil {
		err = about(said, text)
	}
	if err == nil {
		err = trusted.vouch(signer, others, said.Time)
	}
	if err != nil {
		return Stamp{}, nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return Stamp{Token: token, Time: said.Time.UTC(), Signer: signer}, said, nil
}

// about checks that a statement is one about a text, and that it has nothing that nobody here understands.
func about(said *form.Statement, text []byte) error {
	if said.Version != 1 {
		return fmt.Errorf("the statement has the unknown version %d", said.Version)
	}
	for _, extension := range said.Extensions {
		if extension.Critical {
			return fmt.Errorf("the statement must not be read without knowing its extension %s", extension.Id)
		}
	}
	hash, known := hashes[said.Imprint.Algorithm.Algorithm.String()]
	if !known || !bytes.Equal(said.Imprint.Hash, sum(hash, text)) {
		return errors.New("it is about another text")
	}
	return nil
}
