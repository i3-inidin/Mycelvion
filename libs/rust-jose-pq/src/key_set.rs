//! Key sets as the key service publishes them (contract k18.verification-keys.v1).

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};

use crate::{Algorithm, PublicKey, Refusal};

/// Verification keys by their identifier.
#[derive(Debug, Clone, Default, Serialize, Deserialize)]
#[serde(try_from = "Document", into = "Document")]
pub struct KeySet {
    keys: BTreeMap<String, PublicKey>,
}

/// The JSON form of a key set (RFC 7517, 5).
#[derive(Serialize, Deserialize)]
struct Document {
    keys: Vec<PublicKey>,
}

impl KeySet {
    /// Collects keys.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Key`] when an identifier is empty or occurs twice.
    pub fn new(keys: impl IntoIterator<Item = PublicKey>) -> Result<Self, Refusal> {
        let mut set = Self::default();
        for key in keys {
            let name = key.key_id().to_owned();
            if name.is_empty() || set.keys.insert(name, key).is_some() {
                return Err(Refusal::Key("identifier is empty or used twice"));
            }
        }
        Ok(set)
    }

    /// Reads a JWK set. One unusable key makes the whole set unusable, because a verifier must not
    /// silently work with fewer keys than were published.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Malformed`] for such a set.
    pub fn parse(text: &[u8]) -> Result<Self, Refusal> {
        mycelvion_wire::read(text).map_err(|_| Refusal::Malformed("key set"))
    }

    /// Returns the key with an identifier.
    #[must_use]
    pub fn find(&self, key_id: &str) -> Option<&PublicKey> {
        self.keys.get(key_id)
    }

    /// Returns the key with an identifier when it belongs to a purpose
    /// (`<purpose>/<key>@<version>`).
    #[must_use]
    pub fn find_for(&self, purpose: &str, key_id: &str) -> Option<&PublicKey> {
        let (found, _) = key_id.split_once('/')?;
        (found == purpose).then(|| self.find(key_id)).flatten()
    }

    /// Returns the key the key service signs with for an algorithm.
    #[must_use]
    pub fn active(&self, algorithm: Algorithm) -> Option<&PublicKey> {
        self.iter()
            .find(|key| key.is_active() && key.algorithm() == algorithm)
    }

    /// Returns all keys in the order of their identifiers.
    pub fn iter(&self) -> impl Iterator<Item = &PublicKey> {
        self.keys.values()
    }
}

impl TryFrom<Document> for KeySet {
    type Error = Refusal;

    fn try_from(document: Document) -> Result<Self, Refusal> {
        Self::new(document.keys)
    }
}

impl From<KeySet> for Document {
    fn from(set: KeySet) -> Self {
        Self {
            keys: set.keys.into_values().collect(),
        }
    }
}
