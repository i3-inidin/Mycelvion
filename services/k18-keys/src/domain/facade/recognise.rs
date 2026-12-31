//! The check that the key store still is the one that has the keys of this database (K18 LLD 4.4).
//! A store says the same about a key that it has destroyed and about one that it never had.

use mycelvion_contract::Cause;
use mycelvion_wire::KeyRef;

use super::Facade;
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
    /// signature goes nowhere, so the keys do this also when they are halted or locked.
    ///
    /// Only a signing key can tell: its public half is in the database, whereas a wrapping key of
    /// another store opens what it has wrapped itself.
    pub(super) async fn recognise_store(&self) -> Result<(), Refusal> {
        let rule = self.journal_rule()?;
        let target = Target::new(rule, None)?;
        let mut versions = Vec::new();
        for kind in rule.kinds() {
            versions.extend(self.table.newest(&target.key(kind)).await?);
        }
        if versions.is_empty() {
            let reason = format!("{} has no key that could show it", rule.purpose);
            return Err(Refusal::Store(reason.into()));
        }
        for version in versions {
            let mut record = Record::of(&own_call(), "probe");
            record.keys.push(version.reference.clone());
            let done = self.recognised(version, &record).await;
            self.noted(record, done).await?;
        }
        Ok(())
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
