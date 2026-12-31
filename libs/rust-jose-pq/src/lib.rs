//! The signatures Mycelvion uses, in the JOSE formats: compact JWS with ML-DSA-65 (RFC 7515,
//! RFC 9964) for tokens and proofs, and the `SignatureSet` of common.yaml, a classical and an
//! ML-DSA-65 signature over one payload, for everything verified longer than a year (guideline 7.3).
//!
//! The crate holds no cryptography of its own; it formats what `aws-lc-rs` computes. A verifier
//! always states which type, algorithms and keys it accepts and never follows the header of a
//! message on its own (guideline 7.6).

mod algorithm;
mod compact;
mod key;
mod key_set;
mod signature_set;

pub use algorithm::Algorithm;
pub use compact::{Draft, Header, Message, verify};
pub use key::PublicKey;
pub use key_set::KeySet;
pub use signature_set::{KeyName, SetDraft, SignatureSet};

/// Why a message or key is not accepted.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum Refusal {
    /// The message is not a well-formed signature object.
    #[error("malformed signature object: {0}")]
    Malformed(&'static str),
    /// The message is well-formed but does not meet the verifier's expectation.
    #[error("signature object refused: {0}")]
    Unexpected(&'static str),
    /// The verifier does not accept the key with this identifier, or none is named. This is a
    /// definite refusal, also for a key of another purpose, unless [`KeySet::may_lack`] says that a
    /// newer set of the key service could have the key.
    #[error("signature object refused: unknown key")]
    UnknownKey(String),
    /// The signature does not fit message and key.
    #[error("signature is not valid")]
    Signature,
    /// The key cannot be used.
    #[error("key is not usable: {0}")]
    Key(&'static str),
}
