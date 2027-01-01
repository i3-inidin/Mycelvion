//! What an instance knows about its database (K18 LLD 6.2). One that was put back lacks what the
//! evidence chain knows, so no key that it can call destroyed or locked is used before the two were
//! compared.

use std::sync::{PoisonError, RwLock};
use std::time::Duration;

use mycelvion_wire::Timestamp;

use super::Refusal;
use super::rules::Rule;

/// How much is read again each time: the clocks of the database and of K13 differ, and an entry can
/// take its time.
const OVERLAP: Duration = Duration::from_hours(1);

/// What a database says about itself, by its own clock. A backup has the times from before it was
/// made.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Mark {
    /// Up to when it was compared with the chain.
    pub until: Timestamp,
    /// When an instance whose keys all work has used it last.
    pub running: Timestamp,
}

impl Mark {
    fn is_before(&self, other: &Self) -> bool {
        self.until < other.until || self.running < other.running
    }
}

/// The mark of a database, as it was read.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Look {
    /// When, by the clock of the database.
    pub now: Timestamp,
    /// The mark, or nothing when the database was never compared.
    pub mark: Option<Mark>,
    /// Up to when the locks of the chain were read, or nothing when all of them are to be read. A
    /// program that did not know them has left this time where it was.
    pub locks: Option<Timestamp>,
    /// The same for the sections of the journal.
    pub sections: Option<Timestamp>,
    /// Whether the time of the comparison has come. One that has not was written while the clock
    /// was wrong.
    pub is_past: bool,
    /// Whether the database was just in use, so that this is hardly a backup.
    pub is_fresh: bool,
}

impl Look {
    /// Returns the time from which the database can lack destructions, or nothing when it can lack
    /// all of them.
    #[must_use]
    pub fn since(&self) -> Option<Timestamp> {
        let mark = self.mark.filter(|_| self.is_past);
        mark.map(|mark| mark.until.before(OVERLAP))
    }

    /// Returns the time from which the database can lack locks, or nothing when it can lack all of
    /// them.
    #[must_use]
    pub fn since_locks(&self) -> Option<Timestamp> {
        self.locks.map(|time| time.before(OVERLAP))
    }

    /// Returns the time from which the database can lack sections of the journal, or nothing when
    /// it can lack all of them.
    #[must_use]
    pub fn since_sections(&self) -> Option<Timestamp> {
        self.sections.map(|time| time.before(OVERLAP))
    }
}

/// Whether the keys of an instance may work.
#[derive(Debug, Default)]
pub struct Comparison(RwLock<State>);

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
enum State {
    /// Nothing is known since the start.
    #[default]
    New,
    /// The database was put back while the instance ran, or K13 has said something that cannot be
    /// used. Only a comparison helps.
    Doubtful,
    /// The database was just in use, but nobody has compared it since the start.
    Assumed(Mark),
    /// It was compared.
    Done(Mark),
}

impl Comparison {
    /// Takes the mark of the database. When it is before the one that this instance knows, the
    /// database was put back, and nothing counts any more.
    pub fn begin(&self, mark: Option<Mark>) {
        let mut state = self.0.write().unwrap_or_else(PoisonError::into_inner);
        if let State::Assumed(known) | State::Done(known) = *state
            && mark.is_none_or(|mark| mark.is_before(&known))
        {
            *state = State::Doubtful;
        }
    }

    /// Lets the keys work although K13 does not answer, when the database was just in use: the
    /// unit was only started again. An instance that has a reason to doubt it knows better.
    pub fn assume(&self, look: &Look) {
        let mut state = self.0.write().unwrap_or_else(PoisonError::into_inner);
        if let (State::New, Some(mark), true) = (*state, look.mark, look.is_fresh) {
            *state = State::Assumed(mark);
        }
    }

    /// Takes back what was assumed, because K13 has answered and the answer cannot be used. An
    /// instance that has compared its database once goes on with it.
    pub fn doubt(&self) {
        let mut state = self.0.write().unwrap_or_else(PoisonError::into_inner);
        if matches!(*state, State::New | State::Assumed(_)) {
            *state = State::Doubtful;
        }
    }

    /// Notes that it is done, and where the mark is now.
    pub fn note(&self, mark: Mark) {
        *self.0.write().unwrap_or_else(PoisonError::into_inner) = State::Done(mark);
    }

    /// Notes where the mark is, because the instance goes on with the database.
    pub fn go_on(&self, mark: Mark) {
        let mut state = self.0.write().unwrap_or_else(PoisonError::into_inner);
        if let State::Assumed(known) | State::Done(known) = &mut *state {
            *known = mark;
        }
    }

    fn state(&self) -> State {
        *self.0.read().unwrap_or_else(PoisonError::into_inner)
    }

    /// Reports whether this instance has compared since its start.
    #[must_use]
    pub fn is_done(&self) -> bool {
        matches!(self.state(), State::Done(_))
    }

    /// Reports whether all keys may work.
    #[must_use]
    pub fn is_open(&self) -> bool {
        matches!(self.state(), State::Assumed(_) | State::Done(_))
    }

    /// Lets the keys of a purpose pass that nobody can have destroyed or locked, and all of them
    /// once nothing can be missing.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Evidence`] for the others.
    pub fn check(&self, rule: &Rule) -> Result<(), Refusal> {
        if !rule.waits_for_chain() || self.is_open() {
            return Ok(());
        }
        let purpose = &rule.purpose;
        let reason = format!("nobody knows yet which keys of {purpose} are destroyed or locked");
        Err(Refusal::Evidence(reason))
    }

    /// Lets a ring be created once the two were compared. That the database was just in use is not
    /// enough: the chain can call the number ended that the ring would get, and the next comparison
    /// would destroy it together with new data.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Evidence`] before that.
    pub fn check_new_ring(&self) -> Result<(), Refusal> {
        if self.is_done() {
            return Ok(());
        }
        let reason = "nobody knows yet which rings have ended, so none is created";
        Err(Refusal::Evidence(reason.to_owned()))
    }
}

#[cfg(test)]
mod tests;
