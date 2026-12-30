//! The facade: every use and every change of a key goes this way (K18 LLD 4.2). First the checks,
//! then an entry in the journal, then the key store, then another entry, and only then the answer.

mod attest;
mod create;
mod describe;
mod evidence;
mod proofs;
mod publish;
mod rotate;
mod sign;
mod upkeep;
mod wrap;

use std::sync::Arc;

use mycelvion_contract::with_causes;
use mycelvion_wire::{KeyRef, Timestamp};

use super::Refusal;
use super::admission::{Admission, Halts};
use super::evidence::Evidence;
use super::journal::{Journal, JournalRef, Outcome, Record};
use super::keys::{KeyTable, KeyVersion};
use super::rules::{Rule, Rules};
use super::sections::Sections;
use super::store::KeyStore;

use proofs::Proofs;

pub use create::CreateOrder;
pub use describe::Description;
pub use proofs::Health;
pub use sign::{SignOrder, Signature, Signed};
pub use wrap::{Opened, UnwrapOrder, WrapOrder, Wrapped};

/// What the facade works with.
pub struct Ports {
    /// The versions of all keys.
    pub table: Arc<dyn KeyTable>,
    /// The keys themselves.
    pub store: Arc<dyn KeyStore>,
    /// The journal of this instance.
    pub journal: Arc<dyn Journal>,
    /// The sections of all journals.
    pub sections: Arc<dyn Sections>,
    /// The evidence chain of K13.
    pub evidence: Arc<dyn Evidence>,
    /// The halts of K14.
    pub halts: Arc<dyn Halts>,
}

/// The only way to the keys of an installation.
pub struct Facade {
    admission: Admission,
    table: Arc<dyn KeyTable>,
    store: Arc<dyn KeyStore>,
    journal: Arc<dyn Journal>,
    sections: Arc<dyn Sections>,
    evidence: Arc<dyn Evidence>,
    proofs: Proofs,
}

impl Facade {
    /// Puts the facade together. It serves a purpose as soon as
    /// [`look_after_store`](Self::look_after_store) has seen its keys work and
    /// [`look_after_evidence`](Self::look_after_evidence) how far K13 is.
    #[must_use]
    pub fn new(rules: Rules, ports: Ports) -> Self {
        Self {
            proofs: Proofs::new(&rules),
            admission: Admission::new(rules, ports.halts),
            table: ports.table,
            store: ports.store,
            journal: ports.journal,
            sections: ports.sections,
            evidence: ports.evidence,
        }
    }

    /// Finds the version that a call names, or else the active one, and checks that neither a halt
    /// nor another key store stands in the way. Its state is still to be checked.
    async fn find(
        &self,
        rule: &Rule,
        key: &str,
        named: Option<&KeyRef>,
    ) -> Result<KeyVersion, Refusal> {
        let found = match named {
            Some(version) => self.table.version(version).await?,
            None => self.table.current(key, Timestamp::now()).await?,
        };
        let Some(version) = found else {
            // Without proof there is perhaps no key yet, which is no mistake of the caller.
            self.proofs.check(rule)?;
            let name = named.map_or(key, KeyRef::as_str);
            return Err(Refusal::Unknown(name.to_owned()));
        };
        if self.admission.is_halted(&version.reference) {
            return Err(Refusal::Halt(version.reference.to_string()));
        }
        if version.store != self.store.name() {
            let reason = format!("{} is in the store {}", version.reference, version.store);
            return Err(Refusal::Store(reason.into()));
        }
        Ok(version)
    }

    /// Writes an entry with what is known so far.
    async fn write(&self, record: &Record, result: Outcome) -> Result<JournalRef, Refusal> {
        let record = Record {
            result,
            ..record.clone()
        };
        self.journal.write(record).await
    }

    /// Lets a result pass, or writes why there is none. When that cannot be written either, the
    /// journal is the reason that the caller gets: nothing that was tried stays unknown. Only too
    /// many uses are not written one by one, because they would fill the journal.
    async fn noted<T>(&self, record: Record, done: Result<T, Refusal>) -> Result<T, Refusal> {
        let refusal = match done {
            Ok(result) => return Ok(result),
            Err(refusal @ (Refusal::Rate(_) | Refusal::Journal(_))) => return Err(refusal),
            Err(refusal) => refusal,
        };
        let record = Record {
            outputs: Vec::new(),
            result: refusal.outcome(),
            reason: Some(with_causes(&refusal)),
            ..record
        };
        self.journal.write(record).await?;
        Err(refusal)
    }
}

/// The refusal of a version that cannot do this in its state.
fn stopped(version: &KeyVersion, now: Timestamp) -> Refusal {
    let state = version.state(now).name();
    Refusal::State(format!("{} is {state}", version.reference))
}
