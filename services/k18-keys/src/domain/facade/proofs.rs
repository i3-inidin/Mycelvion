//! What the key store has shown that it can do (K18 LLD 4.4 and 4.11). What is not proven counts as
//! absent: a purpose is served only after its keys have worked once.

use std::collections::{BTreeMap, BTreeSet};
use std::sync::{PoisonError, RwLock, RwLockReadGuard, RwLockWriteGuard};
use std::time::{Duration, Instant};

use mycelvion_callctx::Call;
use mycelvion_contract::with_causes;
use mycelvion_jose_pq::PublicKey;
use mycelvion_wire::Timestamp;
use serde::Serialize;

use super::attest::JOURNAL;
use super::wrap::new_data_key;
use super::{Facade, stopped};
use crate::domain::Refusal;
use crate::domain::admission::Target;
use crate::domain::journal::{Outcome, Record};
use crate::domain::keys::{KeyVersion, Kind, State};
use crate::domain::rules::{Operation, Rule, Rules};
use crate::domain::store::Input;

/// What the keys sign to show that they work. It can be taken for nothing else.
const PROBE: &[u8] = b"mycelvion k18: this only shows that the key works";

/// The time until a purpose that is not served gets another chance.
const AGAIN: Duration = Duration::from_secs(30);

/// What is known about the key store.
pub(super) struct Proofs {
    known: RwLock<Known>,
}

struct Known {
    /// Why the store does not answer.
    outage: Option<String>,
    /// The purposes that it does not serve, and why.
    unserved: BTreeMap<String, String>,
    /// The algorithms that have worked.
    capabilities: BTreeSet<&'static str>,
    /// When the purposes that are not served had their last chance.
    tried: Option<Instant>,
}

impl Known {
    /// Tells why no key can be used at all, or nothing when some can.
    fn outage(&self) -> Option<&str> {
        let no_proof = self.capabilities.is_empty().then_some("no key has worked");
        self.outage.as_deref().or(no_proof)
    }

    /// Takes the next chance for the purposes that are not served, when it is time for it.
    fn take_chance(&mut self) -> bool {
        let is_over = self.tried.is_none_or(|time| time.elapsed() >= AGAIN);
        let is_due = is_over && !self.unserved.is_empty();
        if is_due {
            self.tried = Some(Instant::now());
        }
        is_due
    }
}

impl Proofs {
    /// Starts without any proof.
    pub(super) fn new(rules: &Rules) -> Self {
        let unproven = |rule: &Rule| (rule.purpose.clone(), "not proven yet".to_owned());
        Self {
            known: RwLock::new(Known {
                outage: Some("not asked yet".to_owned()),
                unserved: rules.iter().map(unproven).collect(),
                capabilities: BTreeSet::new(),
                tried: None,
            }),
        }
    }

    fn read(&self) -> RwLockReadGuard<'_, Known> {
        self.known.read().unwrap_or_else(PoisonError::into_inner)
    }

    fn write(&self) -> RwLockWriteGuard<'_, Known> {
        self.known.write().unwrap_or_else(PoisonError::into_inner)
    }

    /// Reports whether the store has given its last sign of life.
    pub(super) fn store_answers(&self) -> bool {
        self.read().outage.is_none()
    }

    /// Lets the uses of a purpose pass when the store serves it.
    pub(super) fn check(&self, rule: &Rule) -> Result<(), Refusal> {
        match self.read().unserved.get(&rule.purpose) {
            Some(reason) => {
                let reason = format!("{} is not served: {reason}", rule.purpose);
                Err(Refusal::Store(reason.into()))
            }
            None => Ok(()),
        }
    }

    /// Gives the purposes that are not served their next chance at once.
    pub(super) fn hurry(&self) {
        self.write().tried = None;
    }

    /// Keeps what the last attempt with a purpose has shown.
    fn note(&self, rule: &Rule, proof: &Result<(), Refusal>) {
        let mut known = self.write();
        if let Err(refusal) = proof {
            let reason = with_causes(refusal);
            known.unserved.insert(rule.purpose.clone(), reason);
        } else {
            known.unserved.remove(&rule.purpose);
            let algorithms = rule.kinds().into_iter().map(Kind::algorithm);
            known.capabilities.extend(algorithms);
        }
    }

    /// Checks that other purposes have proven every algorithm of this one.
    fn shown_by_others(&self, rule: &Rule) -> Result<(), Refusal> {
        let known = self.read();
        let mut kinds = rule.kinds().into_iter();
        if kinds.all(|kind| known.capabilities.contains(kind.algorithm())) {
            Ok(())
        } else {
            let reason = "no other purpose has proven its algorithm";
            Err(Refusal::Store(reason.into()))
        }
    }
}

/// How the facade is, in the form of the contract.
#[derive(Debug, Serialize)]
pub struct Health {
    state: &'static str,
    #[serde(skip_serializing_if = "Option::is_none")]
    reason: Option<String>,
    adapters: Vec<Adapter>,
}

/// How a key store is.
#[derive(Debug, Serialize)]
struct Adapter {
    name: &'static str,
    state: &'static str,
    capabilities: Vec<&'static str>,
}

impl Facade {
    /// Asks the key store for a sign of life. When it answers, the purposes that it does not serve
    /// yet get a chance, but not too often.
    pub async fn look_after_store(&self) {
        let answer = self.store.check().await;
        let outage = answer.err().map(|refusal| with_causes(&refusal));
        let has_chance = {
            let mut known = self.proofs.write();
            known.outage = outage;
            known.outage.is_none() && known.take_chance()
        };
        if has_chance {
            self.prove().await;
        }
    }

    /// Tells why no key can be used at all, or nothing when some can.
    #[must_use]
    pub fn outage(&self) -> Option<String> {
        self.proofs.read().outage().map(str::to_owned)
    }

    /// Lists the purposes that the key store does not serve, and why.
    #[must_use]
    pub fn unserved(&self) -> Option<String> {
        let known = self.proofs.read();
        let unserved = self.faulty(&known).into_iter();
        let lines: Vec<String> = unserved
            .map(|(name, why)| format!("{name}: {why}"))
            .collect();
        (!lines.is_empty()).then(|| lines.join("; "))
    }

    /// Leaves out what only waits for the comparison with the evidence chain. The key store has no
    /// part in that, and the comparison has a notice of its own.
    fn faulty<'a>(&self, known: &'a Known) -> Vec<(&'a str, &'a str)> {
        let rules = self.admission.rules();
        let waits = |purpose: &str| {
            let rule = rules.of(purpose);
            rule.is_some_and(|rule| self.admission.comparison().check(rule).is_err())
        };
        let unserved = known.unserved.iter();
        unserved
            .filter(|(purpose, _)| !waits(purpose))
            .map(|(purpose, why)| (purpose.as_str(), why.as_str()))
            .collect()
    }

    /// Returns the health for other components. They learn what does not work; why is in the log.
    #[must_use]
    pub fn health(&self) -> Health {
        let known = self.proofs.read();
        let unserved = self.faulty(&known).into_iter();
        let unserved: Vec<&str> = unserved.map(|(purpose, _)| purpose).collect();
        let (state, reason) = if self.table.outage().is_some() {
            ("halted", Some("the journal cannot be written".to_owned()))
        } else if known.outage().is_some() {
            ("halted", Some("the key store serves nothing".to_owned()))
        } else if let Err(refusal) = self.admission.backlog().check() {
            ("halted", Some(refusal.to_string()))
        } else if !self.admission.comparison().is_open() {
            let reason = "nobody knows yet which keys are destroyed, so those that can end stop";
            ("degraded", Some(reason.to_owned()))
        } else if unserved.is_empty() && !self.admission.comparison().is_done() {
            let reason = "not compared yet with what the evidence chain knows as destroyed";
            ("degraded", Some(reason.to_owned()))
        } else if unserved.is_empty() {
            ("ready", None)
        } else {
            let reason = format!("not served: {}", unserved.join(", "));
            ("degraded", Some(reason))
        };
        let is_whole = known.outage().is_none() && unserved.is_empty();
        let adapter = Adapter {
            name: self.store.name(),
            state: if is_whole { "ready" } else { "degraded" },
            capabilities: known.capabilities.iter().copied().collect(),
        };
        Health {
            state,
            reason,
            adapters: vec![adapter],
        }
    }

    /// Creates the keys of the catalogue that are missing, and lets the keys of every purpose that
    /// is not served yet work once.
    async fn prove(&self) {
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
            self.proofs.note(rule, &self.proofs.shown_by_others(rule));
        }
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
            let mut record = Record::of(&own_call(), "probe");
            record.keys.push(version.reference.clone());
            let done = self.probe(&version, &record).await;
            self.noted(record, done).await?;
        }
        Ok(())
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

/// Starts a call of K18 itself.
pub(super) fn own_call() -> Call {
    Call {
        caller: Some("k18".to_owned()),
        ..Call::start("system.key-catalogue")
    }
}
