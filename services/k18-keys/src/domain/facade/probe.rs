//! How the key store shows what it can do (K18 LLD 4.4 and 4.11): keys work once before anybody
//! gets to use them.

use mycelvion_jose_pq::PublicKey;
use mycelvion_wire::Timestamp;

use super::attest::JOURNAL;
use super::proofs::own_call;
use super::wrap::new_data_key;
use super::{Facade, stopped};
use crate::domain::Refusal;
use crate::domain::admission::Target;
use crate::domain::journal::{Outcome, Record};
use crate::domain::keys::{KeyVersion, Kind, State};
use crate::domain::rules::{Operation, Rule};
use crate::domain::store::Input;

/// What the keys sign to show that they work. It can be taken for nothing else.
const PROBE: &[u8] = b"mycelvion k18: this only shows that the key works";

impl Facade {
    /// Creates the keys of the catalogue that are missing, and lets the keys of every purpose that
    /// is not served yet work once.
    pub(super) async fn prove(&self) {
        let rules = self.admission.rules().iter();
        // The others have their keys only later. What serves the catalogue serves them, too.
        let (mut catalogue, others): (Vec<&Rule>, Vec<&Rule>) =
            rules.partition(|rule| rule.is_in_catalogue());
        // Only the keys of the journal show which key store this is.
        catalogue.sort_by_key(|rule| rule.purpose != JOURNAL);
        for rule in catalogue {
            if self.proofs.check(rule).is_ok() {
                continue;
            }
            let proof = self.prove_purpose(rule).await;
            self.proofs.note(rule, &proof);
            if matches!(proof, Err(Refusal::Journal(_))) {
                // Nothing can be proven without it.
                return;
            }
        }
        for rule in others {
            let mut shown = self.proofs.shown_by_others(rule);
            if shown.is_err() {
                shown = self.prove_algorithms(rule).await;
            }
            self.proofs.note(rule, &shown);
        }
    }

    /// Lets the algorithms of a purpose work that no purpose has proven. The one that usually shows
    /// them can wait for the evidence chain, and this one must not wait with it. A key of any other
    /// purpose will do, because nobody can use what it signs here for anything.
    async fn prove_algorithms(&self, rule: &Rule) -> Result<(), Refusal> {
        for kind in rule.kinds() {
            if self.has_worked(kind).await? {
                self.proofs.note_algorithm(kind);
            }
        }
        self.proofs.shown_by_others(rule)
    }

    /// Tries the active keys of a kind that exist already until one of them works.
    async fn has_worked(&self, kind: Kind) -> Result<bool, Refusal> {
        let rules = self.admission.rules().iter();
        for rule in rules.filter(|rule| rule.ring.is_none() && rule.kinds().contains(&kind)) {
            let key = Target::new(rule, None)?.key(kind);
            let now = Timestamp::now();
            let version = self.table.current(&key, now).await?;
            let usable = version.filter(|version| {
                let is_halted = self.admission.is_halted(&version.reference);
                version.state(now) == State::Active && !is_halted
            });
            let Some(version) = usable else {
                continue;
            };
            match self.show(&version).await {
                Ok(()) => return Ok(true),
                Err(refusal @ Refusal::Journal(_)) => return Err(refusal),
                // The journal has the reason. Another key can still show that the store can do it.
                Err(_) => {}
            }
        }
        Ok(false)
    }

    async fn prove_purpose(&self, rule: &Rule) -> Result<(), Refusal> {
        self.admission.comparison().check(rule)?;
        let target = Target::new(rule, None)?;
        for kind in rule.kinds() {
            let key = target.key(kind);
            if self.table.current(&key, Timestamp::now()).await?.is_none() {
                self.start_catalogue_key(&key, kind).await?;
            }
            let version = self.find(rule, &key, None).await?;
            self.show(&version).await?;
        }
        Ok(())
    }

    /// Lets a key that is in use work once, and writes what comes of it.
    async fn show(&self, version: &KeyVersion) -> Result<(), Refusal> {
        let mut record = Record::of(&own_call(), "probe");
        record.keys.push(version.reference.clone());
        let done = self.probe(version, &record).await;
        self.noted(record, done).await
    }

    /// Creates the first version of a key of the catalogue, unless another instance was faster.
    async fn start_catalogue_key(&self, key: &str, kind: Kind) -> Result<(), Refusal> {
        let mut record = Record::of(&own_call(), Operation::Create.name());
        let done = self.start(key, kind, &mut record).await;
        match self.noted(record, done).await {
            Ok(_) | Err(Refusal::Exists(_)) => Ok(()),
            Err(refusal) => Err(refusal),
        }
    }

    /// Lets a key that is in use work once.
    async fn probe(&self, version: &KeyVersion, record: &Record) -> Result<(), Refusal> {
        self.check_store(version)?;
        let now = Timestamp::now();
        if version.state(now) != State::Active {
            return Err(stopped(version, now));
        }
        self.try_out(version, record).await
    }

    /// Lets a key work once, in whatever state it is. Nobody gets the result.
    pub(super) async fn try_out(
        &self,
        version: &KeyVersion,
        record: &Record,
    ) -> Result<(), Refusal> {
        self.write(record, Outcome::Requested).await?;
        let works = match version.kind {
            Kind::Signing(algorithm) => {
                let input = Input::of(PROBE, version)?;
                let signature = self.store.sign(version, &input).await?;
                let raw = version.public_key.as_deref().unwrap_or_default();
                let key = PublicKey::new(algorithm, None, raw);
                let key = key.map_err(|error| Refusal::Defect(error.into()))?;
                key.verify(PROBE, &signature).is_ok()
            }
            Kind::Wrapping => {
                let data_key = new_data_key()?;
                let wrapped = self.store.wrap(version, &data_key, PROBE).await?;
                let opened = self.store.open(version, &wrapped, PROBE).await;
                opened.is_ok_and(|opened| opened == data_key)
            }
        };
        if !works {
            let reason = format!("{} gives results that are wrong", version.reference);
            return Err(Refusal::Store(reason.into()));
        }
        self.write(record, Outcome::Ok).await?;
        Ok(())
    }
}
