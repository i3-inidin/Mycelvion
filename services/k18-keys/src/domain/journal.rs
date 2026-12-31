//! The journal: every use and every change of a key, in one hash chain per instance (K18 LLD 2 and
//! 4.6). It holds hashes and references, never content, key material or names.

use mycelvion_callctx::{Call, Pending};
use mycelvion_wire::{Hash, Id, KeyRef, Malformed, Pseudonym, Timestamp, canonical, read};
use serde::{Deserialize, Serialize};

use super::Refusal;

/// Writes the journal.
pub trait Journal: Send + Sync {
    /// Writes a record and returns where it is as soon as it is durable. Without that nothing
    /// happens with a key (I-03).
    fn write(&self, record: Record) -> Pending<'_, Result<JournalRef, Refusal>>;
}

/// Names an entry of the journal.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct JournalRef {
    /// The chain.
    pub instance: String,
    /// The place in the chain.
    pub sequence: u64,
    /// The hash of the entry.
    pub hash: Hash,
}

/// What became of a call.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Outcome {
    /// It passed the checks; the key is used only after this entry is durable.
    Requested,
    /// It is done.
    Ok,
    /// It is not allowed.
    Denied,
    /// It cannot be done now.
    Halted,
}

/// What happened, as the facade tells the journal.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Record {
    /// The name in the certificate of the component that asked, or K18 itself.
    pub caller: String,
    /// The person or service account behind the call.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub subject: Option<Pseudonym>,
    /// The run of the call.
    pub run: Id,
    /// The operation, as the contract names it.
    pub operation: String,
    /// The versions that were used or changed.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub keys: Vec<KeyRef>,
    /// For each version what it got: the hash to sign, or the hash of what it got.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub inputs: Vec<Hash>,
    /// For each version the hash of what it gave: a signature or a wrapped key.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub outputs: Vec<Hash>,
    /// What became of it.
    pub result: Outcome,
    /// Why it was denied or halted, or why a key was changed.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub reason: Option<String>,
}

impl Record {
    /// Starts the record of a call.
    #[must_use]
    pub fn of(call: &Call, operation: &str) -> Self {
        let caller = call.caller.as_deref().unwrap_or("anonymous");
        Self {
            caller: caller.to_owned(),
            subject: call.token.as_ref().map(|token| token.subject.clone()),
            run: call.run.clone(),
            operation: operation.to_owned(),
            keys: Vec::new(),
            inputs: Vec::new(),
            outputs: Vec::new(),
            result: Outcome::Requested,
            reason: None,
        }
    }
}

/// An entry as it is hashed.
#[derive(Serialize)]
struct Entry<'a> {
    #[serde(flatten)]
    link: Link,
    #[serde(flatten)]
    record: &'a Record,
}

/// The part of an entry that connects it with the one before.
#[derive(PartialEq, Eq, Serialize, Deserialize)]
struct Link {
    instance: String,
    sequence: u64,
    #[serde(skip_serializing_if = "Option::is_none")]
    previous: Option<Hash>,
    time: Timestamp,
}

/// An entry as the table keeps it. The text is exactly what was hashed, so that everybody can
/// compute the hash again.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Written {
    /// The place in the chain, from 1.
    pub sequence: u64,
    /// When it was written.
    pub time: Timestamp,
    /// The canonical JSON of the entry.
    pub text: String,
    /// The SHA-256 of the text.
    pub hash: Hash,
}

/// The end of the chain of one instance.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Chain {
    instance: String,
    /// The place and the hash of the last entry.
    last: Option<(u64, Hash)>,
}

/// A chain is not what was written.
#[derive(Debug, thiserror::Error)]
#[error("entry {sequence} of the journal of {instance}: {fault}")]
pub struct Broken {
    instance: String,
    sequence: u64,
    fault: &'static str,
}

impl Chain {
    /// Goes on with a chain after its last entry, or starts it.
    #[must_use]
    pub fn after(instance: &str, last: Option<(u64, Hash)>) -> Self {
        Self {
            instance: instance.to_owned(),
            last,
        }
    }

    /// Returns the name of the chain.
    #[must_use]
    pub fn instance(&self) -> &str {
        &self.instance
    }

    /// Returns the place of the last entry, or zero before the first one.
    #[must_use]
    pub fn length(&self) -> u64 {
        self.last.as_ref().map_or(0, |(sequence, _)| *sequence)
    }

    /// Returns the connection of the next entry with the last one.
    fn next(&self, time: Timestamp) -> Link {
        let (sequence, previous) = match &self.last {
            Some((sequence, hash)) => (sequence + 1, Some(hash.clone())),
            None => (1, None),
        };
        Link {
            instance: self.instance.clone(),
            sequence,
            previous,
            time,
        }
    }

    /// Makes the next entry and goes on to it.
    ///
    /// # Errors
    ///
    /// Returns [`Malformed`] when the record cannot be written as JSON.
    pub fn append(&mut self, record: &Record, time: Timestamp) -> Result<Written, Malformed> {
        let link = self.next(time);
        let sequence = link.sequence;
        let text = canonical(&Entry { link, record })?;
        let hash = Hash::sha256(&text);
        let text = String::from_utf8(text).map_err(|_| Malformed::new("journal entry"))?;
        self.last = Some((sequence, hash.clone()));
        Ok(Written {
            sequence,
            time,
            text,
            hash,
        })
    }

    /// Checks that an entry is the next one and unchanged, and goes on to it.
    ///
    /// # Errors
    ///
    /// Returns [`Broken`] when it is not.
    pub fn follow(&mut self, entry: &Written) -> Result<(), Broken> {
        let expected = self.next(entry.time);
        let link = read::<Link>(entry.text.as_bytes());
        let fault = if Hash::sha256(entry.text.as_bytes()) != entry.hash {
            "the text does not fit its hash"
        } else if link.is_err() {
            "the text is no entry"
        } else if link.is_ok_and(|link| link != expected) || entry.sequence != expected.sequence {
            "it does not follow the entry before it"
        } else {
            self.last = Some((entry.sequence, entry.hash.clone()));
            return Ok(());
        };
        Err(Broken {
            instance: self.instance.clone(),
            sequence: expected.sequence,
            fault,
        })
    }
}

#[cfg(test)]
mod tests;
