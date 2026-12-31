// Package jose builds and verifies the signatures Mycelvion uses: compact JWS with ML-DSA-65
// (RFC 7515, RFC 9964) for tokens, and the SignatureSet of common.yaml, a classical and an ML-DSA-65
// signature over one payload, for everything verified longer than a year (guideline 7.3).
//
// The package contains no cryptography of its own; it formats what crypto/mldsa, crypto/ecdsa and
// crypto/ed25519 compute. A verifier always states which type, algorithms and keys it accepts and
// never follows the header of a message on its own (guideline 7.6).
package jose
