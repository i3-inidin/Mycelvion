//! What the facade needs from a key store (K18 LLD 4.4). No operation returns private or secret
//! key material.

use mycelvion_callctx::Pending;
use mycelvion_jose_pq::Algorithm;
use mycelvion_mldsa_mu::{MU_BYTES, representative};
use mycelvion_wire::{Hash, KeyRef};
use zeroize::Zeroizing;

use super::Refusal;
use super::keys::{KeyVersion, Kind};

/// The answer to a wrapped data key that somebody has changed, or that belongs elsewhere.
pub const DOES_NOT_OPEN: Refusal =
    Refusal::Invalid("the wrapped data key does not belong to this key and this context");

/// What a key signs. The content itself never gets here.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Input {
    /// For ES256 the SHA-256 of the content.
    Hash(Hash),
    /// For ML-DSA the external μ of FIPS 204, which belongs to one key.
    Mu([u8; MU_BYTES]),
    /// For Ed25519 a short statement that names the content by its hash.
    Statement(Vec<u8>),
}

impl Input {
    /// Prepares a message of K18 itself for one of its keys, as every other caller does for its
    /// own messages.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Defect`] for a key that does not sign.
    pub fn of(message: &[u8], key: &KeyVersion) -> Result<Self, Refusal> {
        match (key.kind, &key.public_key) {
            (Kind::Signing(Algorithm::Es256), _) => Ok(Self::Hash(Hash::sha256(message))),
            (Kind::Signing(Algorithm::EdDsa), _) => Ok(Self::Statement(message.to_vec())),
            (Kind::Signing(Algorithm::MlDsa65), Some(public_key)) => {
                let mu = representative(public_key, message);
                mu.map(Self::Mu)
                    .map_err(|error| Refusal::Defect(error.into()))
            }
            _ => Err(Refusal::Defect(
                format!("{} does not sign", key.reference).into(),
            )),
        }
    }

    /// Reports whether an algorithm signs this.
    #[must_use]
    pub fn is_for(&self, algorithm: Algorithm) -> bool {
        match self {
            Self::Hash(hash) => {
                algorithm == Algorithm::Es256 && hash.as_str().starts_with("sha256:")
            }
            Self::Mu(_) => algorithm == Algorithm::MlDsa65,
            Self::Statement(_) => algorithm == Algorithm::EdDsa,
        }
    }

    /// Returns what the journal keeps: the hash that was given, or the hash of what was given.
    #[must_use]
    pub fn trace(&self) -> Hash {
        match self {
            Self::Hash(hash) => hash.clone(),
            Self::Mu(mu) => Hash::sha256(mu),
            Self::Statement(statement) => Hash::sha256(statement),
        }
    }
}

/// A key as the store has created it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Created {
    /// Its name in the store.
    pub id: String,
    /// The public half of a signing key.
    pub public_key: Option<Vec<u8>>,
}

/// Holds the keys and works with them.
pub trait KeyStore: Send + Sync {
    /// Returns the kind of the store, as the contract names it.
    fn name(&self) -> &'static str;

    /// Asks the store for a sign of life.
    fn check(&self) -> Pending<'_, Result<(), Refusal>>;

    /// Reports whether the key of a version is there.
    fn has<'a>(&'a self, version: &'a KeyRef) -> Pending<'a, Result<bool, Refusal>>;

    /// Creates the key of a version. A store that has it already, because an earlier attempt was
    /// interrupted, returns that one.
    fn create<'a>(
        &'a self,
        version: &'a KeyRef,
        kind: Kind,
    ) -> Pending<'a, Result<Created, Refusal>>;

    /// Signs.
    fn sign<'a>(
        &'a self,
        key: &'a KeyVersion,
        input: &'a Input,
    ) -> Pending<'a, Result<Vec<u8>, Refusal>>;

    /// Wraps a data key, so that it opens only with the same key and the same context.
    fn wrap<'a>(
        &'a self,
        key: &'a KeyVersion,
        data_key: &'a [u8],
        context: &'a [u8],
    ) -> Pending<'a, Result<Vec<u8>, Refusal>>;

    /// Opens a wrapped data key. One that does not open is [`DOES_NOT_OPEN`]: the caller has sent
    /// something else than it got.
    fn open<'a>(
        &'a self,
        key: &'a KeyVersion,
        wrapped: &'a [u8],
        context: &'a [u8],
    ) -> Pending<'a, Result<Zeroizing<Vec<u8>>, Refusal>>;

    /// Destroys the key of a version for good. One that is not there any more counts as destroyed,
    /// so the caller finds out first whether this store has its keys at all.
    fn destroy<'a>(&'a self, key: &'a KeyVersion) -> Pending<'a, Result<(), Refusal>>;
}

#[cfg(test)]
mod tests {
    use mycelvion_jose_pq::Algorithm;
    use mycelvion_wire::{Hash, Timestamp};

    use super::Input;
    use crate::domain::keys::{KeyVersion, Kind, reference};

    fn key(kind: Kind) -> KeyVersion {
        let now = Timestamp::now();
        KeyVersion {
            reference: reference("k18.journal/x", 1).unwrap(),
            kind,
            store: "test".to_owned(),
            store_id: "1".to_owned(),
            public_key: Some(vec![7; 32]),
            created: now,
            active_from: now,
            replaced_at: None,
            locked_at: None,
            destroyed_at: None,
        }
    }

    #[test]
    fn a_message_becomes_what_the_algorithm_signs() {
        let input = |algorithm| Input::of(b"message", &key(Kind::Signing(algorithm))).unwrap();
        let hash = input(Algorithm::Es256);
        assert_eq!(hash, Input::Hash(Hash::sha256(b"message")));
        assert_eq!(hash.trace(), Hash::sha256(b"message"));
        assert!(hash.is_for(Algorithm::Es256) && !hash.is_for(Algorithm::EdDsa));
        let statement = input(Algorithm::EdDsa);
        assert_eq!(statement, Input::Statement(b"message".to_vec()));
        assert_eq!(statement.trace(), Hash::sha256(b"message"));
        let mu = input(Algorithm::MlDsa65);
        assert!(matches!(mu, Input::Mu(_)));
        assert_ne!(mu.trace(), Hash::sha256(b"message"));
    }

    #[test]
    fn a_wrapping_key_signs_nothing() {
        let refused = Input::of(b"message", &key(Kind::Wrapping)).unwrap_err();
        assert_eq!(refused.code(), "internal.unexpected");
    }
}
