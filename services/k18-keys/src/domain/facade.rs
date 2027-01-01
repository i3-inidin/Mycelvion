//! The facade: every use and every change of a key goes this way (K18 LLD 4.2). First the checks,
//! then an entry in the journal, then the key store, then another entry, and only then the answer.

mod adopt;
mod attest;
mod compare;
mod confirm;
mod create;
mod describe;
mod destroy;
mod evidence;
mod numbers;
mod probe;
mod proofs;
mod publish;
mod recognise;
mod rotate;
mod sign;
mod upkeep;
mod wrap;

use std::sync::atomic::AtomicBool;
use std::sync::{Arc, RwLock};
use std::time::Duration;

use mycelvion_contract::with_causes;
use mycelvion_wire::{Id, KeyRef, Timestamp};

use super::Refusal;
use super::admission::{Admission, Halts};
use super::destruction::{Destructions, LegalHolds};
use super::destruction_list::DestructionList;
use super::evidence::Evidence;
use super::journal::{Journal, JournalRef, Outcome, Record};
use super::keys::{KeyTable, KeyVersion, State};
use super::lock_list::LockList;
use super::rules::{Rule, Rules};
use super::sections::Sections;
use super::signatures::Signatures;
use super::store::KeyStore;

use proofs::Proofs;

pub use confirm::LockedKey;
pub use create::CreateOrder;
pub use describe::Description;
pub use destroy::DestroyOrder;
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
    /// The signatures in all journals.
    pub signatures: Arc<dyn Signatures>,
    /// The destructions of keys.
    pub destructions: Arc<dyn Destructions>,
    /// The destructions that only the evidence chain knows.
    pub list: Arc<dyn DestructionList>,
    /// The locks that the evidence chain knows.
    pub locks: Arc<dyn LockList>,
    /// The evidence chain of K13.
    pub evidence: Arc<dyn Evidence>,
    /// The halts of K14.
    pub halts: Arc<dyn Halts>,
    /// The legal holds of K17.
    pub holds: Arc<dyn LegalHolds>,
    /// Gives the lowest number that a new version may have now.
    pub numbers: Numbers,
}

/// The source of the numbers of versions.
pub type Numbers = Box<dyn Fn() -> u32 + Send + Sync>;

/// The only way to the keys of an installation.
pub struct Facade {
    admission: Admission,
    table: Arc<dyn KeyTable>,
    store: Arc<dyn KeyStore>,
    journal: Arc<dyn Journal>,
    sections: Arc<dyn Sections>,
    signatures: Arc<dyn Signatures>,
    destructions: Arc<dyn Destructions>,
    list: Arc<dyn DestructionList>,
    locks: Arc<dyn LockList>,
    evidence: Arc<dyn Evidence>,
    holds: Arc<dyn LegalHolds>,
    numbers: Numbers,
    /// How long backups keep what is destroyed here.
    backups: Duration,
    proofs: Proofs,
    /// Whether K13 has refused a section, because it has another one with the same beginning.
    has_others: AtomicBool,
    /// Set while this instance knows which sections K13 has, whatever is wrong with the keys.
    knows_sections: AtomicBool,
    /// The certificates of what a restore has brought back and a person has to decide about.
    undecided: RwLock<Vec<Id>>,
    /// The version whose number is too far ahead of the clock.
    ahead: RwLock<Option<KeyRef>>,
}

impl Facade {
    /// Puts the facade together. Backups keep for some time what it has destroyed, which stands in
    /// every certificate. It serves a purpose as soon as
    /// [`look_after_store`](Self::look_after_store) has seen its keys work and
    /// [`look_after_evidence`](Self::look_after_evidence) how far K13 is; one whose keys can end
    /// also needs [`compare`](Self::compare).
    #[must_use]
    pub fn new(rules: Rules, backups: Duration, ports: Ports) -> Self {
        Self {
            proofs: Proofs::new(&rules),
            admission: Admission::new(rules, ports.halts),
            table: ports.table,
            store: ports.store,
            journal: ports.journal,
            sections: ports.sections,
            signatures: ports.signatures,
            destructions: ports.destructions,
            list: ports.list,
            locks: ports.locks,
            evidence: ports.evidence,
            holds: ports.holds,
            numbers: ports.numbers,
            backups,
            has_others: AtomicBool::default(),
            knows_sections: AtomicBool::default(),
            undecided: RwLock::default(),
            ahead: RwLock::default(),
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
        // Asked before the table is read, because the key can be made in between.
        let served = self.proofs.check(rule);
        let found = match named {
            Some(version) => self.table.version(version).await?,
            None => self.table.current(key, Timestamp::now()).await?,
        };
        // A destroyed key can be created again, so it is missing for a caller that names none.
        let is_there = |version: &KeyVersion| named.is_some() || version.destroyed_at.is_none();
        let Some(version) = found.filter(is_there) else {
            // Without proof there is perhaps no key yet, which is no mistake of the caller.
            served?;
            if let Some(version) = named
                && self.list.is_ended(version).await?
            {
                return Err(Refusal::Destroyed(version.to_string()));
            }
            let name = named.map_or(key, KeyRef::as_str);
            return Err(Refusal::Unknown(name.to_owned()));
        };
        if self.admission.is_halted(&version.reference) {
            return Err(Refusal::Halt(version.reference.to_string()));
        }
        self.check_store(&version)?;
        Ok(version)
    }

    /// Checks that a version is in the key store that the facade works with.
    fn check_store(&self, version: &KeyVersion) -> Result<(), Refusal> {
        if version.store == self.store.name() {
            Ok(())
        } else {
            let reason = format!("{} is in the store {}", version.reference, version.store);
            Err(Refusal::Store(reason.into()))
        }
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
    match version.state(now) {
        State::Destroyed => Refusal::Destroyed(version.reference.to_string()),
        state => Refusal::State(format!("{} is {}", version.reference, state.name())),
    }
}
