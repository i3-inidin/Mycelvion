// What no reader may take for a time stamp, although nearly everything about it is right.

package timestamp_test

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/internal/form"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
)

// refused checks that a time stamp is refused for a reason.
func refused(t *testing.T, authority *timestamptest.Authority, reason string) {
	t.Helper()
	if _, err := ask(t, authority); !isInvalid(err) || !strings.Contains(err.Error(), reason) {
		t.Errorf("%v, expected %q", err, reason)
	}
}

func TestAStatementHasToFitTheQuestion(t *testing.T) {
	authority := timestamptest.New(t)
	for name, fault := range map[string]struct {
		reason string
		change func(*form.Statement)
	}{
		"version":           {"unknown version 2", func(said *form.Statement) { said.Version = 2 }},
		"text":              {"another text", func(said *form.Statement) { said.Imprint.Hash = make([]byte, 32) }},
		"kind of hash":      {"another text", func(said *form.Statement) { said.Imprint.Algorithm.Algorithm = sha1 }},
		"question":          {"another question", func(said *form.Statement) { said.Nonce = big.NewInt(1) }},
		"no question":       {"another question", func(said *form.Statement) { said.Nonce = nil }},
		"unknown extension": {"its extension 1.2.3", func(said *form.Statement) { said.Extensions = extension(true) }},
	} {
		t.Run(name, func(t *testing.T) {
			authority.Change(timestamptest.Changes{Statement: fault.change})
			refused(t, authority, fault.reason)
		})
	}
	authority.Change(timestamptest.Changes{Statement: func(said *form.Statement) {
		said.Extensions = extension(false)
	}})
	if _, err := ask(t, authority); err != nil {
		t.Errorf("an extension that may be overlooked: %v", err)
	}
}

// extension returns an extension that nobody knows.
func extension(critical bool) []pkix.Extension {
	return []pkix.Extension{{Id: asn1.ObjectIdentifier{1, 2, 3}, Critical: critical, Value: []byte{5, 0}}}
}

// put returns a change that puts another value into an attribute.
func put(t *testing.T, kind asn1.ObjectIdentifier, value any) func([]form.Attribute) []form.Attribute {
	t.Helper()
	encoded, err := asn1.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return func(attributes []form.Attribute) []form.Attribute {
		for index := range attributes {
			if attributes[index].Type.Equal(kind) {
				attributes[index].Values = []asn1.RawValue{{FullBytes: encoded}}
			}
		}
		return attributes
	}
}

func TestASignatureHasToBeAboutTheStatement(t *testing.T) {
	authority, stranger := timestamptest.New(t), timestamptest.New(t).Signer().Certificate
	weak := form.SignerCertificate{Certificates: []form.CertificateHash{
		{Algorithm: pkix.AlgorithmIdentifier{Algorithm: sha1}, Hash: []byte{1}},
	}}
	for name, fault := range map[string]struct {
		reason string
		change func([]form.Attribute) []form.Attribute
	}{
		"another statement": {"is about something else", put(t, form.AttributeDigest, make([]byte, 32))},
		"another kind":      {"is about something else", put(t, form.AttributeType, form.TypeSigned)},
		"a stranger":        {"signer is missing", put(t, form.AttributeSigner, timestamptest.Named(stranger))},
		"nobody":            {"names no certificate", put(t, form.AttributeSigner, form.SignerCertificate{})},
		"a weak hash":       {"named with 1.3.14.3.2.26", put(t, form.AttributeSigner, weak)},
		"no value": {"0 values for", func(all []form.Attribute) []form.Attribute {
			return all[:2]
		}},
		"two values": {"2 values for", func(all []form.Attribute) []form.Attribute {
			return append(all, all[0])
		}},
	} {
		t.Run(name, func(t *testing.T) {
			authority.Change(timestamptest.Changes{Attributes: fault.change})
			refused(t, authority, fault.reason)
		})
	}
}

func TestAnEnvelopeHasToBeWhole(t *testing.T) {
	authority, stranger := timestamptest.New(t), timestamptest.New(t).Signer().Certificate.Raw
	for name, fault := range map[string]struct {
		reason string
		change func(*form.Signed)
	}{
		"content":   {"than a time stamp", func(signed *form.Signed) { signed.Content.Type = form.TypeSigned }},
		"no signer": {"0 signers", func(signed *form.Signed) { signed.Signers = nil }},
		"two signers": {"2 signers", func(signed *form.Signed) {
			signed.Signers = append(signed.Signers, signed.Signers[0])
		}},
		"hash": {"was hashed with", func(signed *form.Signed) { signed.Signers[0].Digest.Algorithm = sha1 }},
		"algorithm": {"was signed with", func(signed *form.Signed) {
			signed.Signers[0].Algorithm.Algorithm = sha1
		}},
		"signature": {"signature: x509", func(signed *form.Signed) { signed.Signers[0].Signature[10] ^= 1 }},
		"attributes": {"no attributes", func(signed *form.Signed) {
			signed.Signers[0].Attributes = asn1.RawValue{}
		}},
		"certificate": {"signer is missing", func(signed *form.Signed) { signed.Certificates.Bytes = stranger }},
		"no certificates": {"certificates: x509", func(signed *form.Signed) {
			signed.Certificates.Bytes = []byte{48, 0}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			authority.Change(timestamptest.Changes{Signed: fault.change})
			refused(t, authority, fault.reason)
		})
	}
	authority.Change(timestamptest.Changes{Signed: func(signed *form.Signed) {
		signed.Certificates.Bytes = slices.Concat(stranger, signed.Certificates.Bytes)
	}})
	if _, err := ask(t, authority); err != nil {
		t.Errorf("a certificate more: %v", err)
	}
}

func TestACertificateHasToBeForTimeStampsAlone(t *testing.T) {
	stamps, code := x509.ExtKeyUsageTimeStamping, x509.ExtKeyUsageCodeSigning
	for name, fault := range map[string]struct {
		reason string
		change func(*x509.Certificate)
	}{
		"for nothing": {"time stamps alone", func(made *x509.Certificate) { made.ExtraExtensions = nil }},
		"for two things": {"time stamps alone", func(made *x509.Certificate) {
			made.ExtraExtensions, made.ExtKeyUsage = nil, []x509.ExtKeyUsage{stamps, code}
		}},
		"but one may overlook it": {"time stamps alone", func(made *x509.Certificate) {
			made.ExtraExtensions, made.ExtKeyUsage = nil, []x509.ExtKeyUsage{stamps}
		}},
		"until an hour ago": {"has expired", func(made *x509.Certificate) {
			made.NotAfter = time.Now().Add(-time.Hour)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			authority := timestamptest.New(t)
			signer := authority.Signer()
			signer.Certificate = authority.Certify(t, signer.Key.Public(), fault.change)
			authority.Use(signer)
			refused(t, authority, fault.reason)
		})
	}
}

func TestAStrangerIsNotTrusted(t *testing.T) {
	authority := timestamptest.New(t)
	authority.Use(timestamptest.New(t).Signer())
	refused(t, authority, "signed by unknown authority")
}

func TestAShortKeyDoesNotCount(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1536) //nolint:gosec // it has to be too short
	if err != nil {
		t.Fatal(err)
	}
	authority := timestamptest.New(t)
	authority.Use(timestamptest.Identity{
		Certificate: authority.Certify(t, key.Public(), nil), Key: key,
		Algorithm: form.RSA, Options: crypto.SHA256, Digest: form.SHA256,
	})
	refused(t, authority, "only 1536 bits")
}
