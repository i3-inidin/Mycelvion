// The trust bundle of K22 and its signed manifest (K22 LLD 5; format catenarch/trust-bundle/v1).

package identity

import (
	"bytes"
	"crypto/mldsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
)

// The fixed values of the bundle format that Mycelvion accepts.
const (
	BundleDomain      = "catenarch/trust-bundle/v1"
	PostQuantum       = "post-quantum"
	envelopeAlgorithm = "ML-DSA-65"
	manifestForm      = 1
)

// ErrBundle is wrapped by every error about a trust bundle that must not be used.
var ErrBundle = errors.New("trust bundle refused")

// SignedBundle is the trust bundle as K22 publishes it (k22.certificates.v1, Bundle).
type SignedBundle struct {
	Hierarchy   string `json:"hierarchy"`
	Version     int    `json:"version"`
	Bundle      string `json:"bundle"`
	Manifest    string `json:"manifest"`
	Signature   string `json:"signature"`
	Key         string `json:"key"`
	PublishedAt string `json:"published_at"`
}

// Manifest is the signed description of a bundle.
type Manifest struct {
	Form          int             `json:"v"`
	Domain        string          `json:"domain"`
	Hierarchy     string          `json:"hierarchy"`
	Version       int             `json:"version"`
	Issued        string          `json:"issued"`
	Anchors       []ManifestEntry `json:"anchors"`
	Intermediates []ManifestEntry `json:"intermediates"`
	Withdrawn     []ManifestEntry `json:"withdrawn,omitempty"`
	BundleSHA256  string          `json:"bundle_sha256"`
}

// ManifestEntry names one certificate by the SHA-256 of its DER form.
type ManifestEntry struct {
	SHA256  string `json:"sha256"`
	Subject string `json:"subject"`
}

// Envelope carries a detached signature with the key it was made with.
type Envelope struct {
	Payload   []byte
	Algorithm string `asn1:"utf8"`
	KeyID     []byte
	Signature []byte
}

// Bundle is a verified trust bundle.
type Bundle struct {
	Version       int
	Anchors       []*x509.Certificate
	Intermediates []*x509.Certificate

	withdrawn map[string]bool
}

// EnvelopeMessage returns the bytes an envelope signature covers.
func EnvelopeMessage(domain string, payload []byte) []byte {
	return append(append([]byte(domain), 0), payload...)
}

// EnvelopeKeyID returns the identifier of a key in envelopes: the SHA-256 of its public key info.
func EnvelopeKeyID(key *mldsa.PublicKey) ([]byte, error) {
	encoded, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		return nil, fmt.Errorf("encode bundle key: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return sum[:], nil
}

// Verify checks a published bundle with the key installed out of band and returns its content. The
// key inside the answer is never used, because whoever forges a bundle can also add a key.
func (s SignedBundle) Verify(installation string, key *mldsa.PublicKey) (Bundle, error) {
	if err := s.verifyEnvelope(key); err != nil {
		return Bundle{}, err
	}
	var manifest Manifest
	if err := json.Unmarshal([]byte(s.Manifest), &manifest); err != nil {
		return Bundle{}, fmt.Errorf("manifest: %w: %w", ErrBundle, err)
	}
	digest := sha256.Sum256([]byte(s.Bundle))
	switch {
	case manifest.Form != manifestForm || manifest.Hierarchy != PostQuantum:
		return Bundle{}, fmt.Errorf("form %d, hierarchy %.40q: %w", manifest.Form, manifest.Hierarchy, ErrBundle)
	case manifest.Domain != installation:
		return Bundle{}, fmt.Errorf("bundle of installation %.80q: %w", manifest.Domain, ErrBundle)
	case manifest.BundleSHA256 != hex.EncodeToString(digest[:]):
		return Bundle{}, fmt.Errorf("certificates do not fit the manifest: %w", ErrBundle)
	}
	return manifest.collect(s.Bundle)
}

// verifyEnvelope checks the signature over the manifest and that it was made with the given key.
func (s SignedBundle) verifyEnvelope(key *mldsa.PublicKey) error {
	encoded, err := base64.StdEncoding.DecodeString(s.Signature)
	if err != nil {
		return fmt.Errorf("envelope: %w: %w", ErrBundle, err)
	}
	var envelope Envelope
	rest, err := asn1.Unmarshal(encoded, &envelope)
	if err != nil || len(rest) > 0 {
		return fmt.Errorf("envelope is not one ASN.1 sequence: %w", ErrBundle)
	}
	canonical, err := asn1.Marshal(envelope)
	if err != nil || !bytes.Equal(canonical, encoded) {
		return fmt.Errorf("envelope is not canonical: %w", ErrBundle)
	}
	keyID, err := EnvelopeKeyID(key)
	if err != nil {
		return err
	}
	if envelope.Algorithm != envelopeAlgorithm || !bytes.Equal(envelope.KeyID, keyID) {
		return fmt.Errorf("signed with another key or algorithm: %w", ErrBundle)
	}
	if !bytes.Equal(envelope.Payload, []byte(s.Manifest)) {
		return fmt.Errorf("envelope covers another manifest: %w", ErrBundle)
	}
	if err := mldsa.Verify(key, EnvelopeMessage(BundleDomain, envelope.Payload), envelope.Signature, nil); err != nil {
		return fmt.Errorf("manifest signature: %w", ErrBundle)
	}
	return nil
}

// collect reads the certificates and sorts them into anchors and intermediates as the manifest does.
func (m Manifest) collect(text string) (Bundle, error) {
	bundle := Bundle{Version: m.Version, withdrawn: map[string]bool{}}
	for _, entry := range m.Withdrawn {
		bundle.withdrawn[entry.SHA256] = true
	}
	expected := append(append([]ManifestEntry{}, m.Anchors...), m.Intermediates...)
	rest := []byte(text)
	for index, entry := range expected {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil || block.Type != "CERTIFICATE" || digestOf(block.Bytes) != entry.SHA256 {
			return Bundle{}, fmt.Errorf("certificate %d is not the one in the manifest: %w", index, ErrBundle)
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return Bundle{}, fmt.Errorf("certificate %d: %w: %w", index, ErrBundle, err)
		}
		if index < len(m.Anchors) {
			bundle.Anchors = append(bundle.Anchors, certificate)
		} else {
			bundle.Intermediates = append(bundle.Intermediates, certificate)
		}
	}
	if len(bundle.Anchors) == 0 || len(bytes.TrimSpace(rest)) > 0 {
		return Bundle{}, fmt.Errorf("no anchor, or more certificates than the manifest names: %w", ErrBundle)
	}
	return bundle, nil
}

// isWithdrawn reports whether a certificate was withdrawn before its end (Catenarch, trust bundles).
func (b Bundle) isWithdrawn(certificate *x509.Certificate) bool {
	return b.withdrawn[digestOf(certificate.Raw)]
}

// digestOf returns the SHA-256 of a DER form in hexadecimal.
func digestOf(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}
