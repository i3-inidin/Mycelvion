// The envelope around the statement of an authority (RFC 5652), and who signed it.

package timestamp

import (
	"bytes"
	"crypto"
	_ "crypto/sha256" // for the hashes that count
	_ "crypto/sha512"
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/internal/form"
)

// hashes are those that count, by their identifiers.
var hashes = map[string]crypto.Hash{
	form.SHA256.String(): crypto.SHA256, form.SHA384.String(): crypto.SHA384, form.SHA512.String(): crypto.SHA512,
}

// signatures are those that count. Where the identifier leaves the hash open, it is the one with which the
// signer has hashed the statement.
var signatures = []struct {
	identifier asn1.ObjectIdentifier
	hash       crypto.Hash
	algorithm  x509.SignatureAlgorithm
}{
	{form.RSA, crypto.SHA256, x509.SHA256WithRSA},
	{form.RSA, crypto.SHA384, x509.SHA384WithRSA},
	{form.RSA, crypto.SHA512, x509.SHA512WithRSA},
	{form.RSAPSS, crypto.SHA256, x509.SHA256WithRSAPSS},
	{form.RSAPSS, crypto.SHA384, x509.SHA384WithRSAPSS},
	{form.RSAPSS, crypto.SHA512, x509.SHA512WithRSAPSS},
	{form.RSAWithSHA256, 0, x509.SHA256WithRSA},
	{form.RSAWithSHA384, 0, x509.SHA384WithRSA},
	{form.RSAWithSHA512, 0, x509.SHA512WithRSA},
	{form.ECDSAWithSHA256, 0, x509.ECDSAWithSHA256},
	{form.ECDSAWithSHA384, 0, x509.ECDSAWithSHA384},
	{form.ECDSAWithSHA512, 0, x509.ECDSAWithSHA512},
	{form.MLDSA65, 0, x509.MLDSA65},
	{form.MLDSA87, 0, x509.MLDSA87},
}

// sum returns the hash of a text.
func sum(hash crypto.Hash, text []byte) []byte {
	running := hash.New()
	running.Write(text)
	return running.Sum(nil)
}

// unpack returns the statement in a token, the certificate whose key signed it, and all that came with it.
// Whether anybody trusts that certificate is another question.
func unpack(token []byte) (
	said *form.Statement, signer *x509.Certificate, others []*x509.Certificate, err error,
) {
	signed, err := envelope(token)
	if err != nil {
		return nil, nil, nil, err
	}
	var text []byte
	if err := form.Decode(signed.Content.Value.Bytes, &text, ""); err != nil {
		return nil, nil, nil, fmt.Errorf("statement: %w", err)
	}
	if others, err = x509.ParseCertificates(signed.Certificates.Bytes); err != nil {
		return nil, nil, nil, fmt.Errorf("certificates: %w", err)
	}
	if signer, err = signerOf(text, signed.Signers[0], others); err != nil {
		return nil, nil, nil, err
	}
	said = new(form.Statement)
	if err := form.Decode(text, said, ""); err != nil {
		return nil, nil, nil, fmt.Errorf("statement: %w", err)
	}
	return said, signer, others, nil
}

// envelope reads the envelope of a time stamp, which has one signer.
func envelope(token []byte) (*form.Signed, error) {
	var outer form.Content
	if err := form.Decode(token, &outer, ""); err != nil {
		return nil, fmt.Errorf("envelope: %w", err)
	}
	if !outer.Type.Equal(form.TypeSigned) {
		return nil, errors.New("the envelope is not signed")
	}
	var signed form.Signed
	if err := form.Decode(outer.Value.Bytes, &signed, ""); err != nil {
		return nil, fmt.Errorf("content of the envelope: %w", err)
	}
	if !signed.Content.Type.Equal(form.TypeStatement) {
		return nil, errors.New("the envelope holds something else than a time stamp")
	}
	if len(signed.Signers) != 1 {
		return nil, fmt.Errorf("the envelope has %d signers, not one", len(signed.Signers))
	}
	return &signed, nil
}

// signerOf returns the certificate whose key signed a statement.
func signerOf(text []byte, by form.Signer, certificates []*x509.Certificate) (*x509.Certificate, error) {
	hash, known := hashes[by.Digest.Algorithm.String()]
	if !known {
		return nil, fmt.Errorf("the statement was hashed with %s", by.Digest.Algorithm)
	}
	if len(by.Attributes.FullBytes) == 0 {
		return nil, errors.New("the signature has no attributes")
	}
	// The attributes are signed as a set, but sent with a tag of the envelope (RFC 5652, 5.4).
	signed := slices.Clone(by.Attributes.FullBytes)
	signed[0] = asn1.TagSet | 0x20
	named, err := certificateIn(signed, sum(hash, text))
	if err != nil {
		return nil, err
	}
	place := slices.IndexFunc(certificates, named)
	if place < 0 {
		return nil, errors.New("the certificate of the signer is missing")
	}
	signer := certificates[place]
	for _, one := range signatures {
		if one.identifier.Equal(by.Algorithm.Algorithm) && (one.hash == 0 || one.hash == hash) {
			if err := signer.CheckSignature(one.algorithm, signed, by.Signature); err != nil {
				return nil, fmt.Errorf("signature: %w", err)
			}
			return signer, nil
		}
	}
	return nil, fmt.Errorf("the statement was signed with %s", by.Algorithm.Algorithm)
}

// certificateIn checks that the signed attributes are about a statement with this hash, and returns how
// the certificate they name is recognised. A certificate that the signer does not name does not count:
// somebody else could have put it there.
func certificateIn(signed, hash []byte) (func(*x509.Certificate) bool, error) {
	var attributes []form.Attribute
	if err := form.Decode(signed, &attributes, "set"); err != nil {
		return nil, fmt.Errorf("attributes: %w", err)
	}
	var kind asn1.ObjectIdentifier
	var digest []byte
	var signer form.SignerCertificate
	err := errors.Join(
		value(attributes, form.AttributeType, &kind),
		value(attributes, form.AttributeDigest, &digest),
		value(attributes, form.AttributeSigner, &signer),
	)
	if err != nil {
		return nil, err
	}
	if !kind.Equal(form.TypeStatement) || !bytes.Equal(digest, hash) {
		return nil, errors.New("the signature is about something else")
	}
	if len(signer.Certificates) == 0 {
		return nil, errors.New("the signature names no certificate")
	}
	named, with := signer.Certificates[0], crypto.SHA256
	if len(named.Algorithm.Algorithm) > 0 {
		with = hashes[named.Algorithm.Algorithm.String()]
	}
	if with == 0 {
		return nil, fmt.Errorf("the certificate is named with %s", named.Algorithm.Algorithm)
	}
	return func(one *x509.Certificate) bool { return bytes.Equal(named.Hash, sum(with, one.Raw)) }, nil
}

// value reads the attribute of a kind, which must be there once and have one value.
func value(attributes []form.Attribute, kind asn1.ObjectIdentifier, into any) error {
	var found []asn1.RawValue
	for _, attribute := range attributes {
		if attribute.Type.Equal(kind) {
			found = append(found, attribute.Values...)
		}
	}
	if len(found) != 1 {
		return fmt.Errorf("the signature has %d values for the attribute %s, not one", len(found), kind)
	}
	if err := form.Decode(found[0].FullBytes, into, ""); err != nil {
		return fmt.Errorf("attribute %s: %w", kind, err)
	}
	return nil
}
