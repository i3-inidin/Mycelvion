//! What components may know about a key (K18 LLD 2).

use mycelvion_callctx::Call;
use mycelvion_wire::{KeyRef, Timestamp};

use super::Facade;
use crate::domain::Refusal;
use crate::domain::journal::Record;
use crate::domain::keys::KeyVersion;
use crate::domain::rings::Ring;
use crate::domain::rules::Rule;

/// A version with what the rule of its purpose says about it.
#[derive(Debug, Clone)]
pub struct Description {
    /// The version.
    pub version: KeyVersion,
    /// The ring it belongs to.
    pub ring: Option<Ring>,
    /// When the next version takes over.
    pub rotation_due: Option<Timestamp>,
}

impl Description {
    /// Describes a version by its rule.
    pub(super) fn new(rule: &Rule, version: KeyVersion) -> Self {
        let name = version.reference.key().split_once('/');
        let ring = rule.ring.and(name).and_then(|(purpose, name)| {
            // The keys of rings are only made with such names.
            Ring::of_key(purpose, name).ok()
        });
        let is_newest = version.replaced_at.is_none() && version.opens(Timestamp::now());
        let age = rule.rotation().filter(|_| is_newest);
        Self {
            ring,
            rotation_due: age.map(|age| version.active_from.after(age)),
            version,
        }
    }
}

impl Facade {
    /// Returns what is known about a version to a component that may do something with the keys of
    /// the purpose.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Rule`], [`Refusal::Unknown`], or that the table cannot be read.
    pub async fn describe(&self, call: &Call, version: &KeyRef) -> Result<Description, Refusal> {
        let found = self.described(call, version).await;
        self.noted(Record::of(call, "getKey"), found).await
    }

    async fn described(&self, call: &Call, version: &KeyRef) -> Result<Description, Refusal> {
        let caller = call.caller.as_deref().unwrap_or_default();
        let rule = self.admission.rules().of(version.purpose());
        let rule = rule.filter(|rule| rule.concerns(caller));
        let denied = || Refusal::Rule(format!("{caller} has nothing to do with {version}"));
        let rule = rule.ok_or_else(denied)?;
        let found = self.table.version(version).await?;
        let mut found = found.ok_or_else(|| Refusal::Unknown(version.to_string()))?;
        if found.locked_at.is_none() && self.admission.is_halted(version) {
            // The table does not know a lock that ends with the halt.
            found.locked_at = Some(Timestamp::now());
        }
        Ok(Description::new(rule, found))
    }
}
