//! The halt state as K14 sends it, and which calls a halt covers (K14 LLD 2).

use std::fmt;

use mycelvion_callctx::Call;
use mycelvion_wire::Id;
use serde::{Deserialize, Serialize};

/// What a halt covers.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Scope {
    /// Everything.
    Installation,
    /// One area of the organisation.
    Area,
    /// One agent.
    Agent,
    /// One tool.
    Tool,
    /// One type of action.
    ActionType,
    /// One run.
    Task,
    /// One access token.
    Token,
    /// One version of a key.
    Key,
    /// One connected system; K14 tells it only to the components it concerns.
    System,
}

/// Which calls a halt stops.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Effect {
    /// All.
    Stop,
    /// All that take part in actions.
    ReadOnly,
}

/// How far a halt is.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Phase {
    /// It holds.
    Active,
    /// It is being released: everything but actions goes on (K14 LLD 3.4).
    Observation,
}

/// The complete halt state at one version.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct State {
    /// Grows with every change.
    pub version: i64,
    /// The halts in force.
    pub halts: Vec<Halt>,
}

/// One halt with what is needed to match a call.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Halt {
    /// The identifier.
    pub id: Id,
    /// What it covers.
    pub scope: Scope,
    /// Which one of its scope; the whole installation has none.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub target: Option<String>,
    /// Which calls it stops.
    pub effect: Effect,
    /// How far it is.
    pub state: Phase,
}

/// Something a call uses and a halt can cover, but the call context does not show: a tool, an
/// action type, a key, or the area of a background job.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Use<'a> {
    /// The kind of the thing.
    pub scope: Scope,
    /// Its name as K14 knows it, for a key the reference with the version.
    pub target: &'a str,
}

impl Halt {
    /// Reports whether the halt has an effect on a component that takes part in actions, or on all
    /// others.
    pub(super) fn applies(&self, takes_actions: bool) -> bool {
        let stops_all = self.effect == Effect::Stop && self.state == Phase::Active;
        takes_actions || stops_all
    }

    /// Reports whether a call falls under the halt.
    pub(super) fn covers(&self, call: &Call, uses: &[Use<'_>]) -> bool {
        let is_target = |name: &str| self.target.as_deref() == Some(name);
        let token = call.token.as_deref();
        let is_behind_call = match self.scope {
            Scope::Installation | Scope::System => true,
            Scope::Task => is_target(call.run.as_str()),
            Scope::Area => token.is_some_and(|token| is_target(token.area.as_str())),
            Scope::Token => token.is_some_and(|token| is_target(token.id.as_str())),
            Scope::Agent => token.is_some_and(|token| {
                let mut actors = token.actors();
                actors.any(|actor| is_target(actor.subject.as_str()))
            }),
            Scope::Tool | Scope::ActionType | Scope::Key => false,
        };
        let is_used = |each: &Use<'_>| each.scope == self.scope && is_target(each.target);
        is_behind_call || uses.iter().any(is_used)
    }
}

impl fmt::Display for Halt {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        let Self { id, scope, .. } = self;
        write!(formatter, "halt {id} of scope {scope:?}, {:?}", self.state)
    }
}
