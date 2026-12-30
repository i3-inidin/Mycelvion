// Package form has the messages of time stamps in ASN.1: questions, answers and statements of RFC 3161,
// and the signed envelope around a statement of RFC 5652. Members that nobody here needs are kept as they
// came or are left out.
package form

import (
	"crypto/x509/pkix"
	"encoding/asn1"
	"math/big"
	"time"
)

// The kinds of content and of attributes in an envelope.
var (
	TypeSigned    = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 2}
	TypeStatement = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 16, 1, 4}

	AttributeType   = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 3}
	AttributeDigest = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 4}
	AttributeSigner = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 16, 2, 47}
)

// The hashes and signatures that count.
var (
	SHA256 = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 1}
	SHA384 = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 2}
	SHA512 = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 3}

	RSA           = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 1}
	RSAPSS        = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 10}
	RSAWithSHA256 = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 11}
	RSAWithSHA384 = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 12}
	RSAWithSHA512 = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 13}

	ECDSAWithSHA256 = asn1.ObjectIdentifier{1, 2, 840, 10045, 4, 3, 2}
	ECDSAWithSHA384 = asn1.ObjectIdentifier{1, 2, 840, 10045, 4, 3, 3}
	ECDSAWithSHA512 = asn1.ObjectIdentifier{1, 2, 840, 10045, 4, 3, 4}

	MLDSA65 = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 3, 18}
	MLDSA87 = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 3, 19}
)

// ExtendedKeyUsage is the extension of a certificate that says what its key is for.
var ExtendedKeyUsage = asn1.ObjectIdentifier{2, 5, 29, 37}

// Imprint is MessageImprint: the hash of the text a time stamp is about.
type Imprint struct {
	Algorithm pkix.AlgorithmIdentifier
	Hash      []byte
}

// Question is TimeStampReq without a wish for a policy.
type Question struct {
	Version int
	Imprint Imprint
	Nonce   *big.Int `asn1:"optional"`
	// Certificates asks for the certificate of the signer in the answer.
	Certificates bool `asn1:"optional"`
}

// Answer is TimeStampResp.
type Answer struct {
	Status Status
	// Token is a Content, if the time stamp was granted.
	Token asn1.RawValue `asn1:"optional"`
}

// Status is PKIStatusInfo.
type Status struct {
	Code   int
	Text   []string       `asn1:"optional"`
	Reason asn1.BitString `asn1:"optional"`
}

// Content is ContentInfo.
type Content struct {
	Type  asn1.ObjectIdentifier
	Value asn1.RawValue `asn1:"explicit,tag:0"`
}

// Signed is SignedData.
type Signed struct {
	Version      int
	Digests      []pkix.AlgorithmIdentifier `asn1:"set"`
	Content      Enclosed
	Certificates asn1.RawValue `asn1:"optional,tag:0"`
	Revocations  asn1.RawValue `asn1:"optional,tag:1"`
	Signers      []Signer      `asn1:"set"`
}

// Enclosed is EncapsulatedContentInfo.
type Enclosed struct {
	Type  asn1.ObjectIdentifier
	Value asn1.RawValue `asn1:"optional,explicit,tag:0"`
}

// Signer is SignerInfo.
type Signer struct {
	Version    int
	Identifier asn1.RawValue
	Digest     pkix.AlgorithmIdentifier
	// Attributes are what is signed, but as a set and not with this tag.
	Attributes asn1.RawValue `asn1:"optional,tag:0"`
	Algorithm  pkix.AlgorithmIdentifier
	Signature  []byte
	Unsigned   asn1.RawValue `asn1:"optional,tag:1"`
}

// Attribute is one of the signed attributes.
type Attribute struct {
	Type   asn1.ObjectIdentifier
	Values []asn1.RawValue `asn1:"set"`
}

// SignerCertificate is SigningCertificateV2 (RFC 5816). The first certificate is that of the signer.
type SignerCertificate struct {
	Certificates []CertificateHash
	Policies     asn1.RawValue `asn1:"optional"`
}

// CertificateHash is ESSCertIDv2. Without an algorithm it is a SHA-256.
type CertificateHash struct {
	Algorithm pkix.AlgorithmIdentifier `asn1:"optional"`
	Hash      []byte
	Issuer    asn1.RawValue `asn1:"optional"`
}

// Statement is TSTInfo.
type Statement struct {
	Version    int
	Policy     asn1.ObjectIdentifier
	Imprint    Imprint
	Serial     *big.Int
	Time       time.Time        `asn1:"generalized"`
	Accuracy   Accuracy         `asn1:"optional"`
	Ordering   bool             `asn1:"optional"`
	Nonce      *big.Int         `asn1:"optional"`
	Authority  asn1.RawValue    `asn1:"optional,explicit,tag:0"`
	Extensions []pkix.Extension `asn1:"optional,tag:1"`
}

// Accuracy is how far the clock of the authority may be off.
type Accuracy struct {
	Seconds      int `asn1:"optional"`
	Milliseconds int `asn1:"optional,tag:0"`
	Microseconds int `asn1:"optional,tag:1"`
}

// Decode reads one value and nothing after it. The parameters are those of the package asn1.
func Decode(text []byte, into any, parameters string) error {
	rest, err := asn1.UnmarshalWithParams(text, into, parameters)
	if err == nil && len(rest) > 0 {
		err = asn1.SyntaxError{Msg: "something follows the value"}
	}
	return err
}
