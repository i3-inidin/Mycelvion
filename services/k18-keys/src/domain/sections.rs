//! The sections of the journal, which K13 takes over as a whole (K18 LLD 4.6).

use mycelvion_callctx::Pending;
use mycelvion_jose_pq::SignatureSet;
use mycelvion_wire::{EvidenceRef, Hash, Id, Malformed, Timestamp, canonical};
use serde::{Deserialize, Serialize};

use super::Refusal;
use super::journal::{Broken, Chain, Written};

/// The entries of a full section.
pub const FULL: u32 = 1000;

/// The type of its entry in the evidence chain, which is also in what K18 signs.
pub const KIND: &str = "k18.journal.section";

/// Entries of a chain that follow each other.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Section {
    /// Names the section for K13, so that a repeat is harmless.
    pub id: Id,
    /// What it says.
    pub content: Content,
    /// When its last entry was written.
    pub time: Timestamp,
    /// Set as soon as K18 has signed it.
    pub is_signed: bool,
}

/// What a section says. The hash of its last entry stands for all entries up to it.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Content {
    /// The chain.
    pub instance: String,
    /// The place of its first entry.
    pub from: u64,
    /// The place of its last entry.
    pub to: u64,
    /// The hash of its last entry.
    pub last_hash: Hash,
}

impl Content {
    /// Reports whether the name of the chain can stand for two chains. A number was given again
    /// after a restore, before every chain got a name of its own.
    #[must_use]
    pub fn has_old_name(&self) -> bool {
        let number = self.instance.strip_prefix("k18-");
        number.is_some_and(|number| number.bytes().all(|digit| digit.is_ascii_digit()))
    }
}

/// The content with its type, so that nobody takes the signature for something else.
#[derive(Serialize)]
struct Statement<'a> {
    #[serde(rename = "type")]
    kind: &'static str,
    #[serde(flatten)]
    content: &'a Content,
}

impl Section {
    /// Follows entries from the end of the section before them and makes a section of them, or
    /// nothing when there are none.
    ///
    /// # Errors
    ///
    /// Returns [`Broken`] when an entry is not what was written.
    pub fn of(mut chain: Chain, entries: &[Written]) -> Result<Option<Self>, Broken> {
        for entry in entries {
            chain.follow(entry)?;
        }
        let ends = entries.first().zip(entries.last());
        Ok(ends.map(|(first, last)| Self {
            id: Id::generate(),
            content: Content {
                instance: chain.instance().to_owned(),
                from: first.sequence,
                to: last.sequence,
                last_hash: last.hash.clone(),
            },
            time: last.time,
            is_signed: false,
        }))
    }

    /// Returns what K18 signs.
    ///
    /// # Errors
    ///
    /// Returns [`Malformed`] when it cannot be written as JSON.
    pub fn statement(&self) -> Result<Vec<u8>, Malformed> {
        canonical(&Statement {
            kind: KIND,
            content: &self.content,
        })
    }
}

/// A section that K13 has.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Proven {
    /// What it says.
    pub content: Content,
    /// Where K13 has it.
    pub place: EvidenceRef,
}

/// A section that K13 has and of which the database does not know that.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Missed {
    /// The section.
    pub proven: Proven,
    /// The hash that the database has for its last entry, if it has that one.
    pub hash: Option<Hash>,
    /// The place and the hash of the last entry that the database has of the chain.
    pub end: Option<(u64, Hash)>,
}

/// The end of a chain that K13 knows and that a database has lost.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Loss {
    /// The chain.
    pub instance: String,
    /// The place of the last entry that is still there, or zero when nothing is.
    pub last: u64,
    /// Its hash.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub last_hash: Option<Hash>,
    /// The last place that a section in K13 names. It can be before the last entry that is there
    /// when the number of the chain was given again.
    pub known: u64,
}

impl Missed {
    /// Reports whether the database has the end of the section.
    #[must_use]
    pub fn is_here(&self) -> bool {
        self.hash.as_ref() == Some(&self.proven.content.last_hash)
    }

    /// Reports whether the chain ends before the section does.
    #[must_use]
    pub fn is_lost(&self) -> bool {
        let end = self.end.as_ref().map_or(0, |(last, _)| *last);
        end < self.proven.content.to
    }

    /// Reports whether the number of the chain was given again, and K13 knows an earlier life.
    #[must_use]
    pub fn is_another_life(&self) -> bool {
        self.proven.content.has_old_name() && self.hash.is_some() && !self.is_here()
    }
}

impl Loss {
    /// Reports whether this loss, which K13 knows already, says all that another one would say.
    #[must_use]
    pub fn covers(&self, other: &Self) -> bool {
        let is_same_end = self.last == other.last && self.last_hash == other.last_hash;
        self.instance == other.instance && is_same_end && self.known >= other.known
    }
}

/// Keeps the sections beside the journal.
pub trait Sections: Send + Sync {
    /// Lists the chains that need another section, each as it was at the end of its last one: their
    /// next entry is older than a time, or there are enough entries for a full section.
    fn due(&self, before: Timestamp) -> Pending<'_, Result<Vec<Chain>, Refusal>>;

    /// Returns the entries that follow the end of a chain, at most those of a full section.
    fn entries<'a>(&'a self, chain: &'a Chain) -> Pending<'a, Result<Vec<Written>, Refusal>>;

    /// Adds a section, unless there is one for its entries.
    fn add<'a>(&'a self, section: &'a Section) -> Pending<'a, Result<(), Refusal>>;

    /// Lists sections that K13 has not taken over, the first of each chain first.
    fn waiting(&self) -> Pending<'_, Result<Vec<Section>, Refusal>>;

    /// Notes the signature of a section.
    fn signed<'a>(
        &'a self,
        id: &'a Id,
        signature: &'a SignatureSet,
    ) -> Pending<'a, Result<(), Refusal>>;

    /// Notes where K13 has a section.
    fn taken_over<'a>(
        &'a self,
        id: &'a Id,
        evidence: &'a EvidenceRef,
    ) -> Pending<'a, Result<(), Refusal>>;

    /// Returns when the oldest entry was written that K13 has not taken over.
    fn oldest(&self) -> Pending<'_, Result<Option<Timestamp>, Refusal>>;

    /// Finds out which sections of K13 the database does not count as taken over, in their order,
    /// and what it has of their chains. Those whose entries have gone because they are old are not
    /// among them.
    fn missed<'a>(&'a self, known: &'a [Proven]) -> Pending<'a, Result<Vec<Missed>, Refusal>>;

    /// Notes that K13 has a section whose entries are all here. It takes the place of others that
    /// were made of them and that K13 does not have.
    fn adopt<'a>(&'a self, proven: &'a Proven) -> Pending<'a, Result<(), Refusal>>;

    /// Notes that the entry about a loss stands for what K13 does not have of a chain.
    fn give_up<'a>(
        &'a self,
        loss: &'a Loss,
        place: &'a EvidenceRef,
    ) -> Pending<'a, Result<(), Refusal>>;

    /// Removes the first section of every chain with its entries when it ended before a time and
    /// K13 has it, and nothing follows it that K13 does not have. Returns how many entries these
    /// were.
    fn remove(&self, before: Timestamp) -> Pending<'_, Result<u64, Refusal>>;
}

#[cfg(test)]
mod tests {
    use mycelvion_wire::{Hash, Id};

    use super::{Content, Loss, Section};
    use crate::domain::journal::Chain;

    #[test]
    fn without_entries_there_is_no_section() {
        let chain = Chain::after("k18-1", None);
        assert_eq!(Section::of(chain, &[]).unwrap(), None);
    }

    #[test]
    fn a_chain_with_a_number_can_be_another_one() {
        let has_old_name = |instance: String| {
            let content = Content {
                instance,
                from: 1,
                to: 2,
                last_hash: Hash::sha256(b"2"),
            };
            content.has_old_name()
        };
        assert!(has_old_name("k18-12".to_owned()));
        assert!(!has_old_name(format!("k18-{}", Id::generate())));
    }

    #[test]
    fn a_second_restore_can_lose_more() {
        let loss = |last: u64, known| Loss {
            instance: "k18-1".to_owned(),
            last,
            last_hash: (last > 0).then(|| Hash::sha256(&last.to_be_bytes())),
            known,
        };
        assert!(loss(5, 9).covers(&loss(5, 9)));
        assert!(loss(5, 9).covers(&loss(5, 7)));
        for other in [loss(5, 10), loss(4, 9), loss(0, 9)] {
            assert!(!loss(5, 9).covers(&other), "{other:?}");
        }
    }
}
