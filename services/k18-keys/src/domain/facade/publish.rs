//! The verification keys that everybody may read (K18 LLD 4.1 and 4.7).

use mycelvion_callctx::{Pending, TokenKeys};
use mycelvion_contract::Cause;
use mycelvion_jose_pq::KeySet;
use mycelvion_wire::Timestamp;

use super::Facade;
use crate::domain::Refusal;
use crate::domain::admission::Target;
use crate::domain::keys::{KeyVersion, Published};
use crate::domain::rings::Ring;

/// The purpose of the keys that sign access tokens.
const ACCESS_TOKENS: &str = "k02.access-token";

impl Facade {
    /// Returns the verification keys of a purpose. For a purpose with rings the ring has to be
    /// named, because a list of all would be a list of people.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Unknown`] when there is no such key, [`Refusal::Store`] while it is not
    /// made yet, [`Refusal::Invalid`] when the ring does not fit the purpose, [`Refusal::Evidence`]
    /// while nobody knows what is destroyed, or that the table cannot be read.
    pub async fn verification_keys(
        &self,
        purpose: &str,
        ring: Option<Ring>,
    ) -> Result<KeySet, Refusal> {
        let rule = self.admission.rules().of(purpose);
        let unknown = || Refusal::Unknown(format!("a verification key of {purpose}"));
        let rule = rule.filter(|rule| rule.signs()).ok_or_else(unknown)?;
        let target = Target::new(rule, ring)?;
        self.admission.comparison().check(rule)?;
        // Asked before the table is read, because the key can be made in between.
        let served = self.proofs.check(rule);
        let mut versions = Vec::new();
        for kind in rule.kinds() {
            let key = target.key(kind);
            versions.extend(self.table.published(Published::Key(&key)).await?);
        }
        if versions.is_empty() {
            // K18 makes the key itself, so whoever asks too early has made no mistake.
            served?;
            return Err(unknown());
        }
        self.key_set(&versions)
    }

    /// Returns the verification keys of all purposes without rings.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Evidence`] while nobody knows what is destroyed, or that the table cannot
    /// be read.
    pub async fn all_verification_keys(&self) -> Result<KeySet, Refusal> {
        let rules = self.admission.rules().iter();
        let mut purposes = Vec::new();
        for rule in rules.filter(|rule| rule.signs() && rule.ring.is_none()) {
            // Without some of them the answer would look as if they did not exist.
            self.admission.comparison().check(rule)?;
            purposes.push(rule.purpose.as_str());
        }
        let wanted = Published::Purposes(&purposes);
        self.key_set(&self.table.published(wanted).await?)
    }

    /// Returns the versions that anybody should still trust. One that is halted is not among them.
    fn key_set(&self, versions: &[KeyVersion]) -> Result<KeySet, Refusal> {
        let now = Timestamp::now();
        let is_trusted = |each: &&KeyVersion| !self.admission.is_halted(&each.reference);
        let trusted = versions.iter().filter(is_trusted);
        let keys = trusted.filter_map(|version| version.verification_key(now).transpose());
        let keys: Result<Vec<_>, _> = keys.collect();
        let set = keys.and_then(KeySet::new);
        set.map_err(|error| Refusal::Defect(error.into()))
    }
}

impl TokenKeys for Facade {
    /// The access tokens that K18 checks are signed with keys of its own (K18 LLD 4.3).
    fn token_keys(&self) -> Pending<'_, Result<KeySet, Cause>> {
        Box::pin(async { Ok(self.verification_keys(ACCESS_TOKENS, None).await?) })
    }
}
