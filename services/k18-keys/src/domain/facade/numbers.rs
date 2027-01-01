//! The numbers of versions, which come from the time (K18 LLD 4.7), so that a database that was put
//! back does not give one away twice.

use std::sync::PoisonError;

use mycelvion_contract::with_causes;
use mycelvion_wire::KeyRef;
use tracing::warn;

use super::Facade;
use super::attest::JOURNAL;
use crate::domain::Refusal;
use crate::domain::keys::reference;

/// How far a number may be ahead of the clock, in minutes. Clocks of instances differ by seconds,
/// and versions that follow each other quickly take a few numbers more.
const AHEAD: u32 = 60;

/// How many minutes before now the end of a ring stops when K18 knows no later version. A ring that
/// is made at the same moment gets a higher number on every instance, so the end does not hold for
/// it: in whole minutes, two are always more than one, and the clocks differ by less.
const MARGIN: u32 = 2;

impl Facade {
    /// Returns the reference of the version after another one, or of the first one (0). A database
    /// that was put back has forgotten the later ones, and a reference must not mean two keys. So
    /// the number comes from the time, and it is none that was ever destroyed or locked.
    ///
    /// Only the first keys of the journal begin with 1. By their names K18 sees that a key store
    /// belongs to another database, and no backup is older than they are.
    pub(super) async fn after(&self, key: &str, last: u32) -> Result<KeyRef, Refusal> {
        let is_first_of_all = last == 0 && key.split('/').next() == Some(JOURNAL);
        let ended = self.list.ended_until(key).await?.unwrap_or_default();
        let mut number = last.max(ended) + 1;
        if !is_first_of_all {
            number = number.max((self.numbers)());
        }
        loop {
            let version = reference(key, number);
            let version = version.map_err(|error| Refusal::Defect(error.into()))?;
            let is_known = self.list.is_ended(&version).await?;
            if !is_known && !self.locks.has(&version).await? {
                return Ok(version);
            }
            number += 1;
        }
    }

    /// Returns up to which number the end of a ring holds whose versions these are.
    pub(super) fn bound(&self, known: &[KeyRef]) -> u32 {
        let highest = known.iter().filter_map(KeyRef::version).max();
        let now = (self.numbers)().saturating_sub(MARGIN);
        highest.unwrap_or_default().max(now)
    }

    /// Looks whether a version has a number that the clock has not reached yet. As long as that is
    /// so, the next versions of its key only count on, and a restore can repeat their numbers. This
    /// is only a notice, so its failure stops nothing and leaves what was known.
    pub(super) async fn look_at_numbers(&self) {
        let highest = match self.table.highest().await {
            Ok(highest) => highest,
            Err(refusal) => {
                let error = with_causes(&refusal);
                warn!(error, "nobody knows whether a number is ahead of the clock");
                return;
            }
        };
        let limit = (self.numbers)().saturating_add(AHEAD);
        let ahead = highest.filter(|version| version.version() > Some(limit));
        let known = self.ahead.write();
        *known.unwrap_or_else(PoisonError::into_inner) = ahead;
    }

    /// Returns what is wrong with the numbers or the clock, if anything is.
    #[must_use]
    pub fn early_number(&self) -> Option<String> {
        let ahead = self.ahead.read();
        let ahead = ahead.unwrap_or_else(PoisonError::into_inner);
        ahead.as_ref().map(|version| {
            format!(
                "{version} has a number that is more than an hour ahead of the clock: this clock \
                 is behind, or another one was ahead. Until the clock gets there, a restore can \
                 give numbers of this key away twice (K18 LLD 4.7)"
            )
        })
    }
}
