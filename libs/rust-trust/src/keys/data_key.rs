//! Data keys: AES-256-GCM in the component, with a key that K18 wraps and opens (guideline 7.5; K18
//! LLD 4.1). Only keys of a component, not the rings of persons.

use std::time::Duration;

use aws_lc_rs::error::Unspecified;
use aws_lc_rs::hkdf::{HKDF_SHA256, Salt};
use base64::prelude::{BASE64_STANDARD, Engine as _};
use mycelvion_callctx::Call;
use mycelvion_contract::Problem;
use mycelvion_service::Input;
use mycelvion_wire::{KeyRef, Timestamp};
use serde::de::Error as _;
use serde::{Deserialize, Deserializer};
use serde_json::json;
use tokio::time::Instant;
use zeroize::Zeroizing;

use super::{Keys, cipher};

/// The length of a data key, and of an index.
const LENGTH: usize = 32;

/// How long a component may keep an opened data key (K18 LLD 4.1).
const HOLD: Duration = Duration::from_mins(5);

/// Why a data key does nothing.
#[derive(Debug, Clone, Copy, PartialEq, Eq, thiserror::Error)]
pub enum SealError {
    /// It has to be opened by K18 again.
    #[error("the data key was held for five minutes")]
    Expired,
    /// The sealed data was changed, or belongs to another place or key.
    #[error("sealed data cannot be opened")]
    Changed,
    /// A defect.
    #[error("the cipher does not work")]
    Cipher,
}

impl From<Unspecified> for SealError {
    fn from(_: Unspecified) -> Self {
        Self::Cipher
    }
}

/// Encrypts the data of one group of objects for at most five minutes. The key's name and its
/// wrapped form are stored with the data; the key itself is cleared when this ends.
pub struct DataKey {
    key: KeyRef,
    wrapped: Vec<u8>,
    plaintext: Zeroizing<Vec<u8>>,
    until: Instant,
}

/// The answer of K18 with a new data key.
#[derive(Deserialize)]
struct Created {
    key: KeyRef,
    #[serde(deserialize_with = "octets")]
    wrapped: Vec<u8>,
    #[serde(deserialize_with = "data_key")]
    plaintext: Zeroizing<Vec<u8>>,
}

/// The answer of K18 with a data key it has opened.
#[derive(Deserialize)]
struct Opened {
    #[serde(deserialize_with = "data_key")]
    plaintext: Zeroizing<Vec<u8>>,
    valid_until: Timestamp,
}

impl Keys {
    /// Creates a data key under the key of a purpose. The binding, e.g. the name of the table, must
    /// be given again to open it. K18 is asked on the component's own account.
    ///
    /// # Errors
    ///
    /// Returns a [`Problem`] when K18 gives none: `halted.keys` when it is silent or the key is
    /// halted.
    pub async fn new_data_key(
        &self,
        call: &Call,
        purpose: &str,
        binding: &str,
    ) -> Result<DataKey, Problem> {
        let order = json!({"purpose": purpose, "context": binding});
        let (call, order) = (call.on_own_account(), Input::new().json(&order));
        let until = Instant::now() + HOLD;
        let answer: Created = self.calls.call(&call, "wrap", order).await?;
        Ok(DataKey {
            key: answer.key,
            wrapped: answer.wrapped,
            plaintext: answer.plaintext,
            until,
        })
    }

    /// Lets K18 open a stored data key.
    ///
    /// # Errors
    ///
    /// Returns a [`Problem`] when K18 does not open it: `halted.keys` when it is silent or the key
    /// is halted.
    pub async fn open_data_key(
        &self,
        call: &Call,
        key: KeyRef,
        wrapped: Vec<u8>,
        binding: &str,
    ) -> Result<DataKey, Problem> {
        let text = BASE64_STANDARD.encode(&wrapped);
        let order = json!({"key": key, "wrapped": text, "context": binding});
        let (call, order) = (call.on_own_account(), Input::new().json(&order));
        let longest = Instant::now() + HOLD;
        let answer: Opened = self.calls.call(&call, "unwrap", order).await?;
        let left = answer.valid_until.since(Timestamp::now());
        Ok(DataKey {
            key,
            wrapped,
            plaintext: answer.plaintext,
            until: longest.min(Instant::now() + left.min(HOLD)),
        })
    }
}

impl DataKey {
    /// Returns the version of the key that opens this one.
    #[must_use]
    pub fn key(&self) -> &KeyRef {
        &self.key
    }

    /// Returns the wrapped form, which only K18 can open.
    #[must_use]
    pub fn wrapped(&self) -> &[u8] {
        &self.wrapped
    }

    /// Reports whether the key still works. A component that keeps one asks before it uses it.
    #[must_use]
    pub fn is_usable(&self) -> bool {
        self.current().is_ok()
    }

    /// Encrypts data. The place, e.g. table, row and field, is not secret but must be the same when
    /// the data is opened, so that nobody can move sealed data to another place.
    ///
    /// # Errors
    ///
    /// Returns [`SealError::Expired`] five minutes after K18 has given the key.
    pub fn seal(&self, data: &[u8], place: &str) -> Result<Vec<u8>, SealError> {
        Ok(cipher::seal(self.current()?, data, place)?)
    }

    /// Decrypts what [`DataKey::seal`] returned for the same place.
    ///
    /// # Errors
    ///
    /// Returns [`SealError::Expired`] five minutes after K18 has given the key, and
    /// [`SealError::Changed`] for data of another key or place.
    pub fn open(&self, sealed: &[u8], place: &str) -> Result<Zeroizing<Vec<u8>>, SealError> {
        cipher::open(self.current()?, sealed, place)
    }

    /// Returns a value by which something can be found whose text is not stored in the clear: the
    /// same text at the same place gives the same index, and without the key an index says nothing
    /// about its text. An index needs a data key of its own, one for everything that is searched
    /// together. A place has no NUL in it.
    ///
    /// # Errors
    ///
    /// Returns [`SealError::Expired`] five minutes after K18 has given the key.
    pub fn index(&self, text: &str, place: &str) -> Result<[u8; LENGTH], SealError> {
        let root = Salt::new(HKDF_SHA256, b"index").extract(self.current()?);
        let info = [place.as_bytes(), b"\0", text.as_bytes()];
        let mut index = [0; LENGTH];
        root.expand(&info, HKDF_SHA256)?.fill(&mut index)?;
        Ok(index)
    }

    /// Returns the key itself as long as it may be used.
    fn current(&self) -> Result<&[u8], SealError> {
        if Instant::now() < self.until {
            Ok(&self.plaintext)
        } else {
            Err(SealError::Expired)
        }
    }
}

/// Reads octets in Base64.
fn octets<'de, D: Deserializer<'de>>(source: D) -> Result<Vec<u8>, D::Error> {
    let text = Zeroizing::new(String::deserialize(source)?);
    let octets = BASE64_STANDARD.decode(&*text);
    // The library's own error would quote a character of the text.
    octets.map_err(|_| D::Error::custom("not Base64"))
}

/// Reads a data key and refuses one of another length.
fn data_key<'de, D: Deserializer<'de>>(source: D) -> Result<Zeroizing<Vec<u8>>, D::Error> {
    let key = Zeroizing::new(octets(source)?);
    if key.len() != LENGTH {
        let fault = format!("a data key of {} bytes", key.len());
        return Err(D::Error::custom(fault));
    }
    Ok(key)
}

#[cfg(test)]
#[cfg(feature = "local-kernel")]
mod tests;
