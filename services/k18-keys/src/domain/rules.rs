//! The key rules: what every purpose is for, who may use its keys and how long they live (K18 LLD
//! 3 and 4.3, contract `k18.key-rules.v1`).

mod operation;

use std::collections::BTreeMap;
use std::time::Duration;

use mycelvion_jose_pq::Algorithm;
use mycelvion_wire::{Malformed, read};
use serde::Deserialize;

use super::keys::Kind;
use super::rings::RingKind;

pub use operation::Operation;

const DAY: Duration = Duration::from_hours(24);

/// What stops other purposes and not this one.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Stop {
    /// A halt of the platform, or no current state of K14.
    Halt,
    /// A journal that K13 has not taken over in time.
    Evidence,
}

/// The rule of one purpose.
#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Rule {
    /// The purpose, e.g. `k19.action-token`.
    pub purpose: String,
    #[serde(default)]
    algorithms: Vec<Algorithm>,
    #[serde(default)]
    sign: Vec<String>,
    #[serde(default)]
    wrap: Vec<String>,
    #[serde(default)]
    unwrap: Vec<String>,
    #[serde(default)]
    create: Vec<String>,
    #[serde(default)]
    rotate: Vec<String>,
    #[serde(default)]
    destroy: Vec<String>,
    /// Set when the keys belong to people.
    pub ring: Option<RingKind>,
    /// Set when only the person of a ring can use it, with their access token.
    #[serde(default)]
    pub user_bound: bool,
    /// The most seconds since the sign-in of this person.
    pub sign_in_max_s: Option<u32>,
    rotation_days: Option<u32>,
    keep_days: Option<u32>,
    /// The uses by one component at one instance.
    pub max_per_second: u32,
    #[serde(default)]
    continues: Vec<Stop>,
    /// Set when their component learns which versions are locked, and whether K18 has made a
    /// signature.
    #[serde(default)]
    pub confirm: bool,
    /// Set when the keys exist only after their component has created them.
    #[serde(default)]
    pub on_request: bool,
}

impl Rule {
    /// Reports whether a caller may do something with the keys of the purpose. A rule names a
    /// component with all its units, or one unit.
    #[must_use]
    pub fn allows(&self, operation: Operation, caller: &str) -> bool {
        let named = match operation {
            Operation::Sign => &self.sign,
            Operation::Wrap => &self.wrap,
            Operation::Unwrap => &self.unwrap,
            Operation::Create => &self.create,
            Operation::Rotate => &self.rotate,
            Operation::Destroy => &self.destroy,
        };
        let number = caller.split_once('-').map_or(caller, |(number, _)| number);
        named.iter().any(|each| each == caller || each == number)
    }

    /// Reports whether a caller may do anything at all with the keys of the purpose.
    #[must_use]
    pub fn concerns(&self, caller: &str) -> bool {
        let mut operations = Operation::ALL.into_iter();
        operations.any(|operation| self.allows(operation, caller))
    }

    /// Reports whether the keys sign, so that others need their verification keys.
    #[must_use]
    pub fn signs(&self) -> bool {
        !self.algorithms.is_empty()
    }

    /// Returns the kinds of the keys: one or two that sign, or one that wraps.
    #[must_use]
    pub fn kinds(&self) -> Vec<Kind> {
        if self.algorithms.is_empty() {
            return vec![Kind::Wrapping];
        }
        let algorithms = self.algorithms.iter();
        algorithms.map(|each| Kind::Signing(*each)).collect()
    }

    /// Reports whether K18 creates the keys itself.
    #[must_use]
    pub fn is_in_catalogue(&self) -> bool {
        self.ring.is_none() && !self.on_request
    }

    /// Reports whether the callers rotate the keys and not K18. Such a caller has bound a version
    /// to something of its own, for example a certificate, and goes on naming it.
    #[must_use]
    pub fn callers_rotate(&self) -> bool {
        !self.rotate.is_empty()
    }

    /// Reports whether the purpose goes on when others stop.
    #[must_use]
    pub fn continues(&self, stop: Stop) -> bool {
        self.continues.contains(&stop)
    }

    /// Returns the age at which a new version takes over.
    #[must_use]
    pub fn rotation(&self) -> Option<Duration> {
        self.rotation_days.map(|days| DAY * days)
    }

    /// Returns how long a replaced version still verifies or opens, or `None` for as long as
    /// something can need it.
    #[must_use]
    pub fn keep(&self) -> Option<Duration> {
        self.keep_days.map(|days| DAY * days)
    }

    /// Reports whether keys of the purpose can be destroyed: rings on request, others when nobody
    /// needs a version any more.
    #[must_use]
    pub fn ends(&self) -> bool {
        self.ring.is_some() || self.keep_days.is_some()
    }

    /// Reports whether the evidence chain can say that a key of the purpose works no more: it is
    /// destroyed, or a signing key is locked for good. Purposes that go on without the chain do
    /// not wait for that, because the chain itself needs them. Nor does the key at the entrance of
    /// the platform, which K01 rotates: without it nobody reads what is wrong. Whoever has stolen
    /// that key does not need K18 to use it.
    #[must_use]
    pub fn waits_for_chain(&self) -> bool {
        let is_exempt = self.continues(Stop::Evidence) || self.callers_rotate();
        (self.signs() || self.ends()) && !is_exempt
    }

    /// Says what in the rule contradicts itself.
    fn fault(&self) -> Option<&'static str> {
        let has_ring = self.ring.is_some();
        let is_dual = self.algorithms.len() > 1;
        let has_other_use = if self.algorithms.is_empty() {
            !self.sign.is_empty()
        } else {
            !self.wrap.is_empty() || !self.unwrap.is_empty()
        };
        let faults = [
            (
                !self.algorithms.iter().copied().all(is_offered),
                "an algorithm that no key store has",
            ),
            (
                is_dual && (!self.is_in_catalogue() || !are_a_pair(&self.algorithms)),
                "algorithms that do not sign together",
            ),
            (has_other_use, "a use that its keys cannot serve"),
            (
                self.user_bound && !has_ring,
                "a bond to a person without rings",
            ),
            (
                self.sign_in_max_s.is_some() && !self.user_bound,
                "a sign-in without a bond to a person",
            ),
            (
                !self.create.is_empty() && self.is_in_catalogue(),
                "callers that create what K18 creates",
            ),
            (
                !self.destroy.is_empty() && !has_ring,
                "callers that destroy what is no ring",
            ),
            (
                self.confirm && (!self.signs() || !self.is_in_catalogue() || self.ends()),
                "signatures to confirm although its keys do not stay",
            ),
            (self.max_per_second == 0, "no use at all"),
        ];
        let found = faults.into_iter().find(|(is_so, _)| *is_so);
        found.map(|(_, fault)| fault)
    }
}

/// Reports whether the key stores have an algorithm.
fn is_offered(algorithm: Algorithm) -> bool {
    use Algorithm::{EdDsa, Es256, MlDsa65};
    matches!(algorithm, Es256 | EdDsa | MlDsa65)
}

/// Reports whether algorithms make a dual signature: first the classical one (guideline 7.3).
fn are_a_pair(algorithms: &[Algorithm]) -> bool {
    match algorithms {
        [first, second] => !first.is_post_quantum() && second.is_post_quantum(),
        _ => false,
    }
}

/// The rules of all purposes.
#[derive(Debug)]
pub struct Rules {
    version: String,
    rules: BTreeMap<String, Rule>,
}

/// The generated form of the contract.
#[derive(Deserialize)]
struct Generated {
    content: Document,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Document {
    contract: String,
    version: String,
    rules: Vec<Rule>,
}

impl Rules {
    /// Reads the generated contract. A field that this program does not know could be a limit, so
    /// it is an error.
    ///
    /// # Errors
    ///
    /// Returns [`Malformed`] when the rules cannot be read or one contradicts itself.
    pub fn parse(generated: &[u8]) -> Result<Self, Malformed> {
        let Generated { content } = read(generated)?;
        if content.contract != "k18.key-rules.v1" {
            return Err(Malformed::because("key rules", "another contract"));
        }
        let mut rules = BTreeMap::new();
        for rule in content.rules {
            if let Some(fault) = rule.fault() {
                let reason = format!("{} has {fault}", rule.purpose);
                return Err(Malformed::because("key rules", &reason));
            }
            let purpose = rule.purpose.clone();
            if rules.insert(purpose.clone(), rule).is_some() {
                let reason = format!("{purpose} has two rules");
                return Err(Malformed::because("key rules", &reason));
            }
        }
        Ok(Self {
            version: content.version,
            rules,
        })
    }

    /// Returns the version of the document.
    #[must_use]
    pub fn version(&self) -> &str {
        &self.version
    }

    /// Returns the rule of a purpose.
    #[must_use]
    pub fn of(&self, purpose: &str) -> Option<&Rule> {
        self.rules.get(purpose)
    }

    /// Returns all rules, sorted by purpose.
    pub fn iter(&self) -> impl Iterator<Item = &Rule> {
        self.rules.values()
    }
}

#[cfg(test)]
mod tests;
