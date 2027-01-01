//! The action token of K19 (K19 LLD 1) as far as the guardian checks it by itself (K20 LLD 2, step
//! 2). Whether K11 has consumed it only K19 can say.

use std::iter::successors;

use http::{HeaderMap, HeaderName};
use mycelvion_callctx::Actor;
use mycelvion_contract::{Contract, Unusable};
use mycelvion_jose_pq::{Algorithm, KeySet, Refusal, verify};
use mycelvion_trust::halt::{Scope, Use};
use mycelvion_wire::{Area, Hash, Id, Pseudonym, Timestamp, read};
use serde::{Deserialize, Serialize};

use super::block::{Block, Reason};
use super::rest::Asked;

/// The header with the token.
pub const HEADER: HeaderName = HeaderName::from_static("mycelvion-action-token");

/// The purpose of the key with which K19 signs tokens.
pub const PURPOSE: &str = "k19.action-token";

/// The generated contract of the claims.
const CLAIMS: &[u8] = include_bytes!("generated/k19.action-token-claims.v1.json");

/// The type in the protected header.
const KIND: &str = "mycelvion-action+jwt";

/// How far the clocks of two components may be apart, in seconds (K02 LLD 4.3).
pub const SKEW: i64 = 30;

/// The longest life of a token, in seconds (K19 LLD 1).
const LONGEST: i64 = 180;

/// The tool behind the guardian, as K04 has admitted it.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize, Serialize)]
pub struct Tool {
    /// The name without the version.
    pub id: String,
    /// The versions the guardian was configured for.
    pub versions: Vec<String>,
}

impl Tool {
    /// Returns what a halt of the tool with all its versions names.
    #[must_use]
    pub fn in_halts(&self) -> Use<'_> {
        Use {
            scope: Scope::Tool,
            target: &self.id,
        }
    }

    /// Reports whether a name like `erp-payments@3.2.0` is one of the tool.
    #[must_use]
    pub fn is(&self, name: &str) -> bool {
        let is_known = |version: &str| self.versions.iter().any(|known| known == version);
        name.split_once('@')
            .is_some_and(|(id, version)| id == self.id && is_known(version))
    }
}

/// Reads action tokens.
pub struct Tokens {
    claims: Contract,
}

/// A token that K19 has signed.
#[derive(Debug, Clone)]
pub struct Token {
    /// What it says.
    pub claims: Claims,
    /// The key that has signed it, by the name with which K14 can halt it.
    pub key: String,
}

/// What a token says, as far as the guardian needs it. All of it has the form of the contract.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct Claims {
    /// The ID of the token.
    #[serde(rename = "jti")]
    pub id: Id,
    /// For whom it was issued: a person or a service account.
    #[serde(rename = "sub")]
    pub subject: Pseudonym,
    /// Who acts for them.
    #[serde(rename = "act")]
    pub actor: Option<Actor>,
    /// The area in which the action takes place.
    pub area: Area,
    /// The action type.
    pub action: String,
    /// The tool with its version.
    pub tool: String,
    /// The target.
    pub target: String,
    /// Whether it permits to write.
    pub mode: Mode,
    /// The step of the task plan.
    #[serde(rename = "stp")]
    pub step: Step,
    /// The hash of the parameters.
    pub params: Option<Hash>,
    /// Grows whenever K19 has to forget what it knew.
    pub epoch: u64,
    /// When it was issued, in seconds since 1970.
    #[serde(rename = "iat")]
    pub issued_at: i64,
    /// When it ends, in seconds since 1970.
    #[serde(rename = "exp")]
    pub expires: i64,
}

/// What a token permits.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Mode {
    /// Everything that changes something.
    Write,
    /// Only to read.
    Read,
}

/// A step of a task plan.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct Step {
    /// Its target.
    #[serde(rename = "tgt")]
    pub target: Option<String>,
}

impl Tokens {
    /// Loads the contract of the claims.
    ///
    /// # Errors
    ///
    /// Returns [`Unusable`] when it cannot be read.
    pub fn new() -> Result<Self, Unusable> {
        let claims = Contract::load(CLAIMS)?;
        Ok(Self { claims })
    }

    /// Returns the token of a request. Its signature is valid, and nothing else is checked yet.
    ///
    /// # Errors
    ///
    /// Returns a [`Block`] for a request without one token of K19.
    pub fn read(&self, headers: &HeaderMap, keys: &KeySet) -> Result<Token, Block> {
        let invalid = |check| Block::new(Reason::TokenInvalid, check);
        let text = only(headers, &HEADER).map_err(invalid)?;
        let message = verify(text, KIND, &[Algorithm::MlDsa65], |header| {
            keys.find_for(PURPOSE, header.key_id.as_deref()?).cloned()
        });
        let refused = |refusal| of_signature(Reason::TokenInvalid, &refusal, keys, PURPOSE);
        let message = message.map_err(refused)?;
        let malformed = |error: String| invalid("malformed").because(&error);
        let checked = self.claims.check_document(&message.payload);
        checked.map_err(|fault| malformed(fault.to_string()))?;
        let claims = read(&message.payload).map_err(|error| malformed(error.to_string()))?;
        Ok(Token {
            claims,
            key: message.key.key_id().to_owned(),
        })
    }
}

impl Token {
    /// Returns what the token names and a halt can cover. The run comes with the call, and the tool
    /// from [`Tool::in_halts`], because a halt names it without its version.
    #[must_use]
    pub fn in_halts(&self) -> Vec<Use<'_>> {
        let Self { claims, key } = self;
        let agents = claims
            .actors()
            .map(|actor| (Scope::Agent, actor.subject.as_str()));
        let others = [
            (Scope::Area, claims.area.as_str()),
            (Scope::ActionType, claims.action.as_str()),
            (Scope::Token, claims.id.as_str()),
            (Scope::Key, key.as_str()),
        ];
        let all = agents.chain(others);
        all.map(|(scope, target)| Use { scope, target }).collect()
    }

    /// Checks that the token is valid now, for this tool and for what the request asks for.
    ///
    /// # Errors
    ///
    /// Returns a [`Block`] with the first thing that does not fit.
    pub fn check(&self, asked: &Asked, tool: &Tool, now: Timestamp) -> Result<(), Block> {
        self.check_times(now)?;
        let (claims, target) = (&self.claims, &asked.target);
        let step = claims.step.target.as_ref();
        let area = target.area.as_ref();
        for (fits, check) in [
            (claims.mode == Mode::Write, "mode"),
            (claims.action == asked.action.name, "action"),
            (tool.is(&claims.tool), "tool"),
            (claims.target == target.name, "target"),
            (step == Some(&target.name), "step"),
            (area.is_none_or(|area| *area == claims.area), "area"),
        ] {
            if !fits {
                return Err(Block::new(Reason::TokenMismatch, check));
            }
        }
        let correlation = asked.correlation.as_ref();
        if correlation.is_some_and(|value| *value != claims.id.as_str()) {
            let reason = "the correlation value is not the ID of the token";
            return Err(Block::unsupported("header").because(&reason));
        }
        Ok(())
    }

    /// Checks that the token has begun and has not ended.
    ///
    /// # Errors
    ///
    /// Returns a [`Block`] for a token that is not valid at this time.
    pub fn check_times(&self, now: Timestamp) -> Result<(), Block> {
        let now = now.time().unix_timestamp();
        let Claims {
            issued_at, expires, ..
        } = self.claims;
        let invalid = |check| Err(Block::new(Reason::TokenInvalid, check));
        if issued_at > now + SKEW {
            return invalid("early");
        }
        if expires.saturating_add(SKEW) <= now {
            return invalid("expired");
        }
        if expires.saturating_sub(issued_at) > LONGEST {
            let reason = "it is valid for too long";
            return invalid("malformed").map_err(|block| block.because(&reason));
        }
        Ok(())
    }
}

impl Claims {
    /// Returns everybody who acts for the person, the last one first.
    pub fn actors(&self) -> impl Iterator<Item = &Actor> {
        successors(self.actor.as_ref(), |actor| actor.actor.as_deref())
    }

    /// Returns the agent that acts, if there is one.
    #[must_use]
    pub fn agent(&self) -> Option<&Pseudonym> {
        let mut subjects = self.actors().map(|actor| &actor.subject);
        subjects.find(|subject| subject.is_agent())
    }

    /// Returns whose sends are counted together (K20 LLD 2, step 6): those of the agent, or of whom
    /// the token was issued for when no agent is involved.
    #[must_use]
    pub fn sender(&self) -> &Pseudonym {
        self.agent().unwrap_or(&self.subject)
    }
}

/// Returns the only value of a header, or the check that has failed.
pub(super) fn only<'a>(headers: &'a HeaderMap, name: &HeaderName) -> Result<&'a str, &'static str> {
    let mut values = headers.get_all(name).iter();
    let value = values.next().ok_or("missing")?;
    match (value.to_str(), values.next()) {
        (Ok(text), None) => Ok(text),
        _ => Err("malformed"),
    }
}

/// Returns the block for a message whose signature was refused with the keys of a purpose.
pub(super) fn of_signature(
    reason: Reason,
    refusal: &Refusal,
    keys: &KeySet,
    purpose: &str,
) -> Block {
    let check = match refusal {
        Refusal::Malformed(_) => "malformed",
        _ => "signature",
    };
    let is_newer = |name: &str| keys.may_lack(purpose, name);
    Block {
        needs_keys: matches!(refusal, Refusal::UnknownKey(name) if is_newer(name)),
        ..Block::new(reason, check).because(refusal)
    }
}

#[cfg(test)]
mod tests;
