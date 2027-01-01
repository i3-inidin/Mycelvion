//! What still counts of a key that is locked for good (K18 LLD 4.7): its component learns which
//! versions these are, and whether K18 has made a signature.

use mycelvion_callctx::Call;
use mycelvion_jose_pq::PublicKey;
use mycelvion_wire::{Hash, Timestamp};

use super::Facade;
use crate::domain::Refusal;
use crate::domain::admission::Target;
use crate::domain::journal::Record;
use crate::domain::keys::{KeyVersion, Published};
use crate::domain::rules::Rule;
use crate::domain::signatures::{Claim, Entry};

/// A version that nobody may trust any more.
#[derive(Debug, Clone)]
pub struct LockedKey {
    /// Its public half.
    pub key: PublicKey,
    /// When K18 has locked it, or nothing while only a halt names it.
    pub locked_at: Option<Timestamp>,
}

impl Facade {
    /// Lists the locked versions of a purpose to the component that signs with it. That needs
    /// neither K13 nor an end of any halt.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Rule`], [`Refusal::Unknown`] for a purpose whose rule does not have it,
    /// or that the table cannot be read.
    pub async fn locked_keys(&self, call: &Call, purpose: &str) -> Result<Vec<LockedKey>, Refusal> {
        let found = self.list_locked(call, purpose).await;
        self.noted(Record::of(call, "getLockedKeys"), found).await
    }

    async fn list_locked(&self, call: &Call, purpose: &str) -> Result<Vec<LockedKey>, Refusal> {
        self.admission.confirming(call, purpose)?;
        let wanted = [purpose];
        let versions = self.table.published(Published::Purposes(&wanted)).await?;
        let is_locked = |version: &&KeyVersion| {
            version.locked_at.is_some() || self.admission.is_halted(&version.reference)
        };
        let mut locked = Vec::new();
        for version in versions.iter().filter(is_locked) {
            let key = version.public();
            let key = key.map_err(|error| Refusal::Defect(error.into()))?;
            locked.extend(key.map(|key| LockedKey {
                key,
                locked_at: version.locked_at,
            }));
        }
        Ok(locked)
    }

    /// Finds the entry of the call in which K18 has made exactly these signatures. Nothing means
    /// only that the journal has none: it can be too old, or lost with a restore. That needs
    /// neither K13 nor an end of any halt.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Rule`], [`Refusal::Unknown`] for a purpose whose rule does not have it,
    /// [`Refusal::Invalid`] when there is not one signature for each algorithm of the purpose,
    /// [`Refusal::Rate`], or that the journal cannot be read.
    pub async fn confirm(
        &self,
        call: &Call,
        purpose: &str,
        claims: Vec<Claim>,
    ) -> Result<Option<Entry>, Refusal> {
        let found = self.confirmed(call, purpose, claims).await;
        let record = Record::of(call, "confirmSignatures");
        self.noted(record, found).await
    }

    async fn confirmed(
        &self,
        call: &Call,
        purpose: &str,
        claims: Vec<Claim>,
    ) -> Result<Option<Entry>, Refusal> {
        let rule = self.admission.confirming(call, purpose)?;
        let claims = sorted(rule, claims)?;
        self.admission.count_question(call, rule)?;
        let outputs: Vec<&Hash> = claims.iter().map(|claim| &claim.signature).collect();
        let found = self.signatures.find(&outputs).await?;
        Ok(found.filter(|entry| entry.has_made(&claims)))
    }
}

/// Puts signatures in the order of the algorithms of the purpose, as the journal has them.
fn sorted(rule: &Rule, mut claims: Vec<Claim>) -> Result<Vec<Claim>, Refusal> {
    let target = Target::new(rule, None)?;
    let other = Refusal::Invalid("there must be exactly one signature for each algorithm");
    let mut sorted = Vec::new();
    for kind in rule.kinds() {
        let key = target.key(kind);
        let place = claims.iter().position(|claim| claim.key.key() == key);
        let Some(place) = place else {
            return Err(other);
        };
        sorted.push(claims.swap_remove(place));
    }
    if claims.is_empty() {
        Ok(sorted)
    } else {
        Err(other)
    }
}
