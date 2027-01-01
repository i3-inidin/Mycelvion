//! New keys (K18 LLD 4.1, 4.5 and 4.8): rings and keys that their component asks for, and the
//! first versions of the catalogue, which K18 creates itself.

use std::time::Duration;

use mycelvion_callctx::Call;
use mycelvion_wire::{KeyRef, Timestamp};

use super::attest::JOURNAL;
use super::{Description, Facade};
use crate::domain::Refusal;
use crate::domain::admission::Target;
use crate::domain::journal::{Outcome, Record};
use crate::domain::keys::{KeyVersion, Kind, State};
use crate::domain::rings::Ring;
use crate::domain::rules::Operation;

/// The most that the clocks of two instances differ.
const SKEW: Duration = Duration::from_secs(30);

/// Returns when a key has to take over that every instance uses at once.
pub(super) fn at_once() -> Timestamp {
    Timestamp::now().before(SKEW)
}

/// What a caller wants to have created.
#[derive(Debug, Clone)]
pub struct CreateOrder {
    /// The purpose of the key.
    pub purpose: String,
    /// The ring, for a purpose with rings.
    pub ring: Option<Ring>,
}

impl Facade {
    /// Creates a ring, or the key of a purpose that exists only on request.
    ///
    /// # Errors
    ///
    /// Returns the first check that fails (K18 LLD 4.3), [`Refusal::Exists`], or what the key
    /// store or the journal refuses.
    pub async fn create(&self, call: &Call, order: CreateOrder) -> Result<Description, Refusal> {
        let mut record = Record::of(call, Operation::Create.name());
        let done = self.created(call, order, &mut record).await;
        self.noted(record, done).await
    }

    async fn created(
        &self,
        call: &Call,
        order: CreateOrder,
        record: &mut Record,
    ) -> Result<Description, Refusal> {
        let operation = Operation::Create;
        let rule = self.admission.rule(call, operation, &order.purpose)?;
        let target = Target::new(rule, order.ring)?;
        self.admission.check(call, operation, &target)?;
        if rule.ring.is_some() {
            self.admission.comparison().check_new_ring()?;
        }
        self.proofs.check(rule)?;
        let kinds = rule.kinds();
        let [kind] = kinds[..] else {
            let reason = format!("{} has more than one key", rule.purpose);
            return Err(Refusal::Defect(reason.into()));
        };
        let version = self.start(&target.key(kind), kind, record).await?;
        Ok(Description::new(rule, version))
    }

    /// Creates the first version of a key, or the first after its destruction. It can be used at
    /// once, because nobody knows an earlier one.
    pub(super) async fn start(
        &self,
        key: &str,
        kind: Kind,
        record: &mut Record,
    ) -> Result<KeyVersion, Refusal> {
        let now = Timestamp::now();
        let last = self.table.current(key, now).await?;
        let last = match last.map(|last| (last.state(now), last.reference.version())) {
            None => 0,
            Some((State::Destroyed, Some(number))) => number,
            Some((State::Locked, _)) => {
                return Err(Refusal::State(format!("{key} is locked")));
            }
            Some(_) => return Err(Refusal::Exists(key.to_owned())),
        };
        let version = self.after(key, last).await?;
        record.keys.push(version.clone());
        self.check_unclaimed(&version).await?;
        self.write(record, Outcome::Requested).await?;
        let created = self.add(version, last, kind, at_once()).await?;
        self.write(record, Outcome::Ok).await?;
        Ok(created)
    }

    /// Creates a version in the key store and adds it to the table. In a wrong store it would be
    /// gone as soon as the right one is back, and a key of the journal would let that store pass
    /// for the right one. Before the first key of the journal nothing can show which it is, so
    /// there is no other key before it.
    pub(super) async fn add(
        &self,
        version: KeyRef,
        follows: u32,
        kind: Kind,
        active_from: Timestamp,
    ) -> Result<KeyVersion, Refusal> {
        if !self.recognise_store().await? && version.purpose() != JOURNAL {
            let reason = "the keys of the journal come first, because they show which store it is";
            return Err(Refusal::Store(reason.into()));
        }
        let created = self.store.create(&version, kind).await?;
        let version = KeyVersion {
            reference: version,
            kind,
            store: self.store.name().to_owned(),
            store_id: created.id,
            public_key: created.public_key,
            created: Timestamp::now(),
            active_from,
            replaced_at: None,
            locked_at: None,
            destroyed_at: None,
        };
        if self.table.add(&version, follows).await? {
            Ok(version)
        } else {
            Err(Refusal::Exists(version.reference.to_string()))
        }
    }
}
