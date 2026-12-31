//! What K18 does by itself for the whole installation (K18 LLD 4.6 to 4.8): it rotates the keys by
//! their age, deals with those that a halt names and destroys those that nobody needs any more. One
//! instance at a time does it for all.

use std::time::Duration;

use mycelvion_wire::{KeyRef, Timestamp};

use super::Facade;
use super::create::at_once;
use super::proofs::own_call;
use crate::domain::Refusal;
use crate::domain::destruction_list::Repeat;
use crate::domain::journal::{Outcome, Record};
use crate::domain::keys::{KeyVersion, Kind, State};
use crate::domain::rules::{Operation, Rule};

/// How long others know a new verification key before anything is signed with it.
const LEAD: Duration = Duration::from_hours(1);

impl Facade {
    /// Does what is due, when this instance keeps house and both the database and the key store
    /// answer. What fails is due again the next time.
    ///
    /// # Errors
    ///
    /// Returns the first thing that failed.
    pub async fn keep_house(&self) -> Result<(), Refusal> {
        let is_away = self.table.outage().is_some() || !self.proofs.store_answers();
        if is_away || !self.table.keeps_house().await? {
            return Ok(());
        }
        let retired = self.retire_halted().await;
        let followed = self.follow_undecided().await;
        let replaced = self.replace_due().await;
        let proven = if self.admission.comparison().is_open() {
            self.prove_locks().await
        } else {
            Ok(())
        };
        let cleared = self.clear_away().await;
        let done = retired.and(followed).and(replaced);
        done.and(proven).and(cleared)
    }

    /// Deals with the versions that a halt names.
    async fn retire_halted(&self) -> Result<(), Refusal> {
        let mut done = Ok(());
        for reference in self.admission.halted_keys() {
            done = done.and(self.retire(&reference).await);
        }
        done
    }

    /// Lets new data have a key although a person still decides about the last version.
    async fn follow_undecided(&self) -> Result<(), Refusal> {
        for (returned, repeat) in self.returned().await? {
            let is_waiting = repeat == Repeat::Lock && returned.is_locked;
            for reference in returned.versions.iter().filter(|_| is_waiting) {
                self.retire(reference).await?;
            }
        }
        Ok(())
    }

    /// Locks a halted signing key for good, because nobody can tell which signatures are its own.
    /// A wrapping key opens its data again after the halt, which would be lost otherwise. When no
    /// version of the key works any more, a new one does at once.
    async fn retire(&self, reference: &KeyRef) -> Result<(), Refusal> {
        let found = self.table.version(reference).await?;
        let Some(version) = found.filter(|version| version.destroyed_at.is_none()) else {
            return Ok(());
        };
        if version.kind != Kind::Wrapping && version.locked_at.is_none() {
            self.lock(reference, "a halt names it").await?;
        }
        let now = Timestamp::now();
        let current = self.table.current(reference.key(), now).await?;
        let works = current.is_some_and(|current| {
            current.state(now) == State::Active && !self.admission.is_halted(&current.reference)
        });
        let rule = self.admission.rules().of(reference.purpose());
        // Whoever rotates a key has to bind the next one to something first, so they ask for it.
        if works || rule.is_none_or(Rule::callers_rotate) {
            return Ok(());
        }
        let newest = self.newest(reference.key()).await?;
        self.renew(&newest, at_once()).await
    }

    /// Locks a version for good.
    pub(super) async fn lock(&self, reference: &KeyRef, reason: &str) -> Result<(), Refusal> {
        let mut record = Record::of(&own_call(), "lockKey");
        record.keys.push(reference.clone());
        record.reason = Some(reason.to_owned());
        let done = self.locked(reference, &record).await;
        self.noted(record, done).await
    }

    async fn locked(&self, reference: &KeyRef, record: &Record) -> Result<(), Refusal> {
        self.write(record, Outcome::Requested).await?;
        self.table.lock(reference, Timestamp::now()).await?;
        self.write(record, Outcome::Ok).await?;
        Ok(())
    }

    /// Creates the next version of every key that is old enough or whose newest version is locked.
    /// While nobody knows yet what is destroyed or locked, that goes only for keys that do not wait
    /// for the chain: a successor of another one could be a key that the chain calls destroyed. K13
    /// needs its own keys to answer.
    async fn replace_due(&self) -> Result<(), Refusal> {
        let now = Timestamp::now();
        let rules = self.admission.rules().iter();
        let latest: Vec<(&str, Timestamp)> = rules
            .filter(|rule| !rule.callers_rotate())
            .filter(|rule| self.admission.comparison().check(rule).is_ok())
            .filter_map(|rule| {
                let lead = if rule.signs() { LEAD } else { Duration::ZERO };
                let age = rule.rotation()?.saturating_sub(lead);
                Some((rule.purpose.as_str(), now.before(age)))
            })
            .collect();
        let due = self.table.due(&latest).await?;
        let mut done = Ok(());
        let is_same = |one: &KeyVersion, next: &KeyVersion| {
            one.reference.purpose() == next.reference.purpose()
        };
        for versions in due.chunk_by(is_same) {
            done = done.and(self.replace(versions).await);
        }
        done
    }

    /// Replaces versions of one purpose. What stops one of them stops the others, too.
    async fn replace(&self, versions: &[KeyVersion]) -> Result<(), Refusal> {
        for version in versions {
            let active_from = if version.locked_at.is_some() {
                // One that was still waiting leaves its time to the next one.
                version.active_from.max(at_once())
            } else if version.kind == Kind::Wrapping {
                at_once()
            } else {
                Timestamp::now().after(LEAD)
            };
            self.renew(version, active_from).await?;
        }
        Ok(())
    }

    /// Creates the version after the newest one.
    async fn renew(&self, newest: &KeyVersion, active_from: Timestamp) -> Result<(), Refusal> {
        let mut record = Record::of(&own_call(), Operation::Rotate.name());
        let done = self.succeed(newest, active_from, &mut record).await;
        self.noted(record, done).await?;
        let rule = self.admission.rules().of(newest.reference.purpose());
        if rule.is_some_and(|rule| self.proofs.check(rule).is_err()) {
            // It can be the key that its purpose waits for.
            self.proofs.hurry();
        }
        Ok(())
    }
}
