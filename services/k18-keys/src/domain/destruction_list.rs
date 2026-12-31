//! The destruction list (K18 LLD 2 and 6.2): the evidence chain knows every key that is destroyed.
//! A database that was put back does not.

use mycelvion_callctx::Pending;
use mycelvion_wire::{Hash, Id, KeyRef, Malformed};
use serde::{Deserialize, Serialize};

use super::Refusal;
use super::comparison::{Look, Mark};
use super::destruction::{Content, Reason, Subject};
use super::rings::Ring;
use super::rules::Rule;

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

    /// Finds an extent by its name.
    #[must_use]
    pub fn parse(name: &str) -> Option<Self> {
        let mut all = [Self::Ring, Self::Key].into_iter();
        all.find(|extent| extent.name() == name)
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

/// What the list says about a version.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Listed {
    /// The certificate of its destruction.
    pub certificate: Id,
    /// How much of the key was destroyed.
    pub extent: Extent,
    /// Why.
    pub reason: Reason,
}

/// Versions that were destroyed once and are there again.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Returned {
    /// What the list says about them.
    pub listed: Listed,
    /// The versions, which all belong to one key.
    pub versions: Vec<KeyRef>,
    /// Whether all of them are locked.
    pub is_locked: bool,
}

/// Puts together what one order destroys: the versions of a key for which the list says the same.
/// Two orders for the same ring and the same certificate would be one, and the second one lost.
#[must_use]
pub fn joined(all: Vec<Returned>) -> Vec<Returned> {
    let mut joined: Vec<Returned> = Vec::new();
    for next in all {
        let key = next.versions.first().map(KeyRef::key);
        let same = joined
            .iter_mut()
            .find(|one| one.listed == next.listed && one.versions.first().map(KeyRef::key) == key);
        if let Some(one) = same {
            one.versions.extend(next.versions);
            one.versions.sort_by_key(KeyRef::version);
            one.is_locked &= next.is_locked;
        } else {
            joined.push(next);
        }
    }
    joined
}

/// What K18 does with something that is there again.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Repeat {
    /// It destroys it again.
    Destroy(Subject),
    /// It only locks it, and a person decides. The key was destroyed because somebody else may know
    /// it and not to end its data, which the restore has brought back sealed with this key.
    Lock,
}

impl Returned {
    /// Returns what K18 does with the versions. Whoever can write into the evidence chain must not
    /// have any other key destroyed, so there is an answer only for what K18 destroys by its rules:
    /// a ring, a version of its key, or a version that was replaced and that nobody needs.
    #[must_use]
    pub fn repeat(&self, rule: &Rule) -> Option<Repeat> {
        let Listed { extent, reason, .. } = self.listed;
        let subject = match (extent, &self.versions[..]) {
            (Extent::Ring, [version, ..]) => {
                let (_, name) = version.key().split_once('/')?;
                Subject::Ring(Ring::of_key(&rule.purpose, name).ok()?)
            }
            (Extent::Key, [version]) => Subject::Key(version.clone()),
            _ => return None,
        };
        let is_ring = matches!(subject, Subject::Ring(_));
        let is_possible = if rule.ring.is_some() {
            is_ring || !reason.ends_data()
        } else {
            !is_ring && rule.keep().is_some() && reason == Reason::Replacement
        };
        if !is_possible {
            None
        } else if reason == Reason::Compromise && !rule.signs() {
            Some(Repeat::Lock)
        } else {
            Some(Repeat::Destroy(subject))
        }
    }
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

    /// Lists what is there of these destructions and has no other certificate. Nothing is kept.
    fn found<'a>(&'a self, proven: &'a [Proven]) -> Pending<'a, Result<Vec<Returned>, Refusal>>;

    /// Lists the versions that have to be destroyed again.
    fn returned(&self) -> Pending<'_, Result<Vec<Returned>, Refusal>>;

    /// Reports whether the list has something about a certificate.
    fn knows<'a>(&'a self, certificate: &'a Id) -> Pending<'a, Result<bool, Refusal>>;

    /// Returns what the list says about a version. One that ended a whole ring to end its data
    /// counts more than the others, and of the same kind the first one.
    fn find<'a>(&'a self, version: &'a KeyRef) -> Pending<'a, Result<Option<Listed>, Refusal>>;
}

#[cfg(test)]
mod tests;
