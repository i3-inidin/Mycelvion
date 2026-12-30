//! The claims of an access token of K02 (K02 LLD 4.1; contract k02.access-token.v1).

use std::iter::successors;

use mycelvion_wire::{Area, Id, Pseudonym};
use serde::Deserialize;

/// Who acts for the subject (RFC 8693, 4.1).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct Actor {
    /// The component or agent.
    #[serde(rename = "sub")]
    pub subject: Pseudonym,
    /// The running agent.
    #[serde(rename = "rt")]
    pub runtime: Option<Id>,
    /// Who acted before.
    #[serde(rename = "act")]
    pub actor: Option<Box<Actor>>,
}

/// Binds a token to one step of a signed task plan (ADR-0020).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct Step {
    /// The task plan.
    #[serde(rename = "pln")]
    pub plan: Id,
}

/// The claims that a component uses. The others are only checked against the contract.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct Token {
    #[serde(rename = "iss")]
    pub(crate) issuer: String,
    #[serde(rename = "aud")]
    pub(crate) audience: String,
    #[serde(rename = "cnf")]
    pub(crate) confirmation: Confirmation,
    /// The person or service account behind the call.
    #[serde(rename = "sub")]
    pub subject: Pseudonym,
    /// Who acts for the subject.
    #[serde(rename = "act")]
    pub actor: Option<Actor>,
    /// The person who instructs a service account (ADR-0025).
    #[serde(rename = "ins")]
    pub instructor: Option<Pseudonym>,
    /// The area the call belongs to.
    pub area: Area,
    /// The delegation an agent works under.
    #[serde(rename = "del")]
    pub delegation: Option<Id>,
    /// The step of a task plan.
    #[serde(rename = "stp")]
    pub step: Option<Step>,
    /// When the person signed in, in seconds since 1970.
    pub auth_time: Option<i64>,
    /// When the token was issued, in seconds since 1970.
    #[serde(rename = "iat")]
    pub issued_at: i64,
    /// When the token ends, in seconds since 1970.
    #[serde(rename = "exp")]
    pub expires: i64,
    /// The identifier of the token.
    #[serde(rename = "jti")]
    pub id: Id,
}

/// Binds a token to a key (RFC 7800, RFC 9449).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub(crate) struct Confirmation {
    /// The thumbprint of the key.
    pub(crate) jkt: String,
}

/// Something a token names that K02 can revoke.
pub(crate) struct Revocable<'a> {
    /// The kind of the revocation list.
    pub(crate) kind: &'static str,
    /// The identifier of the thing.
    pub(crate) id: &'a str,
    /// The time that must not be before the cut-off, in seconds since 1970.
    pub(crate) since: i64,
}

impl Token {
    /// Returns everybody who acts for the subject, the last one first.
    pub fn actors(&self) -> impl Iterator<Item = &Actor> {
        successors(self.actor.as_ref(), |actor| actor.actor.as_deref())
    }

    /// Returns the agent that acts for the subject, if there is one.
    #[must_use]
    pub fn agent(&self) -> Option<&Pseudonym> {
        let mut subjects = self.actors().map(|actor| &actor.subject);
        subjects.find(|subject| subject.is_agent())
    }

    /// Lists everything in the token that can be revoked. For people the sign-in counts, for
    /// everything else the issue of the token.
    pub(crate) fn revocables(&self) -> Vec<Revocable<'_>> {
        let issued = self.issued_at;
        let signed_in = self.auth_time.map_or(issued, |time| time.min(issued));
        let named = |kind, id, since| Revocable { kind, id, since };
        let mut list = vec![
            named("principal", self.subject.as_str(), signed_in),
            named("area", self.area.as_str(), issued),
        ];
        let instructor = self.instructor.iter().map(Pseudonym::as_str);
        list.extend(instructor.map(|id| named("principal", id, signed_in)));
        let delegation = self.delegation.iter().map(Id::as_str);
        list.extend(delegation.map(|id| named("delegation", id, issued)));
        let plan = self.step.iter().map(|step| step.plan.as_str());
        list.extend(plan.map(|id| named("task_plan", id, issued)));
        for actor in self.actors() {
            let is_agent = actor.subject.is_agent();
            let kind = if is_agent { "agent" } else { "principal" };
            list.push(named(kind, actor.subject.as_str(), issued));
            let runtime = actor.runtime.iter().map(Id::as_str);
            list.extend(runtime.map(|id| named("runtime", id, issued)));
        }
        list
    }
}
