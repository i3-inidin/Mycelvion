//! Data keys, wrapped for storage and opened again (K18 LLD 4.1 and 4.5).

use std::time::Duration;

use aws_lc_rs::rand;
use mycelvion_callctx::Call;
use mycelvion_wire::{Hash, KeyRef, Timestamp};
use zeroize::Zeroizing;

use super::{Facade, stopped};
use crate::domain::Refusal;
use crate::domain::admission::Target;
use crate::domain::journal::{JournalRef, Outcome, Record};
use crate::domain::keys::{Kind, State};
use crate::domain::rings::Ring;
use crate::domain::rules::Operation;

/// The length of a new data key.
const DATA_KEY: usize = 32;

/// How long a caller may keep an opened data key.
const VALID: Duration = Duration::from_mins(5);

/// What a caller wants to have wrapped.
pub struct WrapOrder {
    /// The purpose of the wrapping key.
    pub purpose: String,
    /// The ring, for a purpose with rings.
    pub ring: Option<Ring>,
    /// The caller's own data key. Without it there will be a new one.
    pub data_key: Option<Zeroizing<Vec<u8>>>,
    /// What has to be named again to open it.
    pub context: String,
}

/// A wrapped data key.
pub struct Wrapped {
    /// The version that opens it.
    pub key: KeyRef,
    /// The wrapped data key.
    pub wrapped: Vec<u8>,
    /// The data key itself, when it is new.
    pub plaintext: Option<Zeroizing<Vec<u8>>>,
    /// Where the journal has it.
    pub entry: JournalRef,
}

/// What a caller wants to have opened.
pub struct UnwrapOrder {
    /// The version that wrapped it.
    pub key: KeyRef,
    /// The wrapped data key.
    pub wrapped: Vec<u8>,
    /// What was named when it was wrapped.
    pub context: String,
}

/// An opened data key.
pub struct Opened {
    /// The data key itself.
    pub plaintext: Zeroizing<Vec<u8>>,
    /// Until when the caller may keep it.
    pub valid_until: Timestamp,
    /// Where the journal has it.
    pub entry: JournalRef,
}

impl Facade {
    /// Wraps a data key with the active version of a key.
    ///
    /// # Errors
    ///
    /// Returns the first check that fails (K18 LLD 4.3), [`Refusal::Unknown`] for a ring that
    /// nobody has created, or what the key store or the journal refuses.
    pub async fn wrap(&self, call: &Call, order: WrapOrder) -> Result<Wrapped, Refusal> {
        let mut record = Record::of(call, Operation::Wrap.name());
        let done = self.wrapped(call, order, &mut record).await;
        self.noted(record, done).await
    }

    async fn wrapped(
        &self,
        call: &Call,
        order: WrapOrder,
        record: &mut Record,
    ) -> Result<Wrapped, Refusal> {
        let operation = Operation::Wrap;
        let rule = self.admission.rule(call, operation, &order.purpose)?;
        let target = Target::new(rule, order.ring)?;
        self.admission.check(call, operation, &target)?;
        let key = target.key(Kind::Wrapping);
        let version = self.find(rule, &key, None).await?;
        let now = Timestamp::now();
        if version.state(now) != State::Active {
            return Err(stopped(&version, now));
        }
        self.proofs.check(rule)?;
        record.keys.push(version.reference.clone());
        self.write(record, Outcome::Requested).await?;
        let is_new = order.data_key.is_none();
        let data_key = order.data_key.map_or_else(new_data_key, Ok)?;
        let context = order.context.as_bytes();
        let wrapped = self.store.wrap(&version, &data_key, context).await?;
        record.outputs.push(Hash::sha256(&wrapped));
        let entry = self.write(record, Outcome::Ok).await?;
        Ok(Wrapped {
            key: version.reference,
            wrapped,
            plaintext: is_new.then_some(data_key),
            entry,
        })
    }

    /// Opens a wrapped data key with the version that wrapped it.
    ///
    /// # Errors
    ///
    /// Returns the first check that fails (K18 LLD 4.3), [`Refusal::Invalid`] when it does not
    /// open, or what the key store or the journal refuses.
    pub async fn unwrap(&self, call: &Call, order: UnwrapOrder) -> Result<Opened, Refusal> {
        let mut record = Record::of(call, Operation::Unwrap.name());
        let done = self.opened(call, &order, &mut record).await;
        self.noted(record, done).await
    }

    async fn opened(
        &self,
        call: &Call,
        order: &UnwrapOrder,
        record: &mut Record,
    ) -> Result<Opened, Refusal> {
        let operation = Operation::Unwrap;
        let rule = self.admission.rule(call, operation, order.key.purpose())?;
        let target = Target::of_key(rule, &order.key)?;
        self.admission.check(call, operation, &target)?;
        let key = target.key(Kind::Wrapping);
        let version = self.find(rule, &key, Some(&order.key)).await?;
        let now = Timestamp::now();
        if !version.opens(now) {
            return Err(stopped(&version, now));
        }
        self.proofs.check(rule)?;
        record.keys.push(version.reference.clone());
        record.inputs.push(Hash::sha256(&order.wrapped));
        self.write(record, Outcome::Requested).await?;
        let context = order.context.as_bytes();
        let plaintext = self.store.open(&version, &order.wrapped, context).await?;
        let entry = self.write(record, Outcome::Ok).await?;
        Ok(Opened {
            plaintext,
            valid_until: Timestamp::now().after(VALID),
            entry,
        })
    }
}

/// Makes a data key that nobody has seen before.
pub(super) fn new_data_key() -> Result<Zeroizing<Vec<u8>>, Refusal> {
    let mut data_key = Zeroizing::new(vec![0; DATA_KEY]);
    let filled = rand::fill(&mut data_key);
    filled.map_err(|error| Refusal::Defect(error.into()))?;
    Ok(data_key)
}
