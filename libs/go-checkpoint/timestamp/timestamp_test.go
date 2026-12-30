package timestamp_test

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/internal/form"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
)

// text is what gets a time stamp, and noon when that happens.
var text, noon = []byte("mycelvion/example\n8\n"), time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)

// trust returns the authorities of a reader who trusts one.
func trust(t *testing.T, authority *timestamptest.Authority) *timestamp.Authorities {
	t.Helper()
	trusted, err := timestamp.ParseAuthorities(authority.Trusted)
	if err != nil {
		t.Fatal(err)
	}
	return trusted
}

// ask asks an authority for a time stamp over the text.
func ask(t *testing.T, authority *timestamptest.Authority) (timestamp.Stamp, error) {
	t.Helper()
	query, err := timestamp.NewQuery(text)
	if err != nil {
		t.Fatal(err)
	}
	question, err := query.Question()
	if err != nil {
		t.Fatal(err)
	}
	answer, err := authority.Answer(question)
	if err != nil {
		t.Fatal(err)
	}
	return query.Read(answer, trust(t, authority))
}

// granted returns a time stamp of noon.
func granted(t *testing.T, authority *timestamptest.Authority) timestamp.Stamp {
	t.Helper()
	authority.Change(timestamptest.Changes{Clock: func() time.Time { return noon }})
	stamp, err := ask(t, authority)
	if err != nil {
		t.Fatal(err)
	}
	if !stamp.Time.Equal(noon) || !stamp.Signer.Equal(authority.Signer().Certificate) {
		t.Fatalf("stamp of %s by %q", stamp.Time, stamp.Signer.Subject)
	}
	return stamp
}

func TestAKeptTimeStampCountsForItsTextOnly(t *testing.T) {
	authority := timestamptest.New(t)
	stamp := granted(t, authority)
	opened, err := timestamp.Open(stamp.Token, text, trust(t, authority))
	if err != nil || !opened.Time.Equal(noon) || !opened.Signer.Equal(stamp.Signer) {
		t.Errorf("%+v, %v", opened, err)
	}
	if _, err := timestamp.Open(stamp.Token, []byte("something else"), trust(t, authority)); !isInvalid(err) {
		t.Errorf("another text: %v", err)
	}
	if _, err := timestamp.Open(stamp.Token, text, trust(t, timestamptest.New(t))); !isInvalid(err) {
		t.Errorf("another authority: %v", err)
	}
}

func isInvalid(err error) bool { return errors.Is(err, timestamp.ErrInvalid) }

func TestEveryUsualSignatureCounts(t *testing.T) {
	long, errLong := rsa.GenerateKey(rand.Reader, 3072)
	curve, errCurve := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	lattice, errLattice := mldsa.GenerateKey(mldsa.MLDSA65())
	if err := errors.Join(errLong, errCurve, errLattice); err != nil {
		t.Fatal(err)
	}
	salted := &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash, Hash: crypto.SHA384}
	for name, signer := range map[string]timestamptest.Identity{
		"RSA":              {Key: long, Algorithm: form.RSA, Options: crypto.SHA256, Digest: form.SHA256},
		"RSA with SHA-512": {Key: long, Algorithm: form.RSAWithSHA512, Options: crypto.SHA512, Digest: form.SHA256},
		"RSA with salt":    {Key: long, Algorithm: form.RSAPSS, Options: salted, Digest: form.SHA384},
		"ECDSA":            {Key: curve, Algorithm: form.ECDSAWithSHA384, Options: crypto.SHA384, Digest: form.SHA384},
		"ML-DSA":           {Key: lattice, Algorithm: form.MLDSA65, Options: crypto.Hash(0), Digest: form.SHA512},
	} {
		t.Run(name, func(t *testing.T) {
			authority := timestamptest.New(t)
			signer.Certificate = authority.Certify(t, signer.Key.Public(), nil)
			authority.Use(signer)
			granted(t, authority)
		})
	}
}

// A program that plays an authority gets its certificate from whoever plays the world around it.
func TestAnAuthorityCanHaveItsCertificateFromSomebodyElse(t *testing.T) {
	rootKey, errRoot := mldsa.GenerateKey(mldsa.MLDSA65())
	key, errKey := mldsa.GenerateKey(mldsa.MLDSA65())
	if err := errors.Join(errRoot, errKey); err != nil {
		t.Fatal(err)
	}
	root := &x509.Certificate{
		Subject: pkix.Name{CommonName: "Somebody else"}, NotBefore: noon.Add(-time.Hour), NotAfter: noon.Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	own, errOwn := x509.CreateCertificate(rand.Reader, root, root, rootKey.PublicKey(), rootKey)
	raw, errRaw := x509.CreateCertificate(rand.Reader, timestamptest.Template(), root, key.PublicKey(), rootKey)
	leaf, errLeaf := x509.ParseCertificate(raw)
	authority, err := timestamptest.With(tls.Certificate{PrivateKey: key, Leaf: leaf})
	if err := errors.Join(errOwn, errRaw, errLeaf, err); err != nil {
		t.Fatal(err)
	}
	authority.Trusted = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: own})
	granted(t, authority)

	for name, wrong := range map[string]tls.Certificate{
		"no key": {Leaf: leaf}, "no certificate": {PrivateKey: key},
		"another key": {Leaf: leaf, PrivateKey: timestamptest.New(t).Signer().Key},
	} {
		if _, err := timestamptest.With(wrong); err == nil {
			t.Errorf("%s: there is an authority", name)
		}
	}
}

func TestARefusalIsNoTimeStamp(t *testing.T) {
	authority := timestamptest.New(t)
	authority.Change(timestamptest.Changes{Refusal: 2})
	if _, err := ask(t, authority); !errors.Is(err, timestamp.ErrRefused) {
		t.Errorf("a refusal: %v", err)
	}
}

func TestAnAnswerToAnotherQuestionDoesNotCount(t *testing.T) {
	authority := timestamptest.New(t)
	first, errFirst := timestamp.NewQuery(text)
	second, errSecond := timestamp.NewQuery(text)
	if err := errors.Join(errFirst, errSecond); err != nil {
		t.Fatal(err)
	}
	question, err := first.Question()
	if err != nil {
		t.Fatal(err)
	}
	answer, err := authority.Answer(question)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.Read(answer, trust(t, authority)); !isInvalid(err) {
		t.Errorf("the answer to the first question for the second: %v", err)
	}
	for name, broken := range map[string][]byte{
		"nothing": nil, "text": []byte("busy"), "half": answer[:len(answer)/2], "more": append(answer, 0),
	} {
		if _, err := first.Read(broken, trust(t, authority)); !isInvalid(err) {
			t.Errorf("%s instead of an answer: %v", name, err)
		}
	}
	if _, err := first.Read(answer, trust(t, authority)); err != nil {
		t.Error(err)
	}
}

// A few places of a token are not signed, e.g. what else comes with it. Whatever somebody changes there, it
// says the same or nothing.
func TestNoChangeOfATokenGivesAnotherTime(t *testing.T) {
	authority := timestamptest.New(t)
	stamp, trusted := granted(t, authority), trust(t, authority)
	still := 0
	for place := range stamp.Token {
		for _, change := range []byte{0x01, 0x80, 0xff} {
			changed := append([]byte(nil), stamp.Token...)
			changed[place] ^= change
			opened, err := timestamp.Open(changed, text, trusted)
			if err != nil {
				continue
			}
			still++
			if !opened.Time.Equal(noon) || !opened.Signer.Equal(stamp.Signer) {
				t.Errorf("byte %d changed by %x: %s by %q", place, change, opened.Time, opened.Signer.Subject)
			}
		}
	}
	if all := 3 * len(stamp.Token); still > all/10 {
		t.Errorf("%d of %d changes go unnoticed", still, all)
	}
}

func TestAuthoritiesAreCertificates(t *testing.T) {
	authority := timestamptest.New(t)
	both := append([]byte("Root in a test\n"), authority.Trusted...)
	both = append(append(both, "and another one\n"...), timestamptest.New(t).Trusted...)
	trusted, err := timestamp.ParseAuthorities(both)
	if err != nil {
		t.Fatal(err)
	}
	stamp := granted(t, authority)
	if _, err := timestamp.Open(stamp.Token, text, trusted); err != nil {
		t.Error(err)
	}
	const damaged = "-----BEGIN CERTIFICATE-----\nAA=A\n-----END CERTIFICATE-----\n"
	for name, wrong := range map[string]string{
		"nothing": "", "text": "no certificate", "a damaged one after a good one": string(authority.Trusted) + damaged,
		"something else": "-----BEGIN PUBLIC KEY-----\nAAAA\n-----END PUBLIC KEY-----\n",
		"half":           "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n",
	} {
		if _, err := timestamp.ParseAuthorities([]byte(wrong)); err == nil {
			t.Errorf("%s was read as authorities", name)
		}
	}
}

// sha1 is a hash that no longer counts.
var sha1 = asn1.ObjectIdentifier{1, 3, 14, 3, 2, 26}
