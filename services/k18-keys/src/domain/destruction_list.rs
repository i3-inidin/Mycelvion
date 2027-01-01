//! The destruction list (K18 LLD 2 and 6.2): the evidence chain knows every key that is destroyed.
//! A database that was put back does not.

use mycelvion_callctx::Pending;
use mycelvion_wire::{Hash, Id, KeyRef};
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

/// The end of a ring whose data ends. It holds for all versions up to a number, also for those that
/// K18 did not know: a restore can have lost them, and another one can bring them back.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct End {
    /// The hash of the name that the references of the ring have before the version.
    pub ring: Hash,
    /// The last number.
    pub until: u32,
}

/// What the evidence chain says about a destruction.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Proven {
    /// Names the certificate.
    pub certificate: Id,
    /// How much is destroyed.
    pub subject: Extent,
    /// The hash of the reference of every version. Entries stay for good and the name of a ring has
    /// the pseudonym of its holder, so the names are not there. When a whole ring is destroyed, the
    /// versions that it had lost before are among them, because its end holds for them, too.
    /// It is there, also empty, when K18 knew of none.
    pub keys: Vec<Hash>,
    /// The end of the ring, when its data ends. An entry of an earlier version does not have it.
    #[serde(flatten)]
    pub end: Option<End>,
    /// Why.
    pub reason: Reason,
}

impl Proven {
    /// Says it about a certificate and the versions for which it holds.
    #[must_use]
    pub fn new(content: &Content, versions: &[KeyRef]) -> Self {
        Self {
            certificate: content.id.clone(),
            subject: match content.subject {
                Subject::Ring(_) => Extent::Ring,
                Subject::Key(_) => Extent::Key,
            },
            keys: versions.iter().map(hash).collect(),
            end: content.until.map(|until| End {
                ring: Hash::sha256(content.subject.key().as_bytes()),
                until,
            }),
            reason: content.reason,
        }
    }

    /// Reports whether it says for which keys it holds.
    #[must_use]
    pub fn names_keys(&self) -> bool {
        self.end.is_some() || !self.keys.is_empty()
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
    /// For a ring whose data ended, the last number for which that holds. An entry of an earlier
    /// version does not say it.
    pub until: Option<u32>,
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

    /// Reports whether a version is one that the list names, or one of a ring whose data has ended
    /// up to this number or a later one. Nobody needs to know the version for that.
    fn is_ended<'a>(&'a self, version: &'a KeyRef) -> Pending<'a, Result<bool, Refusal>>;

    /// Returns up to which number the data of the ring with this key has ended, by the list and by
    /// the certificates of this database. A new version needs a higher one.
    fn ended_until<'a>(&'a self, key: &'a str) -> Pending<'a, Result<Option<u32>, Refusal>>;
}

#[cfg(test)]
mod tests;
