//! The destruction of rings on request, and of versions that nobody needs any more (K18 LLD 4.8).
//! What is accepted is locked at once and then done step by step. Every step can be repeated, so
//! another instance goes on where one has stopped.

use std::time::Duration;

use mycelvion_callctx::Call;
use mycelvion_wire::{Id, KeyRef, Malformed, Timestamp};

use super::Facade;
use super::proofs::own_call;
use crate::domain::Refusal;
use crate::domain::admission::Target;
use crate::domain::destruction::{Content, Destruction, GRADE, Reason, Subject};
use crate::domain::journal::{Outcome, Record};
use crate::domain::rings::Ring;
use crate::domain::rules::Operation;

/// How long only the instance that has accepted a destruction works on it.
const HEAD_START: Duration = Duration::from_mins(1);

/// What a caller wants to have destroyed.
pub struct DestroyOrder {
    /// The ring, or one version of its key.
    pub subject: Subject,
    /// Why.
    pub reason: Reason,
    /// The process that it belongs to. A repeat for the same one destroys nothing more.
    pub request: Id,
    /// When the caller has asked K17 for legal holds.
    pub hold_checked: Option<Timestamp>,
}

impl DestroyOrder {
    /// Checks what the reason needs.
    fn check(&self) -> Result<(), Refusal> {
        if !self.reason.ends_data() {
            Ok(())
        } else if matches!(self.subject, Subject::Key(_)) {
            Err(Refusal::Invalid("data ends only with its whole ring"))
        } else if self.hold_checked.is_none() {
            Err(Refusal::Invalid("hold_checked is missing"))
        } else {
            Ok(())
        }
    }
}

impl Facade {
    /// Destroys a ring, or one version of its key. From the answer on nobody can use it. The
    /// certificate says how far it is; what does not work now is done later by the instance that
    /// keeps house. When nothing is left to destroy, it is the certificate that ended it, or a new
    /// one for a ring whose versions went one by one.
    ///
    /// # Errors
    ///
    /// Returns the first check that fails (K18 LLD 4.3), [`Refusal::Unknown`] when there never was
    /// such a ring or key, [`Refusal::LegalHold`], that K17 does not answer, or that the journal
    /// cannot be written.
    pub async fn destroy(&self, call: &Call, order: DestroyOrder) -> Result<Destruction, Refusal> {
        let mut record = Record::of(call, Operation::Destroy.name());
        let done = self.destroyed(call, &order, &mut record).await;
        self.noted(record, done).await
    }

    async fn destroyed(
        &self,
        call: &Call,
        order: &DestroyOrder,
        record: &mut Record,
    ) -> Result<Destruction, Refusal> {
        let (operation, subject) = (Operation::Destroy, &order.subject);
        let rule = self.admission.rule(call, operation, subject.purpose())?;
        order.check()?;
        let target = match subject {
            Subject::Ring(ring) => Target::new(rule, Some(ring.clone())),
            Subject::Key(version) => Target::of_key(rule, version),
        };
        self.admission.check(call, operation, &target?)?;
        let known = self.destructions.asked(subject, &order.request).await?;
        if let Some(known) = known {
            return Ok(known);
        }
        let key = subject.key();
        let left = self.table.left(&key).await?.into_iter();
        let left = left.map(|version| version.reference);
        record.keys = left.filter(|version| subject.covers(version)).collect();
        let is_gone = record.keys.is_empty();
        if is_gone || order.reason.ends_data() {
            // The end of data holds for all versions of a ring, also for those that went before.
            record.keys = self.table.all(&key).await?;
            record.keys.retain(|version| subject.covers(version));
        }
        let Some(last) = record.keys.last() else {
            return Err(Refusal::Unknown(subject.to_string()));
        };
        if is_gone && let Some(known) = self.ended(order, last).await? {
            return Ok(known);
        }
        if let (true, Subject::Ring(ring)) = (order.reason.ends_data(), subject) {
            self.check_holds(call, ring).await?;
        }
        let begun = self.begin(order, record).await?;
        let id = begun.content.id.clone();
        match self.finish(begun, record).await {
            // The instance that keeps house goes on with it. The caller learns how far it is.
            Err(refusal) if !matches!(refusal, Refusal::Journal(_)) => self.known(&id).await,
            done => done,
        }
    }

    /// Finds the certificate of something of which nothing is left: somebody else has had it
    /// destroyed, or a restore has lost who it was. Only one that says that data ends proves the
    /// end of data. There is none when a ring, or its versions one by one, went because somebody
    /// else may know them. The ring then gets another one, which names all its versions.
    async fn ended(
        &self,
        order: &DestroyOrder,
        last: &KeyRef,
    ) -> Result<Option<Destruction>, Refusal> {
        let subjects = order.subject.proven_by();
        let reasons = order.reason.proven_by();
        let newest = self.destructions.newest(&subjects, &reasons, last);
        newest.await
    }

    /// Asks K17 whether a legal hold keeps the data of a ring (K17 LLD 3.1). Without an answer the
    /// ring stays.
    async fn check_holds(&self, call: &Call, ring: &Ring) -> Result<(), Refusal> {
        let holders = self.holds.holders(call, ring.holder()).await?;
        let component = ring.component();
        if holders.iter().any(|holder| holder == component) {
            let reason = format!("a legal hold keeps the data of {component} behind {ring}");
            Err(Refusal::LegalHold(reason))
        } else {
            Ok(())
        }
    }

    /// Locks the versions that the record names, for good.
    pub(super) async fn begin(
        &self,
        order: &DestroyOrder,
        record: &mut Record,
    ) -> Result<Destruction, Refusal> {
        record.reason = Some(order.reason.name().to_owned());
        self.write(record, Outcome::Requested).await?;
        let content = Content {
            id: Id::generate(),
            subject: order.subject.clone(),
            versions: record.keys.iter().filter_map(KeyRef::version).collect(),
            reason: order.reason,
            request: order.request.clone(),
            requested: Timestamp::now(),
            executed: None,
            backup_free_from: None,
            grade: GRADE,
        };
        let begun = Destruction {
            content,
            run: record.run.clone(),
            signature: None,
            evidence: None,
        };
        self.destructions.begin(&begun).await?;
        // When the same process asks twice at the same time, the first call counts. The certificate
        // says which versions that were.
        let known = self.destructions.asked(&order.subject, &order.request);
        let missing = || Refusal::Defect(format!("no destruction for {}", order.request).into());
        known.await?.ok_or_else(missing)
    }

    /// Goes on with a destruction until the evidence chain has it.
    async fn finish(&self, begun: Destruction, record: &Record) -> Result<Destruction, Refusal> {
        let id = begun.content.id.clone();
        let mut known = begun;
        if known.content.executed.is_none() {
            let removed = self.remove(&known.content).await;
            self.noted(record.clone(), removed).await?;
            self.write(record, Outcome::Ok).await?;
            let now = Timestamp::now();
            let backup_free_from = now.after(self.backups);
            let noted = self.destructions.executed(&id, now, backup_free_from);
            known = noted.await?;
        }
        if known.signature.is_none() {
            let statement = known.content.statement().map_err(defect)?;
            let signature = self.attest(&statement).await?;
            known = self.destructions.signed(&id, &signature).await?;
        }
        if known.evidence.is_none() {
            let versions = self.held_by(&known.content).await?;
            let place = self.evidence.destroyed(&known, &versions).await?;
            known = self.destructions.proven(&id, &place).await?;
        }
        Ok(known)
    }

    /// Returns the versions for which a destruction holds. The end of a whole ring also holds for
    /// those that were destroyed before it, maybe for another reason, because a restore can bring
    /// them back. A repeat finds the same ones: no version gets a lower number later.
    async fn held_by(&self, content: &Content) -> Result<Vec<KeyRef>, Refusal> {
        if matches!(content.subject, Subject::Key(_)) {
            return content.keys().map_err(defect);
        }
        let last = content.versions.iter().max().copied();
        let mut versions = self.table.all(&content.subject.key()).await?;
        versions.retain(|version| version.version() <= last);
        Ok(versions)
    }

    /// Lets the key store destroy the versions that it still has. One that it does not have counts
    /// as destroyed, so it has to show first that it is the store of these keys.
    async fn remove(&self, content: &Content) -> Result<(), Refusal> {
        let mut left = Vec::new();
        for reference in content.keys().map_err(defect)? {
            let found = self.table.version(&reference).await?;
            left.extend(found.filter(|version| version.destroyed_at.is_none()));
        }
        if !left.is_empty() && !self.recognise_store().await? {
            let reason = "no key of the journal shows that this is the store of these keys";
            return Err(Refusal::Store(reason.into()));
        }
        for version in &left {
            self.check_store(version)?;
            self.store.destroy(version).await?;
        }
        Ok(())
    }

    /// Destroys the versions that nobody needs any more, and goes on with every destruction that
    /// is not finished. During a halt it does neither, because nobody can undo it.
    pub(super) async fn clear_away(&self) -> Result<(), Refusal> {
        if self.admission.check_stops(&own_call()).is_err() {
            return Ok(());
        }
        let expired = self.destroy_expired().await;
        let finished = self.finish_begun().await;
        expired.and(finished)
    }

    async fn destroy_expired(&self) -> Result<(), Refusal> {
        let now = Timestamp::now();
        let rules = self.admission.rules().iter();
        let latest: Vec<(&str, Timestamp)> = rules
            .filter_map(|rule| Some((rule.purpose.as_str(), now.before(rule.keep()?))))
            .collect();
        for version in self.table.expired(&latest).await? {
            let order = DestroyOrder {
                subject: Subject::Key(version.reference.clone()),
                reason: Reason::Replacement,
                request: Id::generate(),
                hold_checked: None,
            };
            let mut record = Record::of(&own_call(), Operation::Destroy.name());
            record.keys.push(version.reference);
            let begun = self.begin(&order, &mut record).await;
            let begun = self.noted(record.clone(), begun).await?;
            self.finish(begun, &record).await?;
        }
        Ok(())
    }

    /// Goes on with what an instance has accepted and not finished, because something was away or
    /// the instance has ended.
    async fn finish_begun(&self) -> Result<(), Refusal> {
        let before = Timestamp::now().before(HEAD_START);
        let mut done = Ok(());
        for begun in self.destructions.unfinished(before).await? {
            done = done.and(self.go_on(begun).await);
        }
        done
    }

    async fn go_on(&self, begun: Destruction) -> Result<(), Refusal> {
        let call = Call {
            run: begun.run.clone(),
            ..own_call()
        };
        let mut record = Record::of(&call, Operation::Destroy.name());
        record.keys = begun.content.keys().map_err(defect)?;
        record.reason = Some(begun.content.reason.name().to_owned());
        if begun.content.executed.is_none() {
            self.write(&record, Outcome::Requested).await?;
        }
        self.finish(begun, &record).await?;
        Ok(())
    }

    /// Returns the certificate of a destruction as it is now to a component that may do something
    /// with the keys of the purpose.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Unknown`], [`Refusal::Rule`], or that the table cannot be read.
    pub async fn certificate(&self, call: &Call, id: &Id) -> Result<Destruction, Refusal> {
        let found = self.certified(call, id).await;
        let record = Record::of(call, "getDestructionCertificate");
        self.noted(record, found).await
    }

    async fn certified(&self, call: &Call, id: &Id) -> Result<Destruction, Refusal> {
        let found = self.known(id).await?;
        self.admission
            .any_rule(call, found.content.subject.purpose())?;
        Ok(found)
    }

    async fn known(&self, id: &Id) -> Result<Destruction, Refusal> {
        let found = self.destructions.find(id).await?;
        found.ok_or_else(|| Refusal::Unknown(format!("the certificate {id}")))
    }
}

/// The refusal when a name or a text that the program has made itself has the wrong form.
fn defect(error: Malformed) -> Refusal {
    Refusal::Defect(error.into())
}
