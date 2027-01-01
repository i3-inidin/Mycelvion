//! What was destroyed or locked for good stays so, also when the database was put back (K18 LLD
//! 6.2). Every instance compares it with the evidence chain, at its start and as long as it runs.

use std::sync::PoisonError;
use std::sync::atomic::Ordering;

use mycelvion_wire::{Id, KeyRef, Timestamp};

use super::proofs::own_call;
use super::{DestroyOrder, Facade};
use crate::domain::Refusal;
use crate::domain::comparison::{Look, Mark};
use crate::domain::destruction::Subject;
use crate::domain::destruction_list::{Extent, Repeat, Returned, hash, joined};
use crate::domain::journal::Record;
use crate::domain::keys::reference;
use crate::domain::rules::{Operation, Rule};

impl Facade {
    /// Compares the table of keys with the locks and the destructions in the evidence chain. What
    /// works again is locked at once, also during a halt. What was destroyed is then destroyed like
    /// everything else. Only after the first time does this instance use the keys that the chain
    /// can know something about. When K13 does not answer, it is enough that the database was just
    /// in use: the unit was only started again.
    ///
    /// # Errors
    ///
    /// Returns why the two could not be compared. An instance that has done it before goes on,
    /// unless its database was put back since.
    pub async fn compare(&self) -> Result<(), Refusal> {
        let comparison = self.admission.comparison();
        let before = (comparison.is_open(), comparison.is_done());
        let look = self.list.look().await?;
        comparison.begin(look.mark);
        // The sections of K13 are many, and the database that this instance knows has them.
        let adopts = !comparison.is_done() || self.has_others.load(Ordering::Relaxed);
        if adopts {
            self.knows_sections.store(false, Ordering::Relaxed);
        }
        let compared = self.take_up(&look, adopts).await;
        match &compared {
            Ok(mark) => {
                comparison.note(*mark);
                if adopts {
                    self.has_others.store(false, Ordering::Relaxed);
                }
            }
            Err(refusal) if refusal.is_silence() => {
                if !self.is_something_left().await? {
                    comparison.assume(&look);
                }
            }
            // The database can answer the next time, and nothing new is known.
            Err(Refusal::Journal(_)) => {}
            // An entry that cannot be used is an answer, too, and no reason to go on.
            Err(_) => comparison.doubt(),
        }
        if before != (comparison.is_open(), comparison.is_done()) {
            // The purposes that have waited for this get their chance now.
            self.proofs.hurry();
            self.look_after_store().await;
        }
        let goes_on = compared.is_err() && comparison.is_open();
        if goes_on
            && let Some(mark) = &look.mark
            && let Some(mark) = self.list.work_on(mark).await?
        {
            comparison.go_on(mark);
        }
        compared.map(|_| ())
    }

    /// Reports whether something works here that the last comparisons have found in the chain.
    async fn is_something_left(&self) -> Result<bool, Refusal> {
        let returned = self.returned().await?;
        let is_there = returned.iter().any(|(what, repeat)| is_left(what, repeat));
        Ok(is_there || !self.locks.returned(&[]).await?.is_empty())
    }

    /// Lists what is there again and what K18 does with each.
    pub(super) async fn returned(&self) -> Result<Vec<(Returned, Repeat)>, Refusal> {
        let mut listed = Vec::new();
        for returned in self.list.returned().await? {
            listed.push(self.ended(returned).await?);
        }
        let mut found = Vec::new();
        for returned in joined(listed) {
            let repeat = self.repeat(&returned)?;
            found.push((returned, repeat));
        }
        Ok(found)
    }

    /// Returns what K18 does with something that is there again. What it does not destroy by its
    /// rules has no place in the chain, so nothing at all is done then.
    fn repeat(&self, returned: &Returned) -> Result<Repeat, Refusal> {
        let purpose = returned.versions.first().map(KeyRef::purpose);
        let rule = purpose.and_then(|purpose| self.admission.rules().of(purpose));
        let repeat = rule.and_then(|rule| returned.repeat(rule));
        repeat.ok_or_else(|| {
            let certificate = &returned.listed.certificate;
            let what = "has destroyed what k18 never does";
            Refusal::Evidence(format!("k13 says that {certificate} {what}"))
        })
    }

    /// Looks for a later destruction that was to end the data of the whole ring. It then holds for
    /// a version, too, that was destroyed before it for another reason. Destroying a ring leaves no
    /// version out, so the list has all numbers up to the last one.
    async fn ended(&self, returned: Returned) -> Result<Returned, Refusal> {
        let mut last = returned.versions.last().cloned();
        while let Some(version) = last {
            let Some(listed) = self.list.find(&version).await? else {
                break;
            };
            if listed.extent == Extent::Ring && listed.reason.ends_data() {
                return Ok(Returned { listed, ..returned });
            }
            last = version.version().and_then(|number| {
                let next = reference(version.key(), number + 1);
                next.ok()
            });
        }
        Ok(returned)
    }

    fn note_undecided(&self, certificates: Vec<Id>) {
        let known = self.undecided.write();
        *known.unwrap_or_else(PoisonError::into_inner) = certificates;
    }

    /// Names the certificates about which a person has to decide.
    #[must_use]
    pub fn undecided(&self) -> Option<String> {
        let undecided = self.undecided.read();
        let undecided = undecided.unwrap_or_else(PoisonError::into_inner);
        let names: Vec<&str> = undecided.iter().map(Id::as_str).collect();
        let what = "a restore has brought back keys that somebody else may know. They are locked, \
            and a person decides about their data (K18 LLD 4.8). Certificates";
        (!names.is_empty()).then(|| format!("{what}: {}", names.join(", ")))
    }

    /// Takes up what the chain knows and the database does not, and returns the new mark.
    async fn take_up(&self, look: &Look, adopts: bool) -> Result<Mark, Refusal> {
        let locked = self.lock_again(look.since_locks()).await;
        // An entry about a key that cannot be used must not stop the journal: this instance can be
        // the one that hands it over for all.
        let mut adopted = Ok(());
        if adopts {
            adopted = self.adopt_sections(look.since_sections()).await;
            let knows = adopted.is_ok();
            self.knows_sections.store(knows, Ordering::Relaxed);
        }
        both(locked, adopted)?;
        let found = self.evidence.destructions(look.since()).await?;
        for certificate in &found.nameless {
            let is_here = self.destructions.find(certificate).await?.is_some();
            if !is_here && !self.list.knows(certificate).await? {
                let reason = format!("k13 does not say what {certificate} has destroyed");
                return Err(Refusal::Evidence(reason));
            }
        }
        // The list keeps nothing that cannot be used, so a new version of the program that knows
        // the entry goes on without it.
        for named in self.list.found(&found.proven).await? {
            self.repeat(&named)?;
        }
        let mark = self.list.keep(look, &found.proven).await?;
        let mark = mark.ok_or_else(|| {
            let reason = "the database was put back during the comparison";
            Refusal::Evidence(reason.to_owned())
        })?;
        for (returned, repeat) in self.returned().await? {
            match repeat {
                Repeat::Destroy(subject) => self.destroy_again(returned, subject).await?,
                Repeat::Lock => self.lock_all(&returned).await?,
            }
        }
        let still = self.returned().await?;
        if let Some((left, _)) = still.iter().find(|(what, repeat)| is_left(what, repeat)) {
            let reason = format!(
                "a key of {} is destroyed and works",
                left.listed.certificate
            );
            return Err(Refusal::Defect(reason.into()));
        }
        let undecided = still.into_iter().map(|(what, _)| what.listed.certificate);
        self.note_undecided(undecided.collect());
        Ok(mark)
    }

    /// Locks what the chain calls locked and what works here. A halt locks only keys that sign, so
    /// the chain can say it about no others. The data of a wrapping key would not open any more.
    /// The list keeps nothing that cannot be used.
    async fn lock_again(&self, since: Option<Timestamp>) -> Result<(), Refusal> {
        let locked = self.evidence.locks(since).await?;
        let returned = self.locks.returned(&locked).await?;
        let signs = |version: &KeyRef| {
            let rule = self.admission.rules().of(version.purpose());
            rule.is_some_and(Rule::signs)
        };
        if let Some(other) = returned.iter().find(|version| !signs(version)) {
            let purpose = other.purpose();
            let reason = format!("k13 says that a key of {purpose} is locked, which does not sign");
            return Err(Refusal::Evidence(reason));
        }
        self.locks.add(&locked).await?;
        for version in returned {
            let reason = "it was locked before the database was put back";
            self.lock(&version, reason).await?;
        }
        Ok(())
    }

    /// Lets the evidence chain know every lock that it does not have yet. A lock does not wait for
    /// that, because a key that somebody else may know must stop at once.
    pub(super) async fn prove_locks(&self) -> Result<(), Refusal> {
        for lock in self.locks.unproven().await? {
            self.evidence.locked(&lock).await?;
            self.locks.add(&[hash(&lock.version)]).await?;
        }
        Ok(())
    }

    /// Begins another destruction of what a restore has brought back. Nobody asks for legal holds:
    /// that was done before the first one. The instance that keeps house finishes it.
    async fn destroy_again(&self, returned: Returned, subject: Subject) -> Result<(), Refusal> {
        let versions: Vec<u32> = returned
            .versions
            .iter()
            .filter_map(KeyRef::version)
            .collect();
        let mut order = DestroyOrder {
            subject,
            reason: returned.listed.reason,
            request: returned.listed.certificate,
            hold_checked: None,
        };
        let mut record = Record::of(&own_call(), Operation::Destroy.name());
        record.keys = returned.versions;
        let begun = self.begin(&order, &mut record).await;
        let begun = self.noted(record.clone(), begun).await?;
        let is_there = |version| begun.content.versions.contains(version);
        if !versions.iter().all(is_there) {
            // The list can learn of a version later than of the others. The order for those has the
            // name of the certificate already, so this one needs a name of its own.
            order.request = Id::generate();
            let begun = self.begin(&order, &mut record).await;
            self.noted(record, begun).await?;
        }
        Ok(())
    }

    /// Locks the versions of a key that opens data and that somebody else may know. The instance
    /// that keeps house creates a new version for new data.
    async fn lock_all(&self, returned: &Returned) -> Result<(), Refusal> {
        if !returned.is_locked {
            for version in &returned.versions {
                let reason = "somebody else may know it, and a restore has brought it back";
                self.lock(version, reason).await?;
            }
        }
        Ok(())
    }

    /// Returns the first version from a number on that was never destroyed or locked. A database
    /// that was put back has forgotten the later ones, and a reference must not mean two keys.
    pub(super) async fn unused(&self, key: &str, from: u32) -> Result<KeyRef, Refusal> {
        let mut number = from;
        loop {
            let version = reference(key, number);
            let version = version.map_err(|error| Refusal::Defect(error.into()))?;
            let is_known = self.list.find(&version).await?.is_some();
            if !is_known && !self.locks.has(&version).await? {
                return Ok(version);
            }
            number += 1;
        }
    }
}

/// Returns the first failure that is no silence, or the first one: whoever only hears silence may
/// go on with a database that was just in use.
fn both(one: Result<(), Refusal>, other: Result<(), Refusal>) -> Result<(), Refusal> {
    match (one, other) {
        (Err(one), Err(other)) if one.is_silence() => Err(other),
        (one, other) => one.and(other),
    }
}

/// Reports whether something works that the chain calls destroyed. What waits for a person is
/// locked and does not.
fn is_left(returned: &Returned, repeat: &Repeat) -> bool {
    !(returned.is_locked && *repeat == Repeat::Lock)
}
