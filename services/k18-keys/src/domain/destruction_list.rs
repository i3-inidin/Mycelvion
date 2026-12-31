//! The destruction list (K18 LLD 2 and 6.2): the evidence chain knows every key that is destroyed.
//! A database that was put back does not.

use mycelvion_callctx::Pending;
use mycelvion_wire::{Hash, Id, KeyRef, Malformed};
use serde::{Deserialize, Serialize};

use super::Refusal;
use super::comparison::{Look, Mark};
use super::destruction::{Content, Reason, Subject};

/// How much of a key is destroyed.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Extent {
    /// A ring with all versions, so nobody needs another one.
    Ring,
    /// One version, which others can follow.
    Key,
}

impl Extent {
    /// Returns the name in the contract.
    #[must_use]
    pub const fn name(self) -> &'static str {
        match self {
            Self::Ring => "ring",
            Self::Key => "key",
        }
    }
}

/// What the evidence chain says about a destruction.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Proven {
    /// Names the certificate.
    pub certificate: Id,
    /// How much is destroyed.
    pub subject: Extent,
    /// The hash of the reference of every version. Entries stay for good and the name of a ring has
    /// the pseudonym of its holder, so the names are not there.
    pub keys: Vec<Hash>,
    /// Why.
    pub reason: Reason,
}

impl Proven {
    /// Says it about a certificate.
    ///
    /// # Errors
    ///
    /// Returns [`Malformed`] when the key has no name of the right form.
    pub fn new(content: &Content) -> Result<Self, Malformed> {
        Ok(Self {
            certificate: content.id.clone(),
            subject: match content.subject {
                Subject::Ring(_) => Extent::Ring,
                Subject::Key(_) => Extent::Key,
            },
            keys: content.keys()?.iter().map(hash).collect(),
            reason: content.reason,
        })
    }
}

/// What was found in the evidence chain.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Found {
    /// The destructions.
    pub proven: Vec<Proven>,
    /// The certificates in entries of the first version of the type, which did not say what was
    /// destroyed.
    pub nameless: Vec<Id>,
}

/// Returns what the list has for a version.
#[must_use]
pub fn hash(reference: &KeyRef) -> Hash {
    Hash::sha256(reference.as_str().as_bytes())
}

/// Versions that were destroyed once and are there again.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Returned {
    /// The certificate of their destruction.
    pub certificate: Id,
    /// What was destroyed.
    pub subject: Subject,
    /// Why.
    pub reason: Reason,
    /// The versions.
    pub versions: Vec<KeyRef>,
}

/// Keeps beside the table of keys what the evidence chain knows and this database does not.
pub trait DestructionList: Send + Sync {
    /// Reads the mark of this database.
    fn look(&self) -> Pending<'_, Result<Look, Refusal>>;

    /// Keeps the destructions of which this database has no certificate, and moves the mark to the
    /// time at which it was read, both at once. Returns the new mark, or nothing when the database
    /// was put back since it was read. Then nothing is kept.
    fn keep<'a>(
        &'a self,
        look: &'a Look,
        proven: &'a [Proven],
    ) -> Pending<'a, Result<Option<Mark>, Refusal>>;

    /// Notes that an instance whose keys all work uses this database. Returns the new mark, or
    /// nothing when the database was put back since the mark was read.
    fn work_on<'a>(&'a self, mark: &'a Mark) -> Pending<'a, Result<Option<Mark>, Refusal>>;

    /// Lists the versions that have to be destroyed again.
    fn returned(&self) -> Pending<'_, Result<Vec<Returned>, Refusal>>;

    /// Reports whether the list has a version.
    fn has<'a>(&'a self, version: &'a KeyRef) -> Pending<'a, Result<bool, Refusal>>;
}

#[cfg(test)]
mod tests {
    use super::hash;
    use crate::domain::keys::reference;

    #[test]
    fn a_version_is_known_by_the_hash_of_its_reference() {
        let version = reference("k02.access-token/post-quantum", 1).unwrap();
        let expected = "sha256:585d19108d9328e252e59c862e6b1b9baf859ee34802d8be66e14c81e3d27fd6";
        assert_eq!(hash(&version).to_string(), expected);
    }
}
