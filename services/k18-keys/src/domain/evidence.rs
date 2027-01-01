//! The evidence chain of K13 as K18 needs it (K18 LLD 4.6, 4.8 and 6.2): what it takes over, what
//! stops when it does not, and what K18 finds there.

use std::sync::{PoisonError, RwLock};
use std::time::Duration;

use mycelvion_callctx::Pending;
use mycelvion_wire::{EvidenceRef, Hash, KeyRef, Timestamp};

use super::Refusal;
use super::destruction::Destruction;
use super::destruction_list::Found;
use super::lock_list::Lock;
use super::sections::{Loss, Proven, Section};

/// How long an entry of the journal waits for K13 at most. After that no key is used, because
/// nobody but K18 itself could prove it (I-03).
const PATIENCE: Duration = Duration::from_mins(15);

/// Takes into the evidence chain what K18 has to prove there, and finds it again.
pub trait Evidence: Send + Sync {
    /// Writes a section of the journal and returns its place in the chain. A repeat is harmless;
    /// another section with the same beginning is a conflict.
    fn take_over<'a>(&'a self, section: &'a Section) -> Pending<'a, Result<EvidenceRef, Refusal>>;

    /// Finds the sections that K13 has since a time or, without one, all of them, in their order.
    fn sections(&self, since: Option<Timestamp>) -> Pending<'_, Result<Vec<Proven>, Refusal>>;

    /// Writes that a database has lost the end of a chain and returns the place in K13. A repeat
    /// is a second entry that says the same.
    fn lost<'a>(&'a self, loss: &'a Loss) -> Pending<'a, Result<EvidenceRef, Refusal>>;

    /// Finds the losses that K13 knows since a time or, without one, all of them.
    fn losses(
        &self,
        since: Option<Timestamp>,
    ) -> Pending<'_, Result<Vec<(Loss, EvidenceRef)>, Refusal>>;

    /// Writes for which versions a destruction holds and returns the place in the chain. A repeat
    /// is harmless.
    fn destroyed<'a>(
        &'a self,
        destruction: &'a Destruction,
        versions: &'a [KeyRef],
    ) -> Pending<'a, Result<EvidenceRef, Refusal>>;

    /// Finds everything that was destroyed since a time or, without one, ever. Nothing is left out
    /// silently.
    fn destructions(&self, since: Option<Timestamp>) -> Pending<'_, Result<Found, Refusal>>;

    /// Writes that a version is locked for good and returns the place in the chain. A repeat is a
    /// second entry that says the same.
    fn locked<'a>(&'a self, lock: &'a Lock) -> Pending<'a, Result<EvidenceRef, Refusal>>;

    /// Finds the hashes of all versions that were locked since a time or, without one, ever.
    fn locks(&self, since: Option<Timestamp>) -> Pending<'_, Result<Vec<Hash>, Refusal>>;
}

/// What an instance knows about the entries that K13 has not taken over.
#[derive(Debug, Default, Clone, Copy)]
enum Known {
    #[default]
    Nothing,
    /// K13 has all of them.
    All,
    /// The oldest one is from this time.
    Since(Timestamp),
}

/// Stops the use of keys when entries wait too long for K13.
#[derive(Debug, Default)]
pub struct Backlog(RwLock<Known>);

impl Backlog {
    fn known(&self) -> Known {
        *self.0.read().unwrap_or_else(PoisonError::into_inner)
    }

    /// Keeps from when the oldest entry is that waits.
    pub fn note(&self, oldest: Option<Timestamp>) {
        let known = oldest.map_or(Known::All, Known::Since);
        *self.0.write().unwrap_or_else(PoisonError::into_inner) = known;
    }

    /// Returns how long the oldest entry has waited, or nothing while nobody knows.
    #[must_use]
    pub fn age(&self) -> Option<Duration> {
        match self.known() {
            Known::Nothing => None,
            Known::All => Some(Duration::ZERO),
            Known::Since(time) => Some(Timestamp::now().since(time)),
        }
    }

    /// Lets uses pass while K13 is near enough.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Evidence`] when it is not, and while nobody knows.
    pub fn check(&self) -> Result<(), Refusal> {
        let reason = match self.age() {
            Some(age) if age <= PATIENCE => return Ok(()),
            Some(age) => {
                let minutes = age.as_secs() / 60;
                format!("k13 has not taken over the journal for {minutes} minutes")
            }
            None => "nobody knows yet whether k13 has the journal".to_owned(),
        };
        Err(Refusal::Evidence(reason))
    }
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use mycelvion_wire::Timestamp;

    use super::Backlog;

    #[test]
    fn keys_stop_when_entries_wait_too_long() {
        let backlog = Backlog::default();
        assert_eq!(backlog.check().unwrap_err().code(), "halted.evidence");
        assert_eq!(backlog.age(), None);
        backlog.note(None);
        backlog.check().unwrap();
        assert_eq!(backlog.age(), Some(Duration::ZERO));
        let waits_for = |minutes| {
            let time = Timestamp::now().before(Duration::from_mins(minutes));
            backlog.note(Some(time));
            backlog.check()
        };
        waits_for(14).unwrap();
        let refused = waits_for(16).unwrap_err();
        assert_eq!(refused.code(), "halted.evidence");
        assert!(refused.to_string().contains("for 16 minutes"), "{refused}");
    }
}
