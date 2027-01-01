//! The destruction of keys with proof (K18 LLD 4.8): what is destroyed and why, how far it is, and
//! what its certificate says.

use std::fmt;

use mycelvion_callctx::{Call, Pending};
use mycelvion_jose_pq::SignatureSet;
use mycelvion_wire::{EvidenceRef, Id, KeyRef, Malformed, Timestamp, canonical};
use serde::{Deserialize, Serialize};

use super::Refusal;
use super::keys::reference;
use super::rings::Ring;

/// Who vouches for a destruction. That is the facade, as long as no key store does it itself.
pub const GRADE: &str = "N2";

/// The type of what K18 signs, so that nobody takes the signature for something else.
const TYPE: &str = "k18.destruction";

/// What is destroyed.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum Subject {
    /// A ring, with all versions of its key.
    Ring(Ring),
    /// One version of a key.
    Key(KeyRef),
}

impl Subject {
    /// Reads what its `Display` writes. Only the version of a key has an `@`.
    ///
    /// # Errors
    ///
    /// Returns [`Malformed`] for every other text.
    pub fn parse(text: &str) -> Result<Self, Malformed> {
        if text.contains('@') {
            KeyRef::parse(text).map(Self::Key)
        } else {
            Ring::parse(text).map(Self::Ring)
        }
    }

    /// Returns the purpose.
    #[must_use]
    pub fn purpose(&self) -> &str {
        match self {
            Self::Ring(ring) => ring.purpose(),
            Self::Key(version) => version.purpose(),
        }
    }

    /// Returns the name of the key, as its references have it before the version.
    #[must_use]
    pub fn key(&self) -> String {
        match self {
            Self::Ring(ring) => ring.key(),
            Self::Key(version) => version.key().to_owned(),
        }
    }

    /// Returns what a certificate has to be about to prove the end of this: the same, and for a
    /// version of a ring also the whole ring.
    #[must_use]
    pub fn proven_by(&self) -> Vec<Self> {
        let ring = match self {
            Self::Ring(_) => None,
            Self::Key(version) => version.key().split_once('/'),
        };
        let ring = ring.and_then(|(purpose, name)| Ring::of_key(purpose, name).ok());
        let mut subjects = vec![self.clone()];
        subjects.extend(ring.map(Self::Ring));
        subjects
    }

    /// Reports whether a version of this key is meant.
    #[must_use]
    pub fn covers(&self, version: &KeyRef) -> bool {
        match self {
            Self::Ring(_) => true,
            Self::Key(named) => named == version,
        }
    }
}

impl fmt::Display for Subject {
    /// Writes the identifier of the ring or the reference of the version.
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Ring(ring) => fmt::Display::fmt(ring, formatter),
            Self::Key(version) => fmt::Display::fmt(version, formatter),
        }
    }
}

/// Why something is destroyed.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Reason {
    /// Somebody has asked for the erasure of the data about them.
    DataSubjectErasure,
    /// The data is as old as it may get.
    RetentionEnd,
    /// Somebody else may know the key.
    Compromise,
    /// Nobody needs this version any more, because a later one has taken over.
    Replacement,
}

impl Reason {
    const ALL: [Self; 4] = [
        Self::DataSubjectErasure,
        Self::RetentionEnd,
        Self::Compromise,
        Self::Replacement,
    ];

    /// Returns the name in the contract.
    #[must_use]
    pub const fn name(self) -> &'static str {
        match self {
            Self::DataSubjectErasure => "data_subject_erasure",
            Self::RetentionEnd => "retention_end",
            Self::Compromise => "compromise",
            Self::Replacement => "replacement",
        }
    }

    /// Finds a reason by its name.
    #[must_use]
    pub fn parse(name: &str) -> Option<Self> {
        Self::ALL.into_iter().find(|reason| reason.name() == name)
    }

    /// Reports whether data is to end with the key, which a legal hold forbids (K17 LLD 3.1).
    #[must_use]
    pub const fn ends_data(self) -> bool {
        matches!(self, Self::DataSubjectErasure | Self::RetentionEnd)
    }

    /// Returns the reasons that a certificate may have to prove an end for this reason. The end of
    /// data needs one that says so: after a restore nothing else ends it again.
    #[must_use]
    pub fn proven_by(self) -> Vec<Self> {
        let proves = |reason: &Self| reason.ends_data() || !self.ends_data();
        Self::ALL.into_iter().filter(proves).collect()
    }
}

/// A destruction, and what proves it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Destruction {
    /// What the certificate says.
    pub content: Content,
    /// The run of the call that has asked for it.
    pub run: Id,
    /// The signature set of K18 over the content.
    pub signature: Option<SignatureSet>,
    /// Where the evidence chain has it.
    pub evidence: Option<EvidenceRef>,
}

/// What a certificate says, and what K18 signs.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Content {
    /// Names the certificate.
    pub id: Id,
    /// What is destroyed.
    #[serde(flatten)]
    pub subject: Subject,
    /// The versions of the key that are destroyed.
    pub versions: Vec<u32>,
    /// Why.
    pub reason: Reason,
    /// The process that it belongs to.
    pub request: Id,
    /// When it was accepted. Since then nobody can use the versions.
    pub requested: Timestamp,
    /// When the key store had destroyed all of them.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub executed: Option<Timestamp>,
    /// From when on no backup has them either.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub backup_free_from: Option<Timestamp>,
    /// Who vouches for it.
    pub grade: &'static str,
}

/// The content with its type.
#[derive(Serialize)]
struct Statement<'a> {
    #[serde(rename = "type")]
    kind: &'static str,
    #[serde(flatten)]
    content: &'a Content,
}

impl Content {
    /// Returns how far the destruction is, as the contract names it.
    #[must_use]
    pub fn state(&self, now: Timestamp) -> &'static str {
        match (self.executed, self.backup_free_from) {
            (None, _) => "requested",
            (Some(_), Some(time)) if time <= now => "complete",
            (Some(_), _) => "executed",
        }
    }

    /// Returns the references of the versions.
    ///
    /// # Errors
    ///
    /// Returns [`Malformed`] when the key has no name of the right form.
    pub fn keys(&self) -> Result<Vec<KeyRef>, Malformed> {
        let key = self.subject.key();
        let versions = self.versions.iter();
        versions.map(|version| reference(&key, *version)).collect()
    }

    /// Returns what K18 signs.
    ///
    /// # Errors
    ///
    /// Returns [`Malformed`] when it cannot be written as JSON.
    pub fn statement(&self) -> Result<Vec<u8>, Malformed> {
        canonical(&Statement {
            kind: TYPE,
            content: self,
        })
    }
}

/// Keeps the destructions beside the table of keys.
pub trait Destructions: Send + Sync {
    /// Finds a destruction by the name of its certificate.
    fn find<'a>(&'a self, id: &'a Id) -> Pending<'a, Result<Option<Destruction>, Refusal>>;

    /// Finds what a process has asked for before.
    fn asked<'a>(
        &'a self,
        subject: &'a Subject,
        request: &'a Id,
    ) -> Pending<'a, Result<Option<Destruction>, Refusal>>;

    /// Finds the newest destruction of one of these, for one of these reasons, that names a
    /// version, whoever has asked for it.
    fn newest<'a>(
        &'a self,
        subjects: &'a [Subject],
        reasons: &'a [Reason],
        version: &'a KeyRef,
    ) -> Pending<'a, Result<Option<Destruction>, Refusal>>;

    /// Adds a destruction and locks its versions at the same moment, unless its process has asked
    /// for the same before.
    fn begin<'a>(&'a self, destruction: &'a Destruction) -> Pending<'a, Result<(), Refusal>>;

    /// Notes that the versions are destroyed, also in the table of keys, and returns what is known
    /// then. As for the two notes below, the first one counts.
    fn executed<'a>(
        &'a self,
        id: &'a Id,
        executed: Timestamp,
        backup_free_from: Timestamp,
    ) -> Pending<'a, Result<Destruction, Refusal>>;

    /// Notes the signature, and returns what is known then.
    fn signed<'a>(
        &'a self,
        id: &'a Id,
        signature: &'a SignatureSet,
    ) -> Pending<'a, Result<Destruction, Refusal>>;

    /// Notes where the evidence chain has the destruction, and returns what is known then.
    fn proven<'a>(
        &'a self,
        id: &'a Id,
        evidence: &'a EvidenceRef,
    ) -> Pending<'a, Result<Destruction, Refusal>>;

    /// Lists destructions from before a time that the evidence chain does not have, the oldest
    /// first. Of many only the first ones are there.
    fn unfinished(&self, before: Timestamp) -> Pending<'_, Result<Vec<Destruction>, Refusal>>;
}

/// Knows the legal holds of K17.
pub trait LegalHolds: Send + Sync {
    /// Returns the components whose data about somebody is kept by a hold. Without an answer nobody
    /// knows, which is an error.
    fn holders<'a>(
        &'a self,
        call: &'a Call,
        person: &'a str,
    ) -> Pending<'a, Result<Vec<String>, Refusal>>;
}

#[cfg(test)]
mod tests;
