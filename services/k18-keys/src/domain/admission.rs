//! Who may do what with which keys (K18 LLD 4.3): the rule, the person of a ring, halts, the
//! evidence, the destruction list and the rate, in this order. Whether the key itself exists and
//! can be used comes only after that.

use std::sync::Arc;
use std::time::Instant;

use mycelvion_callctx::Call;
use mycelvion_contract::Problem;
use mycelvion_wire::{KeyRef, Timestamp};

use super::Refusal;
use super::comparison::Comparison;
use super::evidence::Backlog;
use super::keys::Kind;
use super::rate::Rates;
use super::rings::Ring;
use super::rules::{Operation, Rule, Rules, Stop};

/// The halts of K14 (K14 LLD 3.1).
pub trait Halts: Send + Sync {
    /// Stops a call that a halt covers, and every call while the current state is unknown.
    ///
    /// # Errors
    ///
    /// Returns the problem for the caller.
    fn check(&self, call: &Call) -> Result<(), Problem>;

    /// Lists the versions of keys that are halted themselves, by the last known state however old
    /// it is.
    fn halted_keys(&self) -> Vec<String>;
}

/// The keys that a call is about: those of a purpose, or that of one of its rings.
#[derive(Debug)]
pub struct Target<'a> {
    /// The rule of the purpose.
    pub rule: &'a Rule,
    ring: Option<Ring>,
}

impl<'a> Target<'a> {
    /// Names the keys as a request does that names the ring.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Invalid`] when the ring is missing or does not fit the purpose.
    pub fn new(rule: &'a Rule, ring: Option<Ring>) -> Result<Self, Refusal> {
        let has_purpose = |ring: &Ring| ring.purpose() == rule.purpose;
        if ring.as_ref().map(Ring::kind) == rule.ring && ring.as_ref().is_none_or(has_purpose) {
            Ok(Self { rule, ring })
        } else {
            Err(Refusal::Invalid("the ring does not fit the purpose"))
        }
    }

    /// Names the keys as a request does that names a version.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Unknown`] when the purpose has no key with this name.
    pub fn of_key(rule: &'a Rule, version: &KeyRef) -> Result<Self, Refusal> {
        let name = version.key().split_once('/').map_or("", |(_, name)| name);
        let ring = rule.ring.map(|_| Ring::of_key(&rule.purpose, name));
        let target = ring
            .transpose()
            .ok()
            .and_then(|ring| Self::new(rule, ring).ok());
        let mut kinds = rule.kinds().into_iter();
        let target = target.filter(|target| kinds.any(|kind| target.key(kind) == version.key()));
        target.ok_or_else(|| Refusal::Unknown(version.to_string()))
    }

    /// Returns the name of the key of a kind, e.g. `k13.checkpoint/classical`.
    #[must_use]
    pub fn key(&self, kind: Kind) -> String {
        match &self.ring {
            Some(ring) => ring.key(),
            None => format!("{}/{}", self.rule.purpose, kind.key_name()),
        }
    }
}

/// Decides about every call before a key is looked at.
pub struct Admission {
    rules: Rules,
    rates: Rates,
    halts: Arc<dyn Halts>,
    backlog: Backlog,
    comparison: Comparison,
}

impl Admission {
    /// Decides by these rules and halts.
    #[must_use]
    pub fn new(rules: Rules, halts: Arc<dyn Halts>) -> Self {
        Self {
            rules,
            rates: Rates::default(),
            halts,
            backlog: Backlog::default(),
            comparison: Comparison::default(),
        }
    }

    /// Returns what is known about keys that the evidence chain calls destroyed.
    #[must_use]
    pub fn comparison(&self) -> &Comparison {
        &self.comparison
    }

    /// Returns what is known about the entries that K13 has not taken over.
    #[must_use]
    pub fn backlog(&self) -> &Backlog {
        &self.backlog
    }

    /// Returns all rules.
    #[must_use]
    pub fn rules(&self) -> &Rules {
        &self.rules
    }

    /// Returns the rule of a purpose when it lets the caller do something with the keys.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Rule`] when it does not, or when nobody has heard of the purpose.
    pub fn rule(&self, call: &Call, operation: Operation, purpose: &str) -> Result<&Rule, Refusal> {
        let caller = call.caller.as_deref().unwrap_or_default();
        let rule = self.rules.of(purpose);
        let rule = rule.filter(|rule| rule.allows(operation, caller));
        let denied = || format!("{caller} may not {} with {purpose}", operation.name());
        rule.ok_or_else(|| Refusal::Rule(denied()))
    }

    /// Returns the rule of a purpose when it lets the caller do anything with the keys.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Rule`] when it does not, or when nobody has heard of the purpose.
    pub fn any_rule(&self, call: &Call, purpose: &str) -> Result<&Rule, Refusal> {
        let caller = call.caller.as_deref().unwrap_or_default();
        let rule = self.rules.of(purpose);
        let rule = rule.filter(|rule| rule.concerns(caller));
        let denied = || format!("{caller} has nothing to do with {purpose}");
        rule.ok_or_else(|| Refusal::Rule(denied()))
    }

    /// Checks everything else that does not depend on the state of a key.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Rule`] when the person of the ring is not behind the call, the problem of
    /// a halt, [`Refusal::Evidence`], or [`Refusal::Rate`].
    pub fn check(
        &self,
        call: &Call,
        operation: Operation,
        target: &Target<'_>,
    ) -> Result<(), Refusal> {
        let rule = target.rule;
        if rule.user_bound && operation.needs_person() {
            check_person(call, target)?;
        }
        // Nothing waits for a destruction, and nobody can undo one.
        let goes_on = |stop| operation != Operation::Destroy && rule.continues(stop);
        if !goes_on(Stop::Halt) {
            self.halts.check(call)?;
        }
        if !goes_on(Stop::Evidence) {
            self.backlog.check()?;
        }
        self.comparison.check(rule)?;
        self.count(call, &rule.purpose, rule.max_per_second)
    }

    /// Returns the rule of a purpose of which the caller may learn what is locked and what K18 has
    /// signed.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Rule`] when the caller does not sign with the purpose, and
    /// [`Refusal::Unknown`] when its rule does not have it.
    pub fn confirming(&self, call: &Call, purpose: &str) -> Result<&Rule, Refusal> {
        let rule = self.rule(call, Operation::Sign, purpose)?;
        if rule.confirm {
            Ok(rule)
        } else {
            let what = format!("a confirmation for {purpose}");
            Err(Refusal::Unknown(what))
        }
    }

    /// Counts a question about signatures. There can be many at a time, so they take nothing from
    /// what the purpose may sign.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Rate`] when it is one too many.
    pub fn count_question(&self, call: &Call, rule: &Rule) -> Result<(), Refusal> {
        let what = format!("signatures of {}", rule.purpose);
        self.count(call, &what, rule.max_per_second)
    }

    fn count(&self, call: &Call, what: &str, most: u32) -> Result<(), Refusal> {
        let caller = call.caller.as_deref().unwrap_or_default();
        if self.rates.take(caller, what, most, Instant::now()) {
            Ok(())
        } else {
            let reason = format!("{caller} uses {what} more than {most} times a second");
            Err(Refusal::Rate(reason))
        }
    }

    /// Checks that neither a halt nor missing evidence stands in the way of what K18 does by itself
    /// and nobody can undo.
    ///
    /// # Errors
    ///
    /// Returns the problem of a halt, or [`Refusal::Evidence`].
    pub fn check_stops(&self, call: &Call) -> Result<(), Refusal> {
        self.halts.check(call)?;
        self.backlog.check()
    }

    /// Reports whether a version is halted itself. That holds for every purpose, and also while
    /// nobody hears from K14.
    #[must_use]
    pub fn is_halted(&self, version: &KeyRef) -> bool {
        self.halted_keys().contains(version)
    }

    /// Lists the versions that are halted themselves.
    #[must_use]
    pub fn halted_keys(&self) -> Vec<KeyRef> {
        let names = self.halts.halted_keys().into_iter();
        names.filter_map(|name| KeyRef::parse(name).ok()).collect()
    }
}

/// Checks that the person of a ring is behind the call and has signed in lately enough (K18 LLD
/// 4.5). No role replaces this. The caller does not learn which of the two it was.
fn check_person(call: &Call, target: &Target<'_>) -> Result<(), Refusal> {
    let Target { rule, ring } = target;
    let holder = ring.as_ref().map(Ring::holder);
    let token = call.token.as_deref();
    let Some(token) = token.filter(|token| Some(token.subject.as_str()) == holder) else {
        let reason = format!(
            "no token of the person whose ring of {} it is",
            rule.purpose
        );
        return Err(Refusal::Rule(reason));
    };
    let now = Timestamp::now().time().unix_timestamp();
    let age = token.auth_time.map(|time| now.saturating_sub(time));
    let is_fresh = |most: u32| age.is_some_and(|age| age <= i64::from(most));
    if rule.sign_in_max_s.is_none_or(is_fresh) {
        Ok(())
    } else {
        let reason = format!("the sign-in is too old for {}", rule.purpose);
        Err(Refusal::Rule(reason))
    }
}

#[cfg(test)]
mod tests;
