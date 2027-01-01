//! The next version of a key (K18 LLD 4.7), and the operation with which a component asks for it.

use mycelvion_callctx::Call;
use mycelvion_wire::{KeyRef, Timestamp};

use super::create::at_once;
use super::{Description, Facade, stopped};
use crate::domain::Refusal;
use crate::domain::admission::Target;
use crate::domain::journal::{Outcome, Record};
use crate::domain::keys::{KeyVersion, State};
use crate::domain::rules::Operation;

impl Facade {
    /// Creates the version after another one for the component that rotates its key itself. Both
    /// sign, so that the component can change over when it is ready. When there is a later version
    /// that works, that one is the answer, so a repeat is safe.
    ///
    /// # Errors
    ///
    /// Returns the first check that fails (K18 LLD 4.3), [`Refusal::Unknown`], or what the key
    /// store or the journal refuses.
    pub async fn rotate(&self, call: &Call, version: &KeyRef) -> Result<Description, Refusal> {
        let mut record = Record::of(call, Operation::Rotate.name());
        record.keys.push(version.clone());
        let done = self.rotated(call, version, &mut record).await;
        self.noted(record, done).await
    }

    async fn rotated(
        &self,
        call: &Call,
        version: &KeyRef,
        record: &mut Record,
    ) -> Result<Description, Refusal> {
        let operation = Operation::Rotate;
        let rule = self.admission.rule(call, operation, version.purpose())?;
        let target = Target::of_key(rule, version)?;
        self.admission.check(call, operation, &target)?;
        self.proofs.check(rule)?;
        let unknown = || Refusal::Unknown(version.to_string());
        let number = version.version().ok_or_else(unknown)?;
        let newest = self.newest(version.key()).await?;
        if newest.reference.version() < Some(number) {
            return Err(unknown());
        }
        let is_out_of_use =
            newest.locked_at.is_some() || self.admission.is_halted(&newest.reference);
        let next = if is_out_of_use || newest.reference == *version {
            self.succeed(&newest, at_once(), record).await?
        } else {
            newest
        };
        Ok(Description::new(rule, next))
    }

    /// Returns the newest version of a key, also one that still waits for its time.
    pub(super) async fn newest(&self, key: &str) -> Result<KeyVersion, Refusal> {
        let newest = self.table.newest(key).await?;
        newest.ok_or_else(|| Refusal::Unknown(key.to_owned()))
    }

    /// Creates the version after the newest one, which takes over at a time. There is one next
    /// version for all, so whoever comes second gets the same. What they have created in the key
    /// store themselves stays there, and nobody ever uses it.
    pub(super) async fn succeed(
        &self,
        newest: &KeyVersion,
        active_from: Timestamp,
        record: &mut Record,
    ) -> Result<KeyVersion, Refusal> {
        let now = Timestamp::now();
        if newest.state(now) == State::Destroyed {
            return Err(stopped(newest, now));
        }
        let last = &newest.reference;
        let number = last.version().unwrap_or_default();
        let next = self.after(last.key(), number).await?;
        record.keys = vec![last.clone(), next.clone()];
        self.write(record, Outcome::Requested).await?;
        let created = match self.add(next, number, newest.kind, active_from).await {
            Err(Refusal::Exists(_)) => self.newest(last.key()).await?,
            created => created?,
        };
        record.keys = vec![last.clone(), created.reference.clone()];
        self.write(record, Outcome::Ok).await?;
        Ok(created)
    }
}
