// Package timestamptest plays a time-stamping authority in tests, with keys and certificates that exist
// only there. It answers what a real one answers, except for what a test changes.
package timestamptest

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/internal/form"
)

// forTimeStamps is the purpose of a key in ExtendedKeyUsage, and policy the one under which this authority
// says it works.
var forTimeStamps, policy = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 3, 8}, asn1.ObjectIdentifier{1, 2, 3, 4, 1}

// Identity is a certificate for time stamps and how its key signs.
type Identity struct {
	Certificate *x509.Certificate
	Key         crypto.Signer
	// Algorithm is the signature by its identifier, and Options what the key needs to know for it.
	Algorithm asn1.ObjectIdentifier
	Options   crypto.SignerOpts
	// Digest is the hash of the statement by its identifier.
	Digest asn1.ObjectIdentifier
}

// Changes are what differs from a real authority. Each function changes a time stamp on its way: what it
// states, what is signed about that, and what is sent.
type Changes struct {
	// Clock is the clock of the authority; without it that is the one of the system.
	Clock func() time.Time
	// Refusal is a status with which every question is refused, or zero.
	Refusal int

	Statement  func(*form.Statement)
	Attributes func([]form.Attribute) []form.Attribute
	Signed     func(*form.Signed)
}

// Authority grants time stamps, by calls or over HTTP.
type Authority struct {
	// Trusted is the certificate a reader has to trust, in PEM form.
	Trusted []byte

	root    *x509.Certificate
	rootKey crypto.Signer

	mu      sync.Mutex
	signer  Identity
	changes Changes
	asked   int
}

// New returns an authority that signs with ECDSA.
func New(t *testing.T) *Authority {
	t.Helper()
	rootKey, key := newKey(t), newKey(t)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Root in a test"},
		NotBefore: years(1990), NotAfter: years(2100),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	root := sign(t, template, template, rootKey.Public(), rootKey)
	made := &Authority{root: root, rootKey: rootKey}
	made.Trusted = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root.Raw})
	made.signer = Identity{
		Certificate: made.Certify(t, key.Public(), nil), Key: key,
		Algorithm: form.ECDSAWithSHA256, Options: crypto.SHA256, Digest: form.SHA256,
	}
	return made
}

// years returns the beginning of a year.
func years(year int) time.Time { return time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC) }

// newKey returns a key for ECDSA.
func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// sign makes a certificate.
func sign(
	t *testing.T, template, by *x509.Certificate, key crypto.PublicKey, with crypto.Signer,
) *x509.Certificate {
	t.Helper()
	raw, err := x509.CreateCertificate(rand.Reader, template, by, key, with)
	if err != nil {
		t.Fatal(err)
	}
	made, err := x509.ParseCertificate(raw)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// Certify returns a certificate for time stamps from the root of the authority. A test can change what it
// says before it is signed.
func (a *Authority) Certify(
	t *testing.T, key crypto.PublicKey, change func(*x509.Certificate),
) *x509.Certificate {
	t.Helper()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "Time stamps in a test"},
		NotBefore: years(1990), NotAfter: years(2100), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtraExtensions: []pkix.Extension{{
			Id: form.ExtendedKeyUsage, Critical: true, Value: marshal([]asn1.ObjectIdentifier{forTimeStamps}, ""),
		}},
	}
	if change != nil {
		change(template)
	}
	return sign(t, template, a.root, key, a.rootKey)
}

// Use lets the authority sign with another certificate and key from now on.
func (a *Authority) Use(signer Identity) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.signer = signer
}

// Change replaces what differs from a real authority.
func (a *Authority) Change(changes Changes) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.changes = changes
}

// Signer returns with what the authority signs now.
func (a *Authority) Signer() Identity {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.signer
}

// Asked returns how many questions came.
func (a *Authority) Asked() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.asked
}

// ServeHTTP implements http.Handler.
func (a *Authority) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	question, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<12))
	if err != nil || r.Method != http.MethodPost || r.Header.Get("Content-Type") != timestamp.QuestionType {
		http.Error(w, "this is not a question for a time stamp", http.StatusBadRequest)
		return
	}
	answer, err := a.Answer(question)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", timestamp.AnswerType)
	_, _ = w.Write(answer)
}

// Answer answers a question. The error says that it is none.
func (a *Authority) Answer(question []byte) ([]byte, error) {
	var asked form.Question
	if err := form.Decode(question, &asked, ""); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked++
	if a.changes.Refusal != 0 {
		return marshal(form.Answer{Status: form.Status{Code: a.changes.Refusal, Text: []string{"not today"}}}, ""), nil
	}
	now := time.Now
	if a.changes.Clock != nil {
		now = a.changes.Clock
	}
	said := form.Statement{
		Version: 1, Policy: policy, Imprint: asked.Imprint, Serial: big.NewInt(int64(a.asked)),
		Time: now().UTC().Truncate(time.Second), Accuracy: form.Accuracy{Seconds: 1}, Nonce: asked.Nonce,
	}
	if a.changes.Statement != nil {
		a.changes.Statement(&said)
	}
	return marshal(form.Answer{Token: asn1.RawValue{FullBytes: a.token(said)}}, ""), nil
}

// token signs a statement. The caller holds the lock.
func (a *Authority) token(said form.Statement) []byte {
	text, by := marshal(said, ""), a.signer
	attributes := []form.Attribute{
		attribute(form.AttributeType, form.TypeStatement),
		attribute(form.AttributeDigest, sum(by.Digest, text)),
		attribute(form.AttributeSigner, Named(by.Certificate)),
	}
	if a.changes.Attributes != nil {
		attributes = a.changes.Attributes(attributes)
	}
	set := marshal(attributes, "set")
	signature, err := crypto.SignMessage(by.Key, rand.Reader, set, by.Options)
	if err != nil {
		panic(err) // the test has given the authority a key that does not fit its algorithm
	}
	set[0] = asn1.ClassContextSpecific<<6 | 0x20 // sent with a tag of the envelope (RFC 5652, 5.4)
	signed := form.Signed{
		Version: 3, Digests: []pkix.AlgorithmIdentifier{{Algorithm: by.Digest}},
		Content:      form.Enclosed{Type: form.TypeStatement, Value: tagged(marshal(text, ""))},
		Certificates: tagged(by.Certificate.Raw),
		Signers: []form.Signer{{
			Version: 1, Identifier: asn1.RawValue{FullBytes: marshal(issuer{
				asn1.RawValue{FullBytes: by.Certificate.RawIssuer}, by.Certificate.SerialNumber,
			}, "")},
			Digest:     pkix.AlgorithmIdentifier{Algorithm: by.Digest},
			Attributes: asn1.RawValue{FullBytes: set},
			Algorithm:  pkix.AlgorithmIdentifier{Algorithm: by.Algorithm}, Signature: signature,
		}},
	}
	if a.changes.Signed != nil {
		a.changes.Signed(&signed)
	}
	return marshal(form.Content{Type: form.TypeSigned, Value: tagged(marshal(signed, ""))}, "")
}

// issuer is IssuerAndSerialNumber (RFC 5652, 10.2.4).
type issuer struct {
	Name   asn1.RawValue
	Serial *big.Int
}

// Named returns how a signature names its certificate.
func Named(certificate *x509.Certificate) form.SignerCertificate {
	hash := sha256.Sum256(certificate.Raw)
	return form.SignerCertificate{Certificates: []form.CertificateHash{{Hash: hash[:]}}}
}

// attribute returns an attribute with one value.
func attribute(kind asn1.ObjectIdentifier, value any) form.Attribute {
	return form.Attribute{Type: kind, Values: []asn1.RawValue{{FullBytes: marshal(value, "")}}}
}

// tagged returns a value of the envelope with the tag 0.
func tagged(content []byte) asn1.RawValue {
	return asn1.RawValue{Class: asn1.ClassContextSpecific, IsCompound: true, Bytes: content}
}

// sum returns the hash of a text.
func sum(algorithm asn1.ObjectIdentifier, text []byte) []byte {
	hash := map[string]crypto.Hash{
		form.SHA256.String(): crypto.SHA256, form.SHA384.String(): crypto.SHA384, form.SHA512.String(): crypto.SHA512,
	}[algorithm.String()].New()
	hash.Write(text)
	return hash.Sum(nil)
}

// marshal writes a value. It cannot fail for the values of this package.
func marshal(value any, parameters string) []byte {
	encoded, err := asn1.MarshalWithParams(value, parameters)
	if err != nil {
		panic(err)
	}
	return encoded
}
