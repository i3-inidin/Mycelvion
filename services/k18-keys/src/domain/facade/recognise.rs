//! The check that the key store still is the one that has the keys of this database (K18 LLD 4.4).
//! A store says the same about a key that it has destroyed and about one that it never had.

use mycelvion_contract::Cause;
use mycelvion_wire::KeyRef;

use super::Facade;
use super::attest::JOURNAL;
use super::proofs::own_call;
use crate::domain::Refusal;
use crate::domain::admission::Target;
use crate::domain::journal::Record;
use crate::domain::keys::KeyVersion;

/// Why nothing is destroyed or created in the key store.
#[derive(Debug, thiserror::Error)]
#[error(
    "the key store does not show that it has the keys of this database, so nothing is destroyed or \
     created there: {key} does not work"
)]
struct Unrecognised {
    key: KeyRef,
    source: Cause,
}

impl Facade {
    /// Lets the newest keys of the journal work once, right before something changes in the key
    /// store. What it has shown earlier does not count, because it can be another one since. The
    /// signature goes nowhere, so the keys do this also when they are halted or locked. Returns
    /// `false` when the database has no such key yet, as at the first start.
    ///
    /// Only a signing key can tell: its public half is in the database, whereas a wrapping key of
    /// another store opens what it has wrapped itself.
    pub(super) async fn recognise_store(&self) -> Result<bool, Refusal> {
        let rule = self.journal_rule()?;
        let target = Target::new(rule, None)?;
        let mut versions = Vec::new();
        for kind in rule.kinds() {
            versions.extend(self.table.newest(&target.key(kind)).await?);
        }
        let is_known = !versions.is_empty();
        for version in versions {
            let mut record = Record::of(&own_call(), "probe");
            record.keys.push(version.reference.clone());
            let done = self.recognised(version, &record).await;
            self.noted(record, done).await?;
        }
        Ok(is_known)
    }

    /// Checks that the key store does not have a key of the journal from another database.
    /// Everything else that is there would get into this one as new, also a key that was locked for
    /// good. Only what this database has begun to create, before an instance ended, is its own.
    pub(super) async fn check_unclaimed(&self, version: &KeyRef) -> Result<(), Refusal> {
        if version.purpose() != JOURNAL
            || !self.store.has(version).await?
            || self.table.has_begun(version).await?
        {
            return Ok(());
        }
        let reason = format!(
            "the key store has {version} already, but not from this database: a new database needs \
             a new key store, and an old key store its own database"
        );
        Err(Refusal::Store(reason.into()))
    }

    async fn recognised(&self, version: KeyVersion, record: &Record) -> Result<(), Refusal> {
        self.check_store(&version)?;
        match self.try_out(&version, record).await {
            Err(Refusal::Store(source)) => {
                let key = version.reference;
                Err(Refusal::Store(Unrecognised { key, source }.into()))
            }
            done => done,
        }
    }
}
