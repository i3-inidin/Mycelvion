//! Signatures (K18 LLD 4.2 and 4.11).

use mycelvion_callctx::Call;
use mycelvion_jose_pq::Algorithm;
use mycelvion_wire::{Hash, KeyRef, Timestamp};

use super::{Facade, stopped};
use crate::domain::Refusal;
use crate::domain::admission::Target;
use crate::domain::journal::{JournalRef, Outcome, Record};
use crate::domain::keys::{KeyVersion, Kind, State};
use crate::domain::rules::{Operation, Rule};
use crate::domain::store::Input;

/// What a caller wants to have signed.
#[derive(Debug, Clone)]
pub struct SignOrder {
    /// The purpose of the keys.
    pub purpose: String,
    /// The algorithms of the purpose in the order of its rule, each with the version that the
    /// caller names.
    pub keys: Vec<(Algorithm, Option<KeyRef>)>,
    /// What is signed, one input for each algorithm.
    pub inputs: Vec<Input>,
}

/// One signature.
#[derive(Debug, Clone)]
pub struct Signature {
    /// The version that made it.
    pub key: KeyRef,
    /// Its algorithm.
    pub algorithm: Algorithm,
    /// The signature itself.
    pub value: Vec<u8>,
}

/// The signatures of all algorithms of a purpose.
#[derive(Debug, Clone)]
pub struct Signed {
    /// The signatures in the order of the algorithms.
    pub signatures: Vec<Signature>,
    /// Where the journal has them.
    pub entry: JournalRef,
}

/// An algorithm with the version that the caller names and with what it has to sign.
struct Part<'a> {
    algorithm: Algorithm,
    named: Option<&'a KeyRef>,
    input: &'a Input,
}

impl SignOrder {
    /// Finds out which keys the order is about.
    fn target<'a>(&self, rule: &'a Rule) -> Result<Target<'a>, Refusal> {
        let mut named = self.keys.iter().filter_map(|(_, key)| key.as_ref());
        match (rule.ring, named.next()) {
            (None, _) => Target::new(rule, None),
            (Some(_), Some(version)) => Target::of_key(rule, version),
            (Some(_), None) => Err(Refusal::Invalid("the key of a ring has to be named")),
        }
    }

    /// Gives every algorithm its input. A purpose with two algorithms never signs with one of them
    /// alone, because nobody would accept that.
    fn parts(&self, target: &Target<'_>) -> Result<Vec<Part<'_>>, Refusal> {
        let kinds = self.keys.iter().map(|(each, _)| Kind::Signing(*each));
        if !kinds.eq(target.rule.kinds()) {
            let reason = "the purpose signs with other algorithms, or in another order";
            return Err(Refusal::Invalid(reason));
        }
        if self.inputs.len() != self.keys.len() {
            let reason = "there must be exactly one input for each algorithm";
            return Err(Refusal::Invalid(reason));
        }
        let keys = self.keys.iter();
        let parts = keys.map(|(algorithm, named)| self.part(*algorithm, named.as_ref(), target));
        parts.collect()
    }

    /// Finds the input of an algorithm. A version that is named has to belong to purpose and
    /// algorithm, and one has to be named when the input was made for one key.
    fn part<'a>(
        &'a self,
        algorithm: Algorithm,
        named: Option<&'a KeyRef>,
        target: &Target<'_>,
    ) -> Result<Part<'a>, Refusal> {
        let mut inputs = self.inputs.iter();
        let input = inputs.find(|input| input.is_for(algorithm));
        let input = input.ok_or(Refusal::Invalid("an algorithm signs another input"))?;
        let key = target.key(Kind::Signing(algorithm));
        let fault = match named {
            Some(version) if version.key() != key => {
                "a key that is named has another purpose or algorithm"
            }
            None if matches!(input, Input::Mu(_)) => "mu belongs to one key, which has to be named",
            _ => {
                return Ok(Part {
                    algorithm,
                    named,
                    input,
                });
            }
        };
        Err(Refusal::Invalid(fault))
    }
}

impl Facade {
    /// Signs with all keys of a purpose.
    ///
    /// # Errors
    ///
    /// Returns the first check that fails (K18 LLD 4.3), or what the key store or the journal
    /// refuses. There is no signature without its entry in the journal.
    pub async fn sign(&self, call: &Call, order: SignOrder) -> Result<Signed, Refusal> {
        let mut record = Record::of(call, Operation::Sign.name());
        let done = self.signed(call, &order, &mut record).await;
        self.noted(record, done).await
    }

    async fn signed(
        &self,
        call: &Call,
        order: &SignOrder,
        record: &mut Record,
    ) -> Result<Signed, Refusal> {
        let operation = Operation::Sign;
        let rule = self.admission.rule(call, operation, &order.purpose)?;
        let target = order.target(rule)?;
        let parts = order.parts(&target)?;
        self.admission.check(call, operation, &target)?;
        let mut work = Vec::new();
        for part in &parts {
            let version = self.signing(&target, part).await?;
            record.keys.push(version.reference.clone());
            record.inputs.push(part.input.trace());
            work.push((version, part));
        }
        self.proofs.check(rule)?;
        self.write(record, Outcome::Requested).await?;
        let mut signatures = Vec::new();
        for (version, part) in work {
            let value = self.store.sign(&version, part.input).await?;
            record.outputs.push(Hash::sha256(&value));
            signatures.push(Signature {
                key: version.reference,
                algorithm: part.algorithm,
                value,
            });
        }
        let entry = self.write(record, Outcome::Ok).await?;
        Ok(Signed { signatures, entry })
    }

    /// Finds the version that signs a part.
    async fn signing(&self, target: &Target<'_>, part: &Part<'_>) -> Result<KeyVersion, Refusal> {
        let key = target.key(Kind::Signing(part.algorithm));
        let version = self.find(target.rule, &key, part.named).await?;
        let now = Timestamp::now();
        let can_sign = if part.named.is_some() {
            version.signs_when_named(now, target.rule.callers_rotate())
        } else {
            version.state(now) == State::Active
        };
        if can_sign {
            Ok(version)
        } else {
            Err(stopped(&version, now))
        }
    }
}
